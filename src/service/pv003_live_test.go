package service

import (
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/localadmin"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/sso"
	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
	driver "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func pv003DB(t *testing.T) *gorm.DB {
	t.Helper()
	path := os.Getenv("YEARNING_PV003_CONFIG")
	dsn := os.Getenv("YEARNING_LOCAL_ROLE_TEST_DSN")
	if path == "" && dsn == "" {
		t.Skip("requires a disposable metadata server")
	}
	previousDB, previousConfig, previousLogger := model.DB(), model.C, model.DefaultLogger
	cfg := mysql.NewConfig()
	var admin *gorm.DB
	if dsn != "" {
		var err error
		cfg, err = mysql.ParseDSN(dsn)
		if err != nil || cfg.Net != "tcp" || cfg.Addr != "127.0.0.1:13306" || cfg.DBName != "" {
			t.Fatal("expected loopback metadata fixture with no database selected")
		}
		admin, err = gorm.Open(driver.Open(dsn))
		if err != nil {
			t.Fatal("disposable metadata server unavailable")
		}
		pool, _ := admin.DB()
		t.Cleanup(func() { pool.Close() })
		i18n.MakeBuild(i18n.CN)
		model.DefaultLogger = yeelogger.DefaultLogger
		model.C.General.SecretKey = "isolated-account-test-signing-key"
	} else {
		model.DBNew(path)
		admin = model.DB()
		cfg.User, cfg.Passwd = model.C.Mysql.User, model.C.Mysql.Password
		cfg.Net, cfg.Addr = "tcp", model.C.Mysql.Host+":"+model.C.Mysql.Port
	}
	t.Cleanup(func() { model.UseDB(previousDB); model.C = previousConfig; model.DefaultLogger = previousLogger })
	name := fmt.Sprintf("pv003_meta_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	cfg.DBName = name
	cfg.ParseTime = true
	db, err := gorm.Open(driver.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	model.UseDB(db)
	t.Cleanup(func() {
		pool, _ := db.DB()
		pool.Close()
		if err := admin.Exec("DROP DATABASE " + name).Error; err != nil {
			t.Error(err)
		}
	})
	return db
}
func TestPV003LegacyMigrationLive(t *testing.T) {
	db := pv003DB(t)
	if err := db.AutoMigrate(coreModels...); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CoreGlobalConfiguration{AI: model.JSON(`{}`)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CoreAutoTask{Name: "legacy", DataBase: "business_database"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().RenameColumn(&model.CoreAutoTask{}, "data_base", "base"); err != nil {
		t.Fatal(err)
	}
	UpdateData()
	var task model.CoreAutoTask
	if err := db.First(&task).Error; err != nil {
		t.Fatal(err)
	}
	if task.DataBase != "business_database" {
		t.Fatalf("legacy base lost during upgrade: data_base=%q", task.DataBase)
	}
	UpdateData()
	if err := db.First(&task).Error; err != nil || task.DataBase != "business_database" {
		t.Fatal("upgrade retry changed migrated value")
	}
	if err := db.Exec("ALTER TABLE core_auto_tasks ADD COLUMN base VARCHAR(50) NOT NULL DEFAULT ''").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE core_auto_tasks SET base='preserved_database', data_base=''").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TRIGGER pv003_legacy_failure BEFORE UPDATE ON core_auto_tasks FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='fixture migration failure'").Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyTaskDatabase(db); err == nil {
		t.Fatal("migration write failure ignored")
	}
	if !db.Migrator().HasColumn(&task, "base") {
		t.Fatal("failed migration erased legacy column")
	}
	if err := db.Exec("DROP TRIGGER pv003_legacy_failure").Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyTaskDatabase(db); err != nil {
		t.Fatal(err)
	}
	if err := db.First(&task).Error; err != nil || task.DataBase != "preserved_database" {
		t.Fatal("partial upgrade lost legacy value")
	}
	if err := db.Exec("ALTER TABLE core_auto_tasks ADD COLUMN base VARCHAR(50) NOT NULL DEFAULT 'conflicting_database'").Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyTaskDatabase(db); err == nil {
		t.Fatal("conflicting legacy values accepted")
	}
	if !db.Migrator().HasColumn(&task, "base") {
		t.Fatal("conflicting legacy column erased")
	}
}

type pv003BlockedDDL struct {
	ID      uint `gorm:"primaryKey"`
	Missing string
}

func (pv003BlockedDDL) TableName() string { return "pv003_blocked_ddl" }

// Exercise migrations with a wrapped pool like the retrying application connection.
type migrationPool struct{ *sql.DB }

func TestPV003LegacyAccountMigrationLive(t *testing.T) {
	raw := pv003DB(t)
	pool, err := raw.DB()
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(driver.New(driver.Config{Conn: migrationPool{pool}}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	model.UseDB(db)
	model.C.SSO.Enable = true
	must(db.AutoMigrate(coreModels...))
	must(db.Exec("CREATE TABLE core_accounts (username varchar(50), oidc_identity varchar(64))").Error)
	must(db.Exec("INSERT INTO core_accounts VALUES ('admin',NULL)").Error)
	must(db.Exec("CREATE TABLE core_account_roles (id BIGINT)").Error)
	must(db.Exec("CREATE TABLE core_role_events (id BIGINT)").Error)
	must(db.Exec("CREATE TABLE core_graineds (id BIGINT)").Error)
	must(resetOldAuthorization(db))
	if db.Migrator().HasTable("core_graineds") || !db.Migrator().HasTable("core_accounts") || FinalizeMembers(db) == nil {
		t.Fatal("premature cleanup")
	}
	now := time.Now()
	m := model.CoreMember{Username: "person", SSOUserID: "15", Subject: model.MemberSubject(15), LastLoginAt: &now}
	must(db.Create(&m).Error)
	if checkAdminSetup(db) == nil || FinalizeMembers(db) == nil || RecoverMember(db, 99) == nil {
		t.Fatal("unverified takeover")
	}
	must(RecoverMember(db, 15))
	must(checkAdminSetup(db))
	must(db.Exec("INSERT INTO core_role_events VALUES (1)").Error)
	if FinalizeMembers(db) == nil {
		t.Fatal("lost historical grants")
	}
	must(db.Exec("DELETE FROM core_role_events WHERE id=1").Error)
	must(FinalizeMembers(db))
	must(FinalizeMembers(db))
	if db.Migrator().HasTable("core_accounts") || db.Migrator().HasColumn(&m, "password") || !permission.IsSuperUser(m.Username) {
		t.Fatal("cutover failed")
	}
}

// Exercise the real router, server-side token exchange, browser cookies and member store.
func TestPV003AccountCreationLive(t *testing.T) {
	db := pv003DB(t)
	if err := db.AutoMigrate(&model.CoreMember{}, &model.CoreLocalCredential{}, &model.CoreMemberRole{}, &model.CoreMemberRoleEvent{}); err != nil {
		t.Fatal(err)
	}
	old := model.GloOther.Load()
	model.GloOther.Store(&model.Other{})
	defer model.GloOther.Store(old)
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v map[string]any
		if json.NewDecoder(r.Body).Decode(&v) != nil {
			w.WriteHeader(400)
			return
		}
		var data any
		switch r.URL.Path {
		case "/api/sso/v1/token":
			data = map[string]any{"access_token": v["code"], "refresh_token": "refresh", "session_id": v["code"], "expires_in": 300, "refresh_expires_in": 900, "acr": 1}
		case "/api/sso/v1/introspect":
			data = map[string]any{"active": true, "user_id": v["access_token"], "username": "local_admin", "real_name": "同名成员", "app_code": "yearning", "session_id": v["access_token"], "acr": 1}
		case "/api/sso/v1/session/check", "/api/sso/v1/session/logout":
			data = true
		default:
			w.WriteHeader(404)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"error_code": "0", "data": data})
	}))
	defer portal.Close()
	model.C.SSO = model.SSOConfig{Enable: true, BrowserBaseURL: portal.URL, ServerBaseURL: portal.URL, AppCode: "yearning", MinACR: 1}
	model.C.SSO.Bootstrap.AdminUserIDs = []int64{11, 12}
	model.C.LocalAdmin.Enable = true
	t.Setenv("YEARNING_LOCAL_ADMIN_INITIAL_PASSWORD", oauth2.GenerateVerifier())
	app := yee.New()
	router.AddRouter(app)
	host := httptest.NewServer(app)
	defer host.Close()
	model.C.SSO.RedirectURI = host.URL + "/sso/callback"
	type browser struct {
		client      *http.Client
		token, user string
	}
	call := func(b *browser, method, path, body string, status int) (string, string) {
		t.Helper()
		req, err := http.NewRequest(method, host.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if b.token != "" {
			req.Header.Set("Authorization", "Bearer "+b.token)
		}
		resp, err := b.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != status {
			t.Fatalf("%s returned %d not %d", path, resp.StatusCode, status)
		}
		return string(raw), resp.Header.Get("Location")
	}
	login := func(id string, expect int) *browser {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		b := &browser{client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
		_, loc := call(b, "GET", "/sso/login?returnTo=/home", "", 302)
		u, _ := url.Parse(loc)
		_, loc = call(b, "GET", "/sso/callback?code="+id+"&state="+url.QueryEscape(u.Query().Get("state")), "", 302)
		if loc != "/#/login?ssoLogin=1" {
			t.Fatalf("unexpected callback: %s", loc)
		}
		raw, _ := call(b, "POST", "/sso/session", "{}", expect)
		if expect != 200 {
			return b
		}
		var result struct{ Payload struct{ Token, User string } }
		if json.Unmarshal([]byte(raw), &result) != nil || !strings.HasPrefix(result.Payload.Token, "sso.") {
			t.Fatal("no paired session")
		}
		b.token = result.Payload.Token
		b.user = result.Payload.User
		return b
	}
	a := login("10", 200)
	admin := login("11", 200)
	second := login("12", 200)
	if a.user == admin.user || permission.IsSuperUser(a.user) || !permission.IsSuperUser(admin.user) {
		t.Fatal("incorrect bootstrap grants")
	}
	check := func(b *browser, method, path, body, match string) {
		t.Helper()
		raw, _ := call(b, method, path, body, 200)
		if !strings.Contains(raw, match) {
			t.Fatalf("unexpected response on %s: %s", path, raw)
		}
	}
	if sso.VerifySubject(context.Background(), a.user) != nil {
		t.Fatal("missing participant session")
	}
	check(a, "GET", "/api/v2/access", "", `"roles":["tester"]`)
	check(admin, "PUT", "/api/v2/manage/members", `{"expr":{"role":"system_admin"}}`, `"page":2`)
	check(admin, "GET", "/api/v2/manage/members/principals", "", admin.user)
	save := func(key string, version int, disabled bool) {
		t.Helper()
		check(admin, "POST", "/api/v2/manage/bindings", fmt.Sprintf(`{"username":%q,"version":%d,"disabled":%t,"roles":["tester"],"reason":"fixture"}`, key, version, disabled), `"code":1200`)
	}
	save(second.user, 1, false)
	if login("12", 200).user != second.user || permission.IsSuperUser(second.user) {
		t.Fatal("revoked admin restored on login")
	}
	save(a.user, 0, true)
	call(a, "GET", "/api/v2/access", "", 401)
	login("10", 403)
	if sso.VerifySubject(context.Background(), a.user) == nil {
		t.Fatal("disabled participant session accepted")
	}
	save(a.user, 1, false)
	call(a, "GET", "/api/v2/access", "", 401)
	check(admin, "GET", "/api/v2/manage/members/events", "", `"reason":"fixture"`)
	if err := checkAdminSetup(db); err != nil {
		t.Fatal(err)
	}
	check(admin, "POST", "/api/v2/manage/bindings", `{"username":"local_admin","version":1,"disabled":true,"roles":["tester"],"reason":"fixture"}`, "仅可通过主机配置管理")
	if !permission.IsSuperUser(model.LocalAdminUsername) {
		t.Fatal("lost local administrator grant")
	}
	call(admin, "POST", "/sso/logout", "{}", 200)
	call(admin, "GET", "/api/v2/access", "", 401)
}

func TestLocalAdminLive(t *testing.T) {
	db := pv003DB(t)
	if err := db.AutoMigrate(&model.CoreMember{}, &model.CoreLocalCredential{}, &model.CoreMemberRole{}, &model.CoreMemberRoleEvent{}); err != nil {
		t.Fatal(err)
	}
	model.C.SSO = model.SSOConfig{}
	model.C.LocalAdmin.Enable = false
	if checkAdminSetup(db) == nil {
		t.Fatal("accepted no login provider")
	}
	old := model.CoreMember{Username: "emergency_admin", Subject: "local:emergency_admin"}
	if db.Create(&old).Error != nil || permission.GrantInitialAdmin(db, &old, "fixture") != nil {
		t.Fatal("seed failed")
	}
	model.C.LocalAdmin.Enable = true
	const initialVar = "YEARNING_LOCAL_ADMIN_INITIAL_PASSWORD"
	t.Setenv(initialVar, "")
	if checkAdminSetup(db) == nil || !permission.IsSuperUser(old.Username) {
		t.Fatal("failed cutover not rolled back")
	}
	password := oauth2.GenerateVerifier()
	t.Setenv(initialVar, password)
	for i := 0; i < 2; i++ {
		if err := checkAdminSetup(db); err != nil {
			t.Fatal(err)
		}
	}
	var events int64
	if db.Model(&model.CoreMemberRoleEvent{}).Count(&events).Error != nil || events != 3 {
		t.Fatal("non-idempotent bootstrap")
	}
	var cred model.CoreLocalCredential
	if db.First(&cred).Error != nil || bcrypt.CompareHashAndPassword([]byte(cred.PasswordHash), []byte(password)) != nil {
		t.Fatal("missing hashed credential")
	}
	var grants int64
	if db.Model(&model.CoreMemberRole{}).Where("member_id=?", old.ID).Count(&grants).Error != nil || grants != 0 || permission.IsSuperUser(old.Username) {
		t.Fatal("retired grants remain")
	}
	if db.Unscoped().First(&old, old.ID).Error != nil || !old.RetiredAt.Valid || !old.Disabled {
		t.Fatal("old member not retired")
	}
	app := yee.New()
	router.AddRouter(app)
	host := httptest.NewServer(app)
	defer host.Close()
	var cookie *http.Cookie
	var bearer string
	call := func(method, path, body string, status int) []byte {
		t.Helper()
		req, err := http.NewRequest(method, host.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", host.URL)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		response, err := host.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != status {
			t.Fatalf("%s: status %d, expected %d", path, response.StatusCode, status)
		}
		for _, c := range response.Cookies() {
			if c.Name == localadmin.CookieName && c.Value != "" {
				cookie = c
			}
		}
		raw, _ := io.ReadAll(response.Body)
		return raw
	}
	const login = "/sso/local/login"
	const access = "/api/v2/access"
	const change = "/api/v2/local-admin/password"
	credentials := func(p string) string { return fmt.Sprintf(`{"username":"local_admin","password":%q}`, p) }
	call("POST", "/sso/emergency/login", "{}", 404)
	call("POST", "/sso/emergency/logout", "{}", 404)
	call("POST", login, credentials("invalid"), 403)
	call("POST", login, fmt.Sprintf(`{"username":"admin","password":%q}`, password), 403)
	raw := call("POST", login, credentials(password), 200)
	var result struct{ Payload struct{ Token, User string } }
	if json.Unmarshal(raw, &result) != nil || !strings.HasPrefix(result.Payload.Token, "local.") || result.Payload.User != model.LocalAdminUsername || cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.MaxAge != 28800 {
		t.Fatal("incorrect local session")
	}
	bearer = result.Payload.Token
	if !strings.Contains(string(call("GET", access, "", 200)), `"system_admin"`) {
		t.Fatal("missing administrator role")
	}
	saved := cookie
	cookie = nil
	call("GET", access, "", 401)
	cookie = saved
	bearer = "sso." + strings.TrimPrefix(bearer, "local.")
	call("GET", access, "", 401)
	bearer = result.Payload.Token
	directory := string(call("PUT", "/api/v2/manage/members", "{}", 200))
	if !strings.Contains(directory, `"page":1`) || strings.Contains(directory, "emergency_admin") || strings.Contains(directory, "password_hash") {
		t.Fatal("unexpected directory")
	}
	call("POST", change, `{"currentPassword":"bad","newPassword":"too short"}`, 400)
	next := oauth2.GenerateVerifier()
	call("POST", change, fmt.Sprintf(`{"currentPassword":"bad","newPassword":%q}`, next), 403)
	call("POST", change, fmt.Sprintf(`{"currentPassword":%q,"newPassword":%q}`, password, next), 200)
	call("GET", access, "", 401)
	t.Setenv(initialVar, password)
	if err := checkAdminSetup(db); err != nil {
		t.Fatal(err)
	}
	call("POST", login, credentials(password), 403)
	raw = call("POST", login, credentials(next), 200)
	if json.Unmarshal(raw, &result) != nil {
		t.Fatal("relogin failed")
	}
	bearer = result.Payload.Token
	call("GET", access, "", 200)
	call("POST", "/sso/local/logout", "{}", 200)
	call("GET", access, "", 401)
	if localadmin.Active() {
		t.Fatal("logout failed")
	}
	model.C.LocalAdmin.Enable = false
	model.C.SSO.Enable = true
	model.C.SSO.Bootstrap.AdminUserIDs = []int64{11}
	if checkAdminSetup(db) != nil || permission.IsSuperUser(model.LocalAdminUsername) {
		t.Fatal("disabled admin remained active")
	}
	candidates, err := permission.NewPermissionService(db).Candidates(permission.SystemAdmin)
	if err != nil || len(candidates) != 0 {
		t.Fatal("disabled admin still eligible")
	}
	model.C.LocalAdmin.Enable = true
	if checkAdminSetup(db) != nil || !permission.IsSuperUser(model.LocalAdminUsername) {
		t.Fatal("re-enabling failed")
	}
	if db.Model(&model.CoreMember{}).Where("username=?", model.LocalAdminUsername).Update("subject", model.MemberSubject(10)).Error != nil || checkAdminSetup(db) == nil {
		t.Fatal("identity conflict not rejected")
	}
}
