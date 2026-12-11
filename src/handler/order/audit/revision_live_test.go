package audit_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"Yearning-go/src/engine"
	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"Yearning-go/src/service"
	"engine/api"
	"engine/postgresconn"
	"github.com/BurntSushi/toml"
	"github.com/cookieY/yee"
	yeelog "github.com/cookieY/yee/logger"
	mysql "github.com/go-sql-driver/mysql"
	driver "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Opt-in acceptance uses current protected configuration and isolated databases.
func TestSQLRevisionLive(t *testing.T) {
	configPath, evidencePath := os.Getenv("YEARNING_SQL_REVISION_CONFIG"), os.Getenv("YEARNING_SQL_REVISION_EVIDENCE")
	if configPath == "" || evidencePath == "" {
		t.Skip("set YEARNING_SQL_REVISION_CONFIG and YEARNING_SQL_REVISION_EVIDENCE for real-source acceptance")
	}
	var cfg model.Config
	if _, err := toml.DecodeFile(configPath, &cfg); err != nil {
		t.Fatal("read protected test configuration:", err)
	}
	if cfg.Mysql.Host != "127.0.0.1" || !strings.HasPrefix(cfg.General.RpcAddr, "http://127.0.0.1:") || cfg.General.RpcToken == "" {
		t.Fatal("acceptance requires loopback source/engine endpoints and a configured token")
	}
	var pgSettings struct {
		Host, Database, Admin string
		Port                  int
	}
	data, err := os.ReadFile(os.Getenv("YEARNING_POSTGRES_VALIDATION"))
	if err != nil || json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &pgSettings) != nil || pgSettings.Admin == "" || pgSettings.Host != "127.0.0.1" {
		t.Fatal("read protected isolated PostgreSQL configuration")
	}
	mysqlPort, err := strconv.Atoi(cfg.Mysql.Port)
	if err != nil {
		t.Fatal("invalid test MySQL port")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	suffix := time.Now().Format("20060102_150405") + "_" + hex.EncodeToString(random[:3])
	metadata, business := "yearning_revision_"+suffix, "yr_revision_"+suffix
	password := hex.EncodeToString(random[:])
	connConfig := mysql.NewConfig()
	connConfig.User, connConfig.Passwd = cfg.Mysql.User, cfg.Mysql.Password
	connConfig.Net, connConfig.Addr = "tcp", net.JoinHostPort(cfg.Mysql.Host, cfg.Mysql.Port)
	connConfig.ParseTime, connConfig.Timeout = true, 5*time.Second
	myAdmin, err := sql.Open("mysql", connConfig.FormatDSN())
	if err != nil {
		t.Fatal("open local MySQL")
	}
	defer myAdmin.Close()
	for _, name := range []string{metadata, business} {
		if _, err := myAdmin.ExecContext(ctx, "CREATE DATABASE `"+name+"` CHARACTER SET utf8mb4"); err != nil {
			t.Fatal("create isolated MySQL database:", err)
		}
	}
	connConfig.DBName = metadata
	meta, err := gorm.Open(driver.Open(connConfig.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("connect isolated metadata")
	}
	oldCfg, oldDB, oldLogger := model.C, model.DB(), model.DefaultLogger
	t.Cleanup(func() {
		model.C = oldCfg
		model.UseDB(oldDB)
		model.DefaultLogger = oldLogger
		permission.InvalidateAll()
	})
	cfg.Mysql.Db = metadata
	cfg.General.SecretKey, cfg.General.SuperUsers = password+password, ""
	cfg.General.ArchiveDays, cfg.General.SelfHealHours = 0, 0
	model.C, model.DefaultLogger = cfg, yeelog.DefaultLogger
	model.UseDB(meta)
	i18n.MakeBuild(i18n.CN)
	t.Setenv("IS_DOCKER", "1")
	service.Migrate()
	service.UpdateData()
	if err := meta.First(&model.GloPer).Error; err != nil {
		t.Fatal("initialize isolated metadata:", err)
	}
	model.GloRole.Store(&engine.AuditRole{})
	model.GloOther.Store(&model.Other{Limit: 1000, ExQueryTime: 60})
	model.GloMessage.Store(&model.Message{})
	model.GloAI.Store(&model.AI{})
	pgConfig := postgresconn.Config{Address: pgSettings.Host, Port: pgSettings.Port, Database: pgSettings.Database, Username: "postgres", Password: pgSettings.Admin, SSLMode: "disable"}
	pgAdmin, err := postgresconn.Open(ctx, pgConfig)
	if err != nil {
		t.Fatal("connect real PostgreSQL:", err)
	}
	defer pgAdmin.Close()
	if _, err := pgAdmin.ExecContext(ctx, `CREATE DATABASE "`+business+`"`); err != nil {
		t.Fatal("create isolated PostgreSQL database:", err)
	}
	pgConfig.Database = business
	pg, err := postgresconn.Open(ctx, pgConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	connConfig.DBName = business
	my, err := sql.Open("mysql", connConfig.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer my.Close()
	defer func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			return
		}
		_ = pg.Close()
		_ = my.Close()
		for _, name := range []string{metadata, business} {
			if _, err := myAdmin.Exec("DROP DATABASE IF EXISTS `" + name + "`"); err != nil {
				t.Errorf("clean isolated MySQL database: %v", err)
			}
		}
		if _, err := pgAdmin.Exec(`DROP DATABASE IF EXISTS "` + business + `" WITH (FORCE)`); err != nil {
			t.Errorf("clean isolated PostgreSQL database: %v", err)
		}
	}()
	for _, db := range []*sql.DB{my, pg} {
		for _, q := range []string{"CREATE TABLE probe(id int PRIMARY KEY,v int NOT NULL DEFAULT 0)", "INSERT INTO probe(id,v) VALUES(1,0),(2,0),(3,0),(4,0),(5,0),(6,0),(7,0),(8,0),(9,0),(10,0)"} {
			if _, err := db.ExecContext(ctx, q); err != nil {
				t.Fatal("seed isolated business data:", err)
			}
		}
	}
	users := []string{"rev_dev", "rev_dba", "rev_review", "rev_other", "rev_nosource", "rev_dmlonly"}
	for _, name := range users {
		if err := model.CreateAccount(&model.CoreAccount{Username: name, RealName: name, Department: "SQLRevisionLive", Password: factory.DjangoEncrypt(password, string(factory.GetRandom())), IsRecorder: 1}); err != nil {
			t.Fatal("create isolated account:", err)
		}
	}
	steps := []flow.Tpl{{Desc: "提交", Type: 0, Auditor: []string{users[0]}}, {Desc: "初审", Type: 1, Auditor: []string{users[1]}}, {Desc: "终审", Type: 1, Auditor: []string{users[1], users[2]}}}
	tpl := model.CoreWorkflowTpl{Source: "SQL revision live", Steps: factory.JsonStringify(steps)}
	if err := meta.Create(&tpl).Error; err != nil {
		t.Fatal(err)
	}
	sources := []model.CoreDataSource{
		{SourceId: "revision_mysql", Source: "Revision MySQL", DBType: 0, IP: cfg.Mysql.Host, Port: mysqlPort, Username: cfg.Mysql.User, Password: enc.Encrypt(cfg.General.SecretKey, cfg.Mysql.Password)},
		{SourceId: "revision_postgres", Source: "Revision PostgreSQL", DBType: 1, Username: "postgres", Password: enc.Encrypt(cfg.General.SecretKey, pgSettings.Admin), Connection: &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: pgSettings.Host, Port: pgSettings.Port, Database: business, SSLMode: "disable"}}},
	}
	if cfg.Mysql.Password == "" {
		sources[0].Password = ""
	}
	for i := range sources {
		dialect := "mysql"
		if i == 1 {
			dialect = "postgres"
		}
		role := engine.AuditRole{DMLWhere: true, MaxAffectRows: 1000}
		if i == 1 {
			role.PostgresRules = api.PostgresRules{RuleEnabled: map[string]bool{"PostgresSyntaxValidation": true, "PostgresObjectResolution": true, "PostgresWritePredicate": true}}
		}
		rule := model.CoreRules{Desc: "SQL revision " + dialect, Dialect: dialect, Scope: "data_source", AuditRole: factory.JsonStringify(role)}
		if err := meta.Create(&rule).Error; err != nil {
			t.Fatal(err)
		}
		sources[i].RuleId, sources[i].FlowID, sources[i].IsQuery = int(rule.ID), int(tpl.ID), 2
		sources[i].IDC, sources[i].Principal = "SQLRevisionLive", users[1]
		if err := meta.Create(&sources[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, user := range users {
		grant := model.PermissionList{DBAApproval: user == "rev_dba" || user == "rev_nosource" || user == "rev_dmlonly"}
		if user != "rev_other" && user != "rev_nosource" {
			grant.DMLSource = []string{sources[0].SourceId, sources[1].SourceId}
			if user != "rev_dmlonly" {
				grant.DDLSource = grant.DMLSource
			}
		}
		if err := meta.Create(&model.CoreRoleGroup{Name: user, GroupId: user, Permissions: factory.JsonStringify(grant)}).Error; err != nil {
			t.Fatal(err)
		}
		if err := meta.Model(&model.CoreGrained{}).Where("username = ?", user).Update("group", factory.JsonStringify([]string{user})).Error; err != nil {
			t.Fatal(err)
		}
	}
	permission.InvalidateAll()
	app := yee.New()
	router.AddRouter(app)
	server := httptest.NewServer(app)
	defer server.Close()
	type response struct {
		Code    int             `json:"code"`
		Text    string          `json:"text"`
		Payload json.RawMessage `json:"payload"`
		HTTP    int             `json:"-"`
	}
	type caseResult struct {
		Name   string `json:"name"`
		Passed bool   `json:"passed"`
	}
	report := struct {
		Date     string            `json:"date"`
		Metadata string            `json:"metadata_database"`
		Business string            `json:"business_database"`
		Cases    []caseResult      `json:"cases"`
		Orders   []string          `json:"orders"`
		Complete bool              `json:"complete"`
		Versions map[string]string `json:"database_versions"`
	}{Date: time.Now().Format(time.RFC3339), Metadata: metadata, Business: business, Cases: []caseResult{}, Orders: []string{}, Versions: map[string]string{}}
	for name, db := range map[string]*sql.DB{"mysql": my, "postgres": pg} {
		var version string
		if err := db.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version); err != nil {
			t.Fatal(err)
		}
		report.Versions[name] = version
	}
	save := func() {
		b, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(evidencePath), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(evidencePath, b, 0644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string, ok bool, detail ...any) {
		t.Helper()
		report.Cases = append(report.Cases, caseResult{Name: name, Passed: ok})
		save()
		if !ok {
			t.Fatalf("FAIL %s: %v", name, detail)
		}
		t.Log("PASS", name)
	}
	save()
	client := &http.Client{Timeout: 45 * time.Second}
	call := func(token, method, path string, body any) response {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal("HTTP request failed:", err)
		}
		defer res.Body.Close()
		var out response
		if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out); err != nil {
			t.Fatal("decode response:", err)
		}
		out.HTTP = res.StatusCode
		return out
	}
	ok := func(r response) bool { return r.HTTP == http.StatusOK && r.Code == 1200 }
	tokens := map[string]string{}
	for _, user := range users {
		r := call("", "POST", "/login", map[string]string{"username": user, "password": password})
		var login struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(r.Payload, &login); err != nil || !ok(r) || login.Token == "" {
			t.Fatal("isolated test login failed:", user)
		}
		tokens[user] = login.Token
	}
	state := func(wid string) model.CoreSqlOrder {
		t.Helper()
		var order model.CoreSqlOrder
		if err := meta.Where("work_id = ?", wid).First(&order).Error; err != nil {
			t.Fatal(err)
		}
		return order
	}
	post := func(source model.CoreDataSource, kind int, text, label string, example bool) string {
		t.Helper()
		schema := business
		if source.DBType == 1 {
			schema = "public"
		}
		r := call(tokens[users[0]], "POST", "/api/v2/common/post", map[string]any{"source_id": source.SourceId, "data_base": schema, "type": kind, "sql": text, "text": label, "delay": "none", "needs_dba_input": example, "tx_mode": 1, "sql_ready": true, "sql_revision": 77, "sql_approved_revision": 77, "sql_prepared_by": users[0]})
		check(label+" submitted", ok(r), r.Text)
		var order model.CoreSqlOrder
		if err := meta.Where("text = ?", label).Order("id desc").First(&order).Error; err != nil {
			t.Fatal(err)
		}
		report.Orders = append(report.Orders, order.WorkId)
		return order.WorkId
	}
	action := func(user, wid, tp string, rev uint, step int) response {
		return call(tokens[user], "POST", "/api/v2/audit/order/state", map[string]any{"work_id": wid, "tp": tp, "sql_revision": rev, "flag": step, "text": "SQL revision acceptance"})
	}
	agree := func(wid string, rev uint) {
		t.Helper()
		for step, user := range []string{users[1], users[2]} {
			r := action(user, wid, "agree", rev, step+1)
			check(fmt.Sprintf("%s v%d approval step %d", wid, rev, step+1), ok(r), r.Text)
		}
	}
	revise := func(user, wid, text string, base uint) response {
		return call(tokens[user], "POST", "/api/v2/audit/order/revision", map[string]any{"work_id": wid, "base_revision": base, "sql": text, "reason": "替换示例并核对真实数据"})
	}
	value := func(db *sql.DB, id int) int {
		t.Helper()
		var result int
		if err := db.QueryRowContext(ctx, fmt.Sprintf("SELECT v FROM probe WHERE id=%d", id)).Scan(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	for index, source := range sources {
		dialect, db := "mysql", my
		if index == 1 {
			dialect, db = "postgres", pg
		}
		example := "UPDATE probe SET v=999 WHERE id=999"
		wid := post(source, 1, example, dialect+" full revision", true)
		order := state(wid)
		check(dialect+" submission normalizes forged readiness and forces manual", order.NeedsDBAInput && !order.SQLReady && order.SQLRevision == 0 && order.SQLApprovedRevision == 0 && order.SQLPreparedBy == "" && order.Delay == "manual")
		r := revise(users[1], wid, "UPDATE probe SET v=10 WHERE id=1", 0)
		check(dialect+" preparation before initial approval denied", !ok(r), r.Text)
		agree(wid, 0)
		order = state(wid)
		check(dialect+" initial approval never executes example", order.Status == 5 && !order.SQLReady && value(db, 1) == 0)
		for _, tp := range []string{"execute", "mark", "retry", "skip"} {
			r := action(users[1], wid, tp, 0, 0)
			check(dialect+" unprepared "+tp+" denied", !ok(r), r.Text)
		}
		r = call(tokens[users[1]], "POST", "/api/v2/audit/order/scheduled", map[string]any{"work_id": wid, "sql_revision": 0, "delay": time.Now().Add(time.Minute).Format("2006-01-02 15:04")})
		check(dialect+" scheduled execution denied", !ok(r), r.Text)
		for _, user := range []string{users[0], users[3], users[4]} {
			r := revise(user, wid, "UPDATE probe SET v=10 WHERE id=1", 0)
			check(dialect+" revision permission denied for "+user, !ok(r), r.Text)
		}
		r = call(tokens[users[3]], "GET", "/api/v2/audit/order/revision?work_id="+wid, nil)
		check(dialect+" unrelated revision history denied", !ok(r))
		r = revise(users[1], wid, example, 0)
		check(dialect+" unchanged SQL denied", !ok(r))
		r = call(tokens[users[1]], "POST", "/api/v2/audit/order/revision", map[string]any{"work_id": wid, "sql": "UPDATE probe SET v=10 WHERE id=1", "base_revision": 0, "reason": " "})
		check(dialect+" blank reason denied", !ok(r))
		for _, bad := range []string{"ALTER TABLE probe ADD bypass int", "UPDATE probe SET v=3 WHERE id=1; DROP TABLE probe", "SELECT 1", "UPDATE probe SET missing_column=1 WHERE id=1", "UPDATE probe SET v=10"} {
			r = revise(users[1], wid, bad, 0)
			check(dialect+" invalid or mismatched revision denied: "+bad, !ok(r), r.Text)
		}
		check(dialect+" rejected revision leaves original intact", state(wid).SQLRevision == 0 && state(wid).SQL == example && value(db, 1) == 0)
		r = revise(users[1], wid, "UPDATE probe SET v=10 WHERE id=1", 0)
		check(dialect+" real SQL checked and saved", ok(r), r.Text)
		order = state(wid)
		check(dialect+" save restarts approval with no approval evidence", order.Status == 2 && order.CurrentStep == 1 && order.SQLReady && order.SQLRevision == 1 && order.SQLApprovedRevision == 0 && order.SQLPreparedBy == users[1] && len(order.ExecutionAuthorization) == 0)
		check(dialect+" audit preflight does not write business data", value(db, 1) == 0)
		for _, tp := range []string{"agree", "execute", "mark"} {
			r := action(users[1], wid, tp, 0, 1)
			check(dialect+" stale version "+tp+" denied", !ok(r))
		}
		r = action(users[1], wid, "execute", 1, 0)
		check(dialect+" unapproved real SQL execution denied", !ok(r))
		r = action(users[1], wid, "mark", 1, 0)
		check(dialect+" unapproved real SQL cannot be marked complete", !ok(r))
		for _, tp := range []string{"agree", "execute", "mark"} {
			r = call(tokens[users[1]], "POST", "/api/v2/audit/order/state", map[string]any{"work_id": wid, "tp": tp, "flag": 1, "text": "missing expected revision"})
			check(dialect+" missing expected revision "+tp+" denied", !ok(r))
		}
		r = action(users[1], wid, "agree", 1, 1)
		check(dialect+" current version first approval", ok(r), r.Text)
		r = action(users[1], wid, "agree", 1, 2)
		check(dialect+" preparer final approval denied", !ok(r), r.Text)
		r = revise(users[1], wid, "UPDATE probe SET v=20 WHERE id=1", 1)
		check(dialect+" revision during reapproval restarts at step one", ok(r) && state(wid).CurrentStep == 1 && state(wid).SQLRevision == 2, r.Text)
		r = action(users[2], wid, "agree", 1, 2)
		check(dialect+" old final approval cannot approve new SQL", !ok(r))
		agree(wid, 2)
		order = state(wid)
		check(dialect+" current approved revision waits for manual execution", order.Status == 5 && order.SQLApprovedRevision == 2 && value(db, 1) == 0)
		if index == 1 {
			check("postgres authorization binds real SQL", len(order.ExecutionAuthorization) > 0)
		}
		var wg sync.WaitGroup
		replies := make(chan response, 3)
		for i := 0; i < 3; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); replies <- action(users[1], wid, "execute", 2, 0) }()
		}
		wg.Wait()
		close(replies)
		accepted := 0
		for reply := range replies {
			if ok(reply) {
				accepted++
			}
		}
		check(dialect+" concurrent execute dispatches once", accepted == 1 && state(wid).Status == 1 && value(db, 1) == 20, accepted, state(wid).Status)
		var records []model.CoreSqlRecord
		if err := meta.Where("work_id = ?", wid).Find(&records).Error; err != nil {
			t.Fatal(err)
		}
		check(dialect+" execution evidence records approved revision", len(records) > 0 && records[0].SQLRevision == 2 && strings.Contains(records[0].SQL, "v=20"))
		r = revise(users[1], wid, "UPDATE probe SET v=30 WHERE id=1", 2)
		check(dialect+" executed order cannot be revised", !ok(r))
		var history []model.CoreSqlRevision
		if err := meta.Where("work_id = ?", wid).Order("version").Find(&history).Error; err != nil {
			t.Fatal(err)
		}
		check(dialect+" original and every revision retained", len(history) == 3 && history[0].SQL == example && history[2].Version == 2)
		if err := meta.Model(&model.CoreSqlOrder{}).Where("work_id = ?", wid).Update("date", time.Now().AddDate(0, 0, -3).Format("2006-01-02 15:04")).Error; err != nil {
			t.Fatal(err)
		}
		model.C.General.ArchiveDays = 1
		count, _ := service.RunArchiveOnce()
		model.C.General.ArchiveDays = 0
		check(dialect+" real archival migrates versioned order", count == 1)
		r = call(tokens[users[2]], "GET", "/api/v2/record/archive_detail?work_id="+wid, nil)
		var archived struct {
			Revisions []model.CoreSqlRevision      `json:"revisions"`
			Records   []model.CoreSqlRecordArchive `json:"records"`
			Order     model.CoreSqlOrderArchive    `json:"order"`
		}
		if err := json.Unmarshal(r.Payload, &archived); err != nil {
			t.Fatal(err)
		}
		check(dialect+" archive detail preserves original revision and execution version", ok(r) && len(archived.Revisions) == 3 && len(archived.Records) > 0 && archived.Records[0].SQLRevision == 2 && archived.Order.SQLRevision == 2, r.Text)
		r = call(tokens[users[1]], "GET", "/api/v2/audit/order/revision?work_id="+wid, nil)
		var revisionProfile struct {
			CanRevise bool                    `json:"can_revise"`
			Revisions []model.CoreSqlRevision `json:"revisions"`
		}
		if err := json.Unmarshal(r.Payload, &revisionProfile); err != nil {
			t.Fatal(err)
		}
		check(dialect+" archived history is read only", ok(r) && !revisionProfile.CanRevise && len(revisionProfile.Revisions) == 3)

		failed := post(source, 1, example, dialect+" execution failure", true)
		agree(failed, 0)
		r = revise(users[1], failed, "UPDATE probe SET id=2 WHERE id=1", 0)
		check(dialect+" constraint failure SQL passes preflight without writes", ok(r) && value(db, 1) == 20, r.Text)
		agree(failed, 1)
		r = action(users[1], failed, "execute", 1, 0)
		check(dialect+" actual constraint failure records failed status without changing rows", !ok(r) && state(failed).Status == 4 && value(db, 1) == 20 && value(db, 2) == 0, r.Text)
		var failedRecords []model.CoreSqlRecord
		if err := meta.Where("work_id = ?", failed).Find(&failedRecords).Error; err != nil {
			t.Fatal(err)
		}
		check(dialect+" failed execution evidence retains revision", len(failedRecords) > 0 && failedRecords[0].SQLRevision == 1)
		r = revise(users[1], failed, "UPDATE probe SET v=100 WHERE id=1", 1)
		check(dialect+" failed execution cannot rewrite approved SQL", !ok(r))

		concurrent := post(source, 1, example, dialect+" concurrent preparation", true)
		agree(concurrent, 0)
		var saveWG sync.WaitGroup
		saves := make(chan response, 2)
		for _, text := range []string{"UPDATE probe SET v=31 WHERE id=5", "UPDATE probe SET v=32 WHERE id=5"} {
			saveWG.Add(1)
			go func(sqlText string) { defer saveWG.Done(); saves <- revise(users[1], concurrent, sqlText, 0) }(text)
		}
		saveWG.Wait()
		close(saves)
		acceptedSaves := 0
		for reply := range saves {
			if ok(reply) {
				acceptedSaves++
			}
		}
		var revisionCount int64
		if err := meta.Model(&model.CoreSqlRevision{}).Where("work_id = ?", concurrent).Count(&revisionCount).Error; err != nil {
			t.Fatal(err)
		}
		check(dialect+" simultaneous revisions save exactly one version", acceptedSaves == 1 && revisionCount == 2 && state(concurrent).SQLRevision == 1, acceptedSaves, revisionCount)
		agree(concurrent, 1)
		prepared := state(concurrent)
		if _, err := db.ExecContext(ctx, prepared.SQL); err != nil {
			t.Fatal(err)
		}
		r = action(users[2], concurrent, "mark", 1, 0)
		check(dialect+" external real execution can be marked complete after approval", ok(r) && state(concurrent).Status == 1 && value(db, 5) >= 31, r.Text)
	}
	// A real mixed batch must stop at its first unprepared example.
	batch := call(tokens[users[0]], "POST", "/api/v2/common/batch", map[string]any{"type": 1, "delay": "none", "text": "SQL revision mixed batch", "items": []map[string]any{
		{"source_id": sources[0].SourceId, "data_base": business, "sql": "UPDATE probe SET v=999 WHERE id=999", "needs_dba_input": true},
		{"source_id": sources[0].SourceId, "data_base": business, "sql": "UPDATE probe SET v=7 WHERE id=3"},
	}})
	var batchID string
	if err := json.Unmarshal(batch.Payload, &batchID); err != nil {
		t.Fatal(err)
	}
	check("mixed batch submitted atomically", ok(batch) && batchID != "", batch.Text)
	first, second := batchID+"-1", batchID+"-2"
	report.Orders = append(report.Orders, first, second)
	agree(first, 0)
	agree(second, 0)
	r := call(tokens[users[1]], "POST", "/api/v2/audit/order/batch", map[string]string{"batch_id": batchID})
	check("mixed batch stops before unprepared sample and later writes", ok(r) && state(first).Status == 5 && state(second).Status == 5 && value(my, 3) == 0 && bytes.Contains(r.Payload, []byte(`"ok":false`)), r.Text, string(r.Payload))
	r = revise(users[1], first, "UPDATE probe SET v=6 WHERE id=2", 0)
	check("batch sample can be revised", ok(r), r.Text)
	agree(first, 1)
	r = call(tokens[users[1]], "POST", "/api/v2/audit/order/batch", map[string]string{"batch_id": batchID})
	check("prepared batch executes in order with ordinary item", ok(r) && state(first).Status == 1 && state(second).Status == 1 && value(my, 2) == 6 && value(my, 3) == 7, r.Text, string(r.Payload))
	// DDL and mandatory DBA approval use the same version invalidation.
	ddl := post(sources[0], 0, "CREATE TABLE example_only(id int PRIMARY KEY)", "mysql DDL revision", true)
	agree(ddl, 0)
	r = revise(users[5], ddl, "ALTER TABLE probe ADD checked_column int", 0)
	check("DML-only DBA cannot revise DDL order", !ok(r))
	r = revise(users[1], ddl, "TRUNCATE TABLE probe", 0)
	check("high risk real SQL saved pending special approval", ok(r) && state(ddl).RequiresDBAApproval && state(ddl).DBAApprovalStatus == "pending", r.Text)
	special := func(rev uint) response {
		return call(tokens[users[1]], "POST", "/api/v2/audit/order/dba", map[string]any{"work_id": ddl, "sql_revision": rev, "action": "approve", "reason": "仅清理本轮隔离验收表"})
	}
	r = special(1)
	check("high risk approval bound to first real version", ok(r), r.Text)
	r = revise(users[1], ddl, "TRUNCATE TABLE probe;", 1)
	check("new revision clears prior special approval", ok(r) && state(ddl).SQLRevision == 2 && state(ddl).DBAApprovalStatus == "pending" && state(ddl).DBAApprover == "", r.Text)
	r = special(1)
	check("stale high risk approval denied", !ok(r))
	agree(ddl, 2)
	r = action(users[1], ddl, "execute", 2, 0)
	check("ordinary final approval cannot replace mandatory special approval", !ok(r), r.Text)
	r = special(2)
	check("current high risk approval accepted", ok(r), r.Text)
	r = action(users[1], ddl, "execute", 2, 0)
	var remaining int
	if err := my.QueryRowContext(ctx, "SELECT COUNT(*) FROM probe").Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	check("approved DDL version executes on real isolated table", ok(r) && remaining == 0 && state(ddl).Status == 1, r.Text)
	report.Complete = true
	save()
	t.Logf("Isolated SQL revision acceptance completed: %d checks", len(report.Cases))
}
