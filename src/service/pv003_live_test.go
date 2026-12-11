package service

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"github.com/cookieY/yee"
	"github.com/go-sql-driver/mysql"
	"github.com/golang-jwt/jwt/v5"
	driver "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func pv003DB(t *testing.T) *gorm.DB {
	t.Helper()
	path := os.Getenv("YEARNING_PV003_CONFIG")
	if path == "" {
		t.Skip("set YEARNING_PV003_CONFIG for disposable MySQL validation")
	}
	previousDB, previousConfig := model.DB(), model.C
	model.DBNew(path)
	admin := model.DB()
	name := fmt.Sprintf("pv003_meta_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd = model.C.Mysql.User, model.C.Mysql.Password
	cfg.Net, cfg.Addr, cfg.DBName = "tcp", model.C.Mysql.Host+":"+model.C.Mysql.Port, name
	cfg.ParseTime = true
	db, err := gorm.Open(driver.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	model.UseDB(db)
	t.Cleanup(func() {
		model.UseDB(previousDB)
		model.C = previousConfig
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

func TestPV003LegacyAccountMigrationLive(t *testing.T) {
	db := pv003DB(t)
	if err := db.AutoMigrate(coreModels...); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CoreGlobalConfiguration{AI: model.JSON(`{}`)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CoreAccount{Username: "legacy", Password: "preserved", IsRecorder: 2}).Error; err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"ALTER TABLE core_accounts ADD COLUMN role VARCHAR(20) NOT NULL DEFAULT 'legacy'",
		"ALTER TABLE core_accounts DROP COLUMN mfa_secret, DROP COLUMN mfa_enabled, DROP COLUMN mfa_last_step",
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	UpdateData()
	var account model.CoreAccount
	if err := db.Where("username='legacy'").First(&account).Error; err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasColumn(&account, "role") || account.Password != "preserved" || account.MfaEnabled != 0 || account.MfaSecret != "" || account.MfaLastStep != 0 {
		t.Fatal("legacy account/MFA upgrade changed credentials or defaults")
	}
	if err := db.Exec("CREATE VIEW pv003_blocked_ddl AS SELECT 1 AS id").Error; err != nil {
		t.Fatal(err)
	}
	var failure any
	func() { defer func() { failure = recover() }(); autoMigrate(&pv003BlockedDDL{}) }()
	if failure == nil || !strings.Contains(fmt.Sprint(failure), "数据库结构升级失败") {
		t.Fatal("DDL migration failure did not stop the upgrade")
	}
	var id int
	if err := db.Raw("SELECT id FROM pv003_blocked_ddl").Scan(&id).Error; err != nil || id != 1 {
		t.Fatal("failed DDL migration destroyed the existing view")
	}
}

// The provider verifies PKCE and signs real ID tokens; the application performs
// discovery, code exchange, signature/nonce validation, provisioning and session exchange.
func TestPV003AccountCreationLive(t *testing.T) {
	db := pv003DB(t)
	if err := db.AutoMigrate(&model.CoreAccount{}, &model.CoreGrained{}); err != nil {
		t.Fatal(err)
	}
	oldOther := model.GloOther.Load()
	model.GloOther.Store(&model.Other{Register: true})
	t.Cleanup(func() { model.GloOther.Store(oldOther) })
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var issuer, username, nonce, challenge string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/auth", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"}})
		case "/keys":
			json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "kid": "pv003", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}})
		case "/auth":
			q := r.URL.Query()
			nonce, challenge = q.Get("nonce"), q.Get("code_challenge")
			if nonce == "" || challenge == "" || q.Get("code_challenge_method") != "S256" {
				t.Error("OIDC missing nonce or PKCE")
				http.Error(w, "invalid", 400)
				return
			}
			http.Redirect(w, r, q.Get("redirect_uri")+"?code=fixture&state="+url.QueryEscape(q.Get("state")), http.StatusFound)
		case "/token":
			r.ParseForm()
			hash := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(hash[:]) != challenge {
				t.Error("OIDC PKCE mismatch")
				http.Error(w, "invalid", 400)
				return
			}
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": issuer, "sub": username, "aud": "pv003", "exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(), "nonce": nonce, "preferred_username": username, "name": "PV003", "email": "fixture@example.invalid"})
			token.Header["kid"] = "pv003"
			signed, e := token.SignedString(key)
			if e != nil {
				t.Error(e)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"access_token": "fixture-access", "token_type": "Bearer", "expires_in": 60, "id_token": signed})
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	issuer = provider.URL
	model.C.Oidc.Enable = true
	model.C.Oidc.Issuer = issuer
	model.C.Oidc.ClientId = "pv003"
	model.C.Oidc.ClientSecret = "fixture-secret"
	model.C.Oidc.AuthUrl = ""
	model.C.Oidc.TokenUrl = ""
	model.C.Oidc.UserUrl = ""
	model.C.Oidc.DisableAutoCreate = false
	model.C.Oidc.UserNameKey = "preferred_username"
	model.C.Oidc.RealNameKey = "name"
	model.C.Oidc.EmailKey = "email"
	app := yee.New()
	router.AddRouter(app)
	server := httptest.NewServer(app)
	defer server.Close()
	model.C.Oidc.RedirectUrL = server.URL + "/oidc/_token-login"
	admin, err := factory.JwtAuth(factory.Token{Username: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []string{"admin", "register", "oidc"} {
		t.Run(entry, func(t *testing.T) {
			username = "pv003_" + entry
			invoke := func() bool {
				jar, _ := cookiejar.New(nil)
				client := &http.Client{Jar: jar, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
				if entry == "oidc" {
					endpoint := server.URL + "/oidc/_token-login"
					for range 3 {
						resp, e := client.Get(endpoint)
						if e != nil {
							t.Fatal(e)
						}
						resp.Body.Close()
						if resp.StatusCode != 302 {
							t.Fatal("OIDC missing redirect")
						}
						next, e := resp.Location()
						if e != nil {
							t.Fatal(e)
						}
						endpoint = next.String()
					}
					if !strings.Contains(endpoint, "oidcLogin=1") {
						return false
					}
				}
				endpoint := server.URL + "/register"
				body := map[string]any{"username": username, "password": "fixture-password", "real_name": "PV003", "is_recorder": 1, "mfa_enabled": 1, "group": []string{"admin"}}
				if entry == "admin" {
					endpoint = server.URL + "/api/v2/manage/user?tp=add"
				}
				if entry == "oidc" {
					endpoint = server.URL + "/oidc/session"
					body = map[string]any{}
				}
				data, _ := json.Marshal(body)
				req, _ := http.NewRequest("POST", endpoint, bytes.NewReader(data))
				req.Header.Set("Content-Type", "application/json")
				if entry == "admin" {
					req.Header.Set("Authorization", "Bearer "+admin)
				}
				resp, e := client.Do(req)
				if e != nil {
					t.Fatal(e)
				}
				defer resp.Body.Close()
				raw, _ := io.ReadAll(resp.Body)
				var reply struct{ Code int }
				if json.Unmarshal(raw, &reply) != nil {
					t.Fatal("non-JSON account response")
				}
				return resp.StatusCode == 200 && reply.Code == 1200
			}
			if err := db.Exec("CREATE TRIGGER pv003_membership_failure BEFORE INSERT ON core_graineds FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='fixture failure'").Error; err != nil {
				t.Fatal(err)
			}
			if invoke() {
				t.Error("account write failure returned success")
			}
			var n int64
			db.Model(&model.CoreAccount{}).Where("username=?", username).Count(&n)
			if n != 0 {
				t.Error("account survived membership rollback")
			}
			if err := db.Exec("DROP TRIGGER pv003_membership_failure").Error; err != nil {
				t.Fatal(err)
			}
			if !invoke() {
				t.Fatal("account creation rejected after recovery")
			}
			var account model.CoreAccount
			if err := db.Where("username=?", username).First(&account).Error; err != nil {
				t.Fatal(err)
			}
			var membership model.CoreGrained
			if err := db.Where("username=?", username).First(&membership).Error; err != nil {
				t.Fatal(err)
			}
			if account.IsRecorder != 2 || account.MfaEnabled != 0 || string(membership.Group) != "[]" {
				t.Fatal("creation accepted caller-supplied privileges")
			}
			if entry == "oidc" {
				if account.OidcIdentity == nil || !invoke() {
					t.Fatal("OIDC repeat login failed")
				}
			} else if invoke() {
				t.Fatal("duplicate username accepted")
			}
			db.Model(&model.CoreAccount{}).Where("username=?", username).Count(&n)
			if n != 1 {
				t.Fatal("duplicate account")
			}
			db.Model(&model.CoreGrained{}).Where("username=?", username).Count(&n)
			if n != 1 {
				t.Fatal("duplicate permission membership")
			}
		})
	}
}
