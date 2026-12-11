package personal

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/engine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"engine/api"
	"engine/postgresconn"
	"github.com/BurntSushi/toml"
	"github.com/jackc/pgx/v5"
	"github.com/vmihailenco/msgpack/v5"
	"golang.org/x/net/websocket"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TestPostgreSQLFunctionalLive requires a disposable app and a TLS PostgreSQL
// fixture. Endpoints and credentials come from its private fixture directory.
func TestPostgreSQLFunctionalLive(t *testing.T) {
	base := os.Getenv("YEARNING_POSTGRES_TEST_URL")
	root := os.Getenv("YEARNING_POSTGRES_TEST_ROOT")
	if base == "" || root == "" {
		t.Skip("PostgreSQL functional test requires retained test URL and root")
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" {
		t.Fatal("use a dedicated loopback test app")
	}
	configPath := filepath.Join(root, "conf.toml")
	var config model.Config
	if _, err := toml.DecodeFile(configPath, &config); err != nil {
		t.Fatal("cannot read dedicated PostgreSQL test configuration")
	}
	if config.Mysql.Host != "127.0.0.1" || !strings.HasPrefix(config.Mysql.Db, "yearning_pg_ft_") {
		t.Fatal("use an isolated local metadata database and the dedicated test engine")
	}
	if os.Getenv("MYSQL_USER") != "" {
		t.Fatal("remove metadata connection environment overrides before running the isolated test")
	}
	oldC, oldDB := model.C, model.DB()
	t.Cleanup(func() { model.C = oldC; model.UseDB(oldDB) })
	model.DBNew(configPath)
	model.DB().Logger = logger.Default.LogMode(logger.Silent)
	var secrets struct {
		PostgresPassword, Password, Admin, PostgresHost string
		PostgresPort                                    int
	}
	read := func(path string, out any) {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), out); e != nil {
			t.Fatal(e)
		}
	}
	read(filepath.Join(root, "accounts.json"), &secrets)
	if secrets.PostgresHost != "127.0.0.1" || secrets.PostgresPort <= 0 || secrets.Admin == "" || secrets.Password == "" {
		t.Fatal("complete isolated accounts.json fixture required")
	}
	ca, err := os.ReadFile(filepath.Join(root, "server.crt"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	adminPG, err := postgresconn.Open(ctx, postgresconn.Config{Address: secrets.PostgresHost, Port: secrets.PostgresPort, Database: "postgres", Username: "postgres", Password: secrets.PostgresPassword, SSLMode: "verify-full", CA: string(ca)})
	if err != nil {
		t.Fatal(err)
	}
	defer adminPG.Close()
	suffix := fmt.Sprintf("%x", time.Now().UnixNano())
	database, dbUser := "ftp_db_"+suffix, "ftp_login_"+suffix
	sourcePassword := secrets.PostgresPassword + " sp'\\word"
	if _, err = adminPG.ExecContext(ctx, "CREATE ROLE "+pgx.Identifier{dbUser}.Sanitize()+" LOGIN PASSWORD '"+strings.ReplaceAll(sourcePassword, "'", "''")+"'"); err != nil {
		t.Fatal("create dedicated PostgreSQL role failed")
	}
	if _, err = adminPG.ExecContext(ctx, "CREATE DATABASE "+pgx.Identifier{database}.Sanitize()+" OWNER "+pgx.Identifier{dbUser}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, e := adminPG.ExecContext(context.Background(), "DROP DATABASE "+pgx.Identifier{database}.Sanitize()+" WITH (FORCE)"); e != nil {
			t.Error(e)
		}
		if _, e := adminPG.ExecContext(context.Background(), "DROP ROLE "+pgx.Identifier{dbUser}.Sanitize()); e != nil {
			t.Error(e)
		}
	}()
	pgConfig := postgresconn.Config{Address: secrets.PostgresHost, Port: secrets.PostgresPort, Database: database, Username: dbUser, Password: sourcePassword, SSLMode: "verify-full", CA: string(ca), Schema: "audit"}
	pg, err := postgresconn.Open(ctx, pgConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer pg.Close()
	execSQL := func(q string) {
		t.Helper()
		if _, e := pg.ExecContext(ctx, q); e != nil {
			t.Fatal(e)
		}
	}
	for _, q := range []string{
		"CREATE SCHEMA audit", "CREATE SCHEMA hidden", "CREATE SCHEMA other",
		"CREATE TABLE audit.probe(id int PRIMARY KEY,v int NOT NULL DEFAULT 0,secret varchar(40),payload jsonb)",
		"COMMENT ON COLUMN audit.probe.secret IS 'sensitive field'",
		"CREATE UNIQUE INDEX probe_secret_v_idx ON audit.probe(secret,v)",
		"INSERT INTO audit.probe SELECT i,0,'private-'||i,'{\"ok\":true}'::jsonb FROM generate_series(1,5) AS i",
		"CREATE TABLE other.probe(id int PRIMARY KEY,v int)", "INSERT INTO other.probe VALUES(1,999)",
		"CREATE FUNCTION audit.side_effect() RETURNS int LANGUAGE plpgsql AS $$ BEGIN UPDATE audit.probe SET v=v+1000 WHERE id=1; RETURN 1; END $$",
	} {
		execSQL(q)
	}
	type reply struct {
		Code    int             `json:"code"`
		Payload json.RawMessage `json:"payload"`
		Text    string          `json:"text"`
		HTTP    int             `json:"-"`
	}
	client := &http.Client{Timeout: 45 * time.Second}
	call := func(token, method, path string, body any) reply {
		t.Helper()
		data, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req, e := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		b, e := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if e != nil {
			t.Fatal(e)
		}
		if bytes.Contains(b, []byte(sourcePassword)) {
			t.Fatal("API leaked source password")
		}
		var r reply
		if e = json.Unmarshal(b, &r); e != nil {
			t.Fatalf("API returned non JSON: HTTP %d", resp.StatusCode)
		}
		r.HTTP = resp.StatusCode
		return r
	}
	checks := 0
	check := func(name string, condition bool) {
		t.Helper()
		checks++
		if !condition {
			t.Errorf("FAIL %s", name)
		} else {
			t.Log("PASS", name)
		}
	}
	ok := func(r reply) bool { return r.HTTP == 200 && r.Code == 1200 }
	login := func(user string) string {
		t.Helper()
		r := call("", "POST", "/login", map[string]string{"username": user, "password": secrets.Password})
		var p struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(r.Payload, &p)
		if !ok(r) || p.Token == "" {
			t.Fatal("test login failed")
		}
		return p.Token
	}
	admin := login(secrets.Admin)
	dev, dba, other := "ftp_"+suffix+"_dev", "ftp_"+suffix+"_dba", "ftp_"+suffix+"_other"
	var flow model.CoreWorkflowTpl
	rule := model.CoreRules{Desc: "FT-PostgreSQL-" + suffix, Dialect: "postgres", Scope: "data_source", AuditRole: factory.JsonStringify(engine.AuditRole{PostgresRules: api.PostgresRules{RuleEnabled: map[string]bool{"PostgresSyntaxValidation": true, "PostgresObjectResolution": true, "PostgresWritePredicate": true}}})}
	if err = model.DB().Transaction(func(tx *gorm.DB) error {
		for _, user := range []string{dev, dba, other} {
			if e := tx.Create(&model.CoreAccount{Username: user, RealName: user, Password: factory.DjangoEncrypt(secrets.Password, string(factory.GetRandom())), Department: "PostgresFT", IsRecorder: 2}).Error; e != nil {
				return e
			}
		}
		flow = model.CoreWorkflowTpl{Source: rule.Desc, Steps: factory.JsonStringify([]map[string]any{{"desc": "提交", "type": 0, "auditor": []string{dev}}, {"desc": "审批", "type": 1, "auditor": []string{dba}}})}
		if e := tx.Create(&flow).Error; e != nil {
			return e
		}
		return tx.Create(&rule).Error
	}); err != nil {
		t.Fatal(err)
	}
	src := model.CoreDataSource{Source: rule.Desc, DBType: model.DBTypePostgreSQL, EnvironmentTag: "test", IP: "stale.invalid", Port: 1, Username: dbUser, Password: sourcePassword, CAFile: string(ca), IDC: "FT-Postgres", IsQuery: 2, FlowID: int(flow.ID), Principal: dba, RuleId: int(rule.ID), ExcludeDbList: "hidden", InsulateWordList: "secret", Connection: &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: secrets.PostgresHost, Port: secrets.PostgresPort, Database: database, SSLMode: "verify-full"}}}
	mutation := func(tp string, s model.CoreDataSource) reply {
		return call(admin, "POST", "/api/v2/manage/db", map[string]any{"tp": tp, "db": s})
	}
	check("TLS connection with explicit business database and special password", ok(mutation("test", src)))
	for _, mode := range []string{"disable", "require"} {
		probe := src
		namespace := *src.Connection
		postgres := *namespace.Postgres
		postgres.SSLMode = mode
		namespace.Postgres = &postgres
		probe.Connection, probe.CAFile = &namespace, ""
		check("explicit TLS mode "+mode, ok(mutation("test", probe)))
	}
	bad := src
	bad.Password = "wrong-password"
	check("SCRAM wrong password rejected", !ok(mutation("test", bad)))
	bad = src
	bad.CAFile = ""
	check("untrusted TLS certificate rejected", !ok(mutation("test", bad)))
	bad = src
	namespace := *src.Connection
	p := *namespace.Postgres
	p.Database = "missing_" + suffix
	namespace.Postgres = &p
	bad.Connection = &namespace
	check("unknown database rejected without fallback", !ok(mutation("test", bad)))
	bad = src
	bad.Connection = nil
	check("legacy IP rejected", !ok(mutation("test", bad)))
	check("create source through real API", ok(mutation("create", src)))
	var saved model.CoreDataSource
	if err = model.DB().Where("source = ?", src.Source).First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	src.SourceId = saved.SourceId
	check("password encrypted at rest", saved.Password != "" && saved.Password != sourcePassword)
	check("connection round trip", saved.Connection.Postgres.Database == database)
	for _, user := range []string{dev, dba, other} {
		permissions := model.PermissionList{DBAApproval: user == dba}
		if user != other {
			permissions.DDLSource = []string{src.SourceId}
			permissions.DMLSource = []string{src.SourceId}
			permissions.QuerySource = []string{src.SourceId}
		}
		if err = model.DB().Create(&model.CoreRoleGroup{Name: user, GroupId: user, Permissions: factory.JsonStringify(permissions)}).Error; err != nil {
			t.Fatal(err)
		}
		if err = model.DB().Create(&model.CoreGrained{Username: user, Group: factory.JsonStringify([]string{user})}).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Source creation grants existing groups access; remove only this new source
	// from those pre-existing groups, leaving their previous permissions untouched.
	var groups []model.CoreRoleGroup
	model.DB().Find(&groups)
	for _, group := range groups {
		if group.GroupId == dev || group.GroupId == dba {
			continue
		}
		b, e := factory.MultiArrayRemove(group.Permissions, []string{"ddl_source", "dml_source", "query_source"}, src.SourceId)
		if e != nil {
			t.Fatal(e)
		}
		if e = model.DB().Model(&group).Update("permissions", b).Error; e != nil {
			t.Fatal(e)
		}
	}
	devToken, dbaToken, otherToken := login(dev), login(dba), login(other)
	// Editing the new source also invalidates the application's permissions cache.
	src.Password = ""
	src.CAFile = ""
	src.Cert = ""
	src.KeyFile = ""
	edit := map[string]any{"source_id": src.SourceId, "source": src.Source, "idc": src.IDC, "db_type": 1, "username": dbUser, "password": "", "connection": src.Connection, "flow_id": flow.ID, "principal": dba, "is_query": 2, "rule_id": rule.ID, "exclude_db_list": "hidden", "insulate_word_list": "secret"}
	check("edit preserves encrypted credentials and TLS", ok(call(admin, "POST", "/api/v2/manage/db", map[string]any{"tp": "edit", "db": edit})))
	check("saved connection test reuses credentials", ok(call(admin, "POST", "/api/v2/manage/db", map[string]any{"tp": "test", "db": edit})))
	list := call(admin, "PUT", "/api/v2/manage/db", map[string]any{"current": 1, "pageSize": 100, "expr": map[string]any{"ip": "127.0.0.1", "source": src.Source, "is_query": -1}})
	check("list searches typed address and hides secrets", ok(list) && bytes.Contains(list.Payload, []byte(src.SourceId)) && !bytes.Contains(list.Payload, []byte(saved.Password)) && !bytes.Contains(list.Payload, []byte("BEGIN CERTIFICATE")))
	query := url.Values{"source_id": {src.SourceId}, "data_base": {"audit"}, "schema": {"audit"}, "table": {"probe"}}
	q := query.Encode()
	for _, tc := range []struct{ name, path, contains string }{
		{"schema tree", "/api/v2/query/schema?" + q, "audit"},
		{"table tree", "/api/v2/query/tables?" + q, "probe"},
		{"table list", "/api/v2/fetch/table?" + q, "probe"},
		{"field and composite index metadata", "/api/v2/fetch/fields?" + q, "probe_secret_v_idx"},
		{"table completion", "/api/v2/fetch/highlight?" + q, "probe"},
		{"field completion", "/api/v2/fetch/highlight?is_field=true&" + q, "secret"},
	} {
		r := call(devToken, "GET", tc.path, nil)
		check(tc.name, ok(r) && bytes.Contains(r.Payload, []byte(tc.contains)))
	}
	r := call(devToken, "GET", "/api/v2/query/schema?"+q, nil)
	check("system and excluded schemas hidden", !bytes.Contains(r.Payload, []byte("hidden")) && !bytes.Contains(r.Payload, []byte("information_schema")))
	for _, path := range []string{"/api/v2/query/schema?", "/api/v2/query/tables?", "/api/v2/fetch/fields?"} {
		check("metadata denies unrelated account "+path, !ok(call(otherToken, "GET", path+q, nil)))
	}
	inspect := func(token, object, tab, sql string) reply {
		return call(token, "PUT", "/api/v2/fetch/object", map[string]any{"source_id": src.SourceId, "data_base": "audit", "object": object, "tab": tab, "sql": sql})
	}
	for _, tab := range []string{"fields", "indexes", "definition", "constraints", "overview"} {
		check("object metadata "+tab, ok(inspect(devToken, "probe", tab, "")))
		check("object denies unrelated account "+tab, !ok(inspect(otherToken, "probe", tab, "")))
	}
	check("plan requires query approval", !ok(inspect(devToken, "probe", "plan", "SELECT id FROM probe")))
	audit := func(text string) reply {
		r := call(devToken, "PUT", "/api/v2/fetch/test", map[string]any{"source_id": src.SourceId, "data_base": "audit", "sql": text, "kind": 1})
		return r
	}
	blocked := func(r reply) bool {
		if !ok(r) {
			return true
		}
		var records []engine.Record
		if json.Unmarshal(r.Payload, &records) != nil {
			return true
		}
		for _, record := range records {
			if record.Error != "" && record.Level <= 1 && !record.RequiresDBAApproval {
				return true
			}
		}
		return false
	}
	check("native syntax and semantics allow valid SQL", !blocked(audit("UPDATE probe SET v=v+1 WHERE id=1")))
	check("native syntax rejects invalid SQL", blocked(audit("UPDTE probe SET v=1")))
	check("native semantics rejects missing relation", blocked(audit("UPDATE missing_relation SET v=1 WHERE id=1")))
	check("project WHERE rule blocks unbounded write", blocked(audit("UPDATE probe SET v=1")))
	check("DDL audit succeeds without execution", !blocked(audit("CREATE TABLE audit.review_only(id int PRIMARY KEY)")))
	var object sql.NullString
	err = pg.QueryRowContext(ctx, "SELECT to_regclass('audit.review_only')::text").Scan(&object)
	check("audit leaves DDL unapplied", err == nil && !object.Valid)
	value := func() int {
		t.Helper()
		var v int
		if e := pg.QueryRowContext(ctx, "SELECT v FROM audit.probe WHERE id=1").Scan(&v); e != nil {
			t.Fatal(e)
		}
		return v
	}
	check("audit leaves business rows unchanged", value() == 0)
	batch := func(text string, kind int) string {
		t.Helper()
		r := call(devToken, "POST", "/api/v2/common/batch", map[string]any{"type": kind, "tx_mode": 1, "backup": 0, "delay": "none", "text": src.Source, "items": []map[string]string{{"source_id": src.SourceId, "data_base": "audit", "sql": text, "table": "probe", "file": "postgres.sql"}}})
		if !ok(r) {
			t.Fatalf("batch submit rejected: %s", r.Text)
		}
		var id string
		if e := json.Unmarshal(r.Payload, &id); e != nil {
			t.Fatal(e)
		}
		return id
	}
	order := func(id string) model.CoreSqlOrder {
		t.Helper()
		var o model.CoreSqlOrder
		if e := model.DB().Where("batch_id = ?", id).First(&o).Error; e != nil {
			t.Fatal(e)
		}
		return o
	}
	act := func(token, id, tp string) reply {
		o := order(id)
		return call(token, "POST", "/api/v2/audit/order/state", map[string]any{"work_id": o.WorkId, "source_id": src.SourceId, "flag": o.CurrentStep, "tp": tp, "text": "PostgreSQL FT"})
	}
	execute := func(id string) reply {
		return call(dbaToken, "POST", "/api/v2/audit/order/batch", map[string]string{"batch_id": id})
	}
	id := batch("UPDATE probe SET v=v+1 WHERE id=1", 1)
	check("submitter cannot approve own order", !ok(act(devToken, id, "agree")))
	check("reviewer approval persists waiting state", ok(act(dbaToken, id, "agree")) && order(id).Status == 5 && value() == 0)
	check("real execution commits to selected database", ok(execute(id)) && order(id).Status == 1 && value() == 1)
	check("repeated execution does not duplicate writes", ok(execute(id)) && value() == 1)
	var count int64
	model.DB().Model(&model.CoreSqlRecord{}).Where("work_id = ?", order(id).WorkId).Count(&count)
	check("execution records persisted", count > 0)
	id = batch("UPDATE probe SET v=v+10 WHERE id=1; INSERT INTO probe(id,v) VALUES(1,99)", 1)
	check("rollback order approved", ok(act(dbaToken, id, "agree")))
	check("failed transaction rolls back earlier statement", ok(execute(id)) && order(id).Status == 4 && value() == 1)
	id = batch("CREATE TABLE audit.created_by_order(id int PRIMARY KEY)", 0)
	ddlApproval := act(dbaToken, id, "agree")
	check("DDL requires separate DBA approval", order(id).RequiresDBAApproval && order(id).DBAApprovalStatus == "pending" && ok(execute(id)) && order(id).Status == 5)
	check("DDL DBA approval", ok(call(dbaToken, "POST", "/api/v2/audit/order/dba", map[string]string{"work_id": order(id).WorkId, "action": "approve", "reason": "isolated functional table creation"})))
	ddlExecution := execute(id)
	check("DDL approved and executed", ok(ddlApproval) && ok(ddlExecution) && order(id).Status == 1)
	err = pg.QueryRowContext(ctx, "SELECT to_regclass('audit.created_by_order')::text").Scan(&object)
	check("DDL effect in intended schema", err == nil && object.Valid)
	check("query application submitted", ok(call(devToken, "POST", "/api/v2/query/post", map[string]any{"source_id": src.SourceId, "export": 1, "text": "PostgreSQL query FT"})))
	var qo model.CoreQueryOrder
	if err = model.DB().Where("username = ?", dev).Last(&qo).Error; err != nil {
		t.Fatal(err)
	}
	check("query application approved", ok(call(dbaToken, "POST", "/api/v2/audit/query/agreed", map[string]string{"work_id": qo.WorkId})))
	plan := inspect(devToken, "probe", "plan", "SELECT id FROM probe WHERE id=1")
	check("object execution plan after approval", ok(plan))
	check("plan rejects writes", !ok(inspect(devToken, "probe", "plan", "UPDATE probe SET v=7 WHERE id=1")) && value() == 1)
	check("plan rejects multiple statements", !ok(inspect(devToken, "probe", "plan", "SELECT id FROM probe; SELECT 2")))
	check("plan denies unrelated identity", !ok(inspect(otherToken, "probe", "plan", "SELECT id FROM probe")))
	columns := make([]string, 501)
	for i := range columns {
		columns[i] = fmt.Sprintf("c%d int", i)
	}
	execSQL("CREATE TABLE audit.wide_probe(" + strings.Join(columns, ",") + ")")
	r = inspect(devToken, "wide_probe", "fields", "")
	var wide api.ObjectDetail
	check("metadata exact truncation at 500", ok(r) && json.Unmarshal(r.Payload, &wide) == nil && len(wide.Rows) == 500 && wide.More)
	wsQuery := func(text, schema string) queryResults {
		t.Helper()
		cfg, e := websocket.NewConfig(strings.Replace(base, "http://", "ws://", 1)+"/api/v2/query/results?source_id="+url.QueryEscape(src.SourceId), base)
		if e != nil {
			t.Fatal(e)
		}
		cfg.Protocol = []string{devToken}
		ws, e := websocket.DialConfig(cfg)
		if e != nil {
			t.Fatal(e)
		}
		defer ws.Close()
		_ = ws.SetDeadline(time.Now().Add(15 * time.Second))
		b, _ := msgpack.Marshal(map[string]any{"type": 0, "schema": schema, "sql": text})
		if e = websocket.Message.Send(ws, b); e != nil {
			t.Fatal(e)
		}
		if e = websocket.Message.Receive(ws, &b); e != nil {
			t.Fatal(e)
		}
		var result queryResults
		if e = msgpack.Unmarshal(b, &result); e != nil {
			t.Fatal(e)
		}
		return result
	}
	result := wsQuery("SELECT id,v,secret,payload FROM probe ORDER BY id", "audit")
	check("real WebSocket query honors row budget", result.Error == "" && len(result.Results) == 1 && len(result.Results[0].Data) == 3)
	if len(result.Results) > 0 && len(result.Results[0].Data) > 0 {
		check("query masks sensitive field", !strings.Contains(fmt.Sprint(result.Results[0].Data[0]["secret"]), "private-"))
	}
	result = wsQuery("SELECT v FROM probe WHERE id=1", "other")
	var otherSchemaValue int
	err = pg.QueryRowContext(ctx, "SELECT v FROM other.probe WHERE id=1").Scan(&otherSchemaValue)
	check("schema switching preserves protected output and target data", err == nil && otherSchemaValue == 999 && result.Error == "" && len(result.Results) > 0 && len(result.Results[0].Data) == 1 && fmt.Sprint(result.Results[0].Data[0]["v"]) == "******")
	result = wsQuery("UPDATE probe SET v=100 WHERE id=1", "audit")
	check("query write rejected", result.Error != "" && value() == 1)
	result = wsQuery("SELECT audit.side_effect()", "audit")
	check("read-only transaction stops write through a function", result.Error != "" && value() == 1)
	model.DB().Model(&model.CoreQueryRecord{}).Where("work_id = ?", qo.WorkId).Count(&count)
	check("query audit persisted", count >= 2)
	t.Logf("POSTGRES_FUNCTIONAL checks=%s passed=%t", strconv.Itoa(checks), !t.Failed())
}
