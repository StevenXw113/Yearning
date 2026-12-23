package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"Yearning-go/src/scheduler"
	"engine/api"
	"github.com/cookieY/yee"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Opt-in: loopback gateways, empty MySQL metadata and a dedicated engine.
// The disposable-cluster variant creates a namespace, drops its own table and
// toggles cluster switches. Never point it at a shared or production cluster.
func TestHBaseChangesLive(t *testing.T) {
	const ns = "pv010change"
	if os.Getenv("YEARNING_HBASE_TEST_CHANGE") != ns {
		t.Skip("requires disposable HBase change fixture")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	port := func(addr string) int {
		host, p, err := net.SplitHostPort(addr)
		must(err)
		n, err := strconv.Atoi(p)
		must(err)
		if host != "127.0.0.1" || n <= 0 || n > 65535 {
			t.Fatal("loopback fixture required")
		}
		return n
	}
	meta := os.Getenv("YEARNING_HBASE_TEST_META")
	port(meta)
	rpc := os.Getenv("YEARNING_HBASE_TEST_ENGINE")
	port(rpc)
	db, err := gorm.Open(mysql.Open("pv010:"+os.Getenv("YEARNING_HBASE_TEST_META_PASSWORD")+"@tcp("+meta+")/yearning_hbase_ft?timeout=5s&readTimeout=10s&writeTimeout=10s"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(err)
	sqlDB, err := db.DB()
	must(err)
	defer sqlDB.Close()
	tables, err := db.Migrator().GetTables()
	must(err)
	if len(tables) != 0 {
		t.Fatal("empty metadata required")
	}
	must(db.AutoMigrate(&model.CoreRules{}, &model.CoreCustomRule{}, &model.CoreRoleGroup{}, &model.CoreGrained{}, &model.CoreDataSource{}, &model.CoreSqlOrder{}, &model.CoreSqlRecord{}, &model.CoreWorkflowDetail{}))
	oldDB, oldGeneral, oldOther := model.DB(), model.C.General, model.GloOther.Swap(&model.Other{})
	defer func() { model.UseDB(oldDB); model.C.General = oldGeneral; model.GloOther.Store(oldOther) }()
	model.UseDB(db)
	model.C.General.RpcAddr = rpc
	model.C.General.RpcToken = os.Getenv("YEARNING_HBASE_TEST_TOKEN")
	model.C.General.SecretKey = "pv010change-local-fixture"
	i18n.MakeBuild(i18n.CN)
	table := fmt.Sprintf("ft_%d", time.Now().UnixNano())
	t.Log("fixture:", table)
	policy := model.CoreRules{Dialect: "hbase", Scope: "data_source", AuditRole: model.JSON(fmt.Sprintf(`{"hbase":{"HBaseAllowedTables":"%s","HBaseAllowedFamilies":"cf,extra","HBaseAllowPut":true,"HBaseAllowDeleteVersion":true,"HBaseAllowCreateTable":true,"HBaseAllowAddFamily":true}}`, table))}
	cluster := os.Getenv("YEARNING_HBASE_DISPOSABLE_CLUSTER")
	if cluster != "" {
		if !api.ValidHBaseTable(cluster) {
			t.Fatal("invalid disposable cluster")
		}
		policy.AuditRole = model.JSON(fmt.Sprintf(`{"hbase":{"HBaseAllowedTables":"%s","HBaseAllowedFamilies":"cf,extra","HBaseAllowPut":true,"HBaseAllowDeleteVersion":true,"HBaseAllowCreateTable":true,"HBaseAllowAddFamily":true,"HBaseAllowModifyFamily":true,"HBaseAllowDropFamily":true,"HBaseAllowDropTable":true,"HBaseAllowTruncateTable":true,"HBaseAllowGrant":true,"HBaseAllowRevoke":true,"HBaseAllowedPrincipals":"ftreader","HBaseAllowedNamespaces":"pv010change","HBaseAllowedClusters":"%s","HBaseAllowCreateNamespace":true,"HBaseAllowModifyNamespace":true,"HBaseAllowDropNamespace":true,"HBaseAllowSetBalancer":true,"HBaseAllowSetNormalizer":true}}`, table, cluster))
	}
	must(db.Create(&policy).Error)
	source := func(access, addr string) *model.CoreDataSource {
		s := &model.CoreDataSource{SourceId: access, Source: access, FlowID: 1, DBType: model.DBTypeHBase, RuleId: int(policy.ID), EnvironmentTag: "test", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: &api.HBaseConnectionConfig{Access: access, Address: "127.0.0.1", Port: port(addr), Namespace: ns, ProbeTable: "probe", Transport: "buffered", Protocol: "binary", AuthMode: "simple"}}}
		if cluster != "" {
			cfg := s.Connection.HBase
			cfg.Transport = "mtls"
			cfg.ClusterID = cluster
			if os.Getenv("YEARNING_HBASE_DISPOSABLE_KERBEROS") == "true" {
				cfg.AuthMode = "kerberos"
				s.IsProduction = true
				s.EnvironmentTag = "production"
			}
			if access == "admin" {
				cfg.Protocol = "admin-v1"
				cfg.ProbeTable = ""
			}
		}
		must(db.Create(s).Error)
		return s
	}
	ddl := source("ddl", os.Getenv("ENGINE_HBASE_DDL_GATEWAY"))
	dml := source("dml", os.Getenv("ENGINE_HBASE_DML_GATEWAY"))
	group := model.CoreRoleGroup{GroupId: "writers", Permissions: model.JSON(`{"ddl_source":["ddl","admin"],"dml_source":["dml"]}`)}
	must(db.Create(&group).Error)
	must(db.Create(&model.CoreGrained{Username: "applicant", Group: model.JSON(`["writers"]`)}).Error)
	app := yee.New()
	app.Use(factory.JwtMiddleware(model.JwtSigningKey()))
	app.POST("/dba", DBAApprovalOrder)
	approve := func(o *model.CoreSqlOrder, user string) bool {
		token, err := factory.JwtAuth(factory.Token{Username: user})
		must(err)
		body, err := json.Marshal(DBAApprovalRequest{WorkId: o.WorkId, Action: "approve", Reason: "isolated acceptance"})
		must(err)
		r := httptest.NewRequest("POST", "/dba", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		var result common.Resp
		must(json.Unmarshal(w.Body.Bytes(), &result))
		if result.Code != 1200 {
			t.Log(result.Text)
		}
		return result.Code == 1200
	}
	run := func(id string, s *model.CoreDataSource, command string) {
		t.Helper()
		o := model.CoreSqlOrder{Username: "applicant", WorkId: id, SourceId: s.SourceId, DataBase: ns, SQL: command, Status: model.OrderStatusAuditing, CurrentStep: 1, Delay: "manual", RequiresDBAApproval: true, DBAApprovalStatus: "pending"}
		actor := "admin"
		if s == dml {
			o.Type = 1
			o.BatchId = "test-batch"
		} else {
			actor = "DelayScheduler"
			o.Delay = time.Now().Add(-time.Minute).Format("2006-01-02 15:04")
		}
		must(CheckChange(t.Context(), &o, s))
		must(db.Create(&o).Error)
		if id == "create" && (approve(&o, "applicant") || bindOrderApproval(&o, "reviewer", 1) == nil) {
			t.Fatal("missing DBA approved")
		}
		if !approve(&o, "admin") {
			t.Fatal("DBA failed")
		}
		must(db.First(&o, o.ID).Error)
		if id == "create" {
			original := policy.AuditRole
			changed := bytes.Replace(original, []byte(`"HBaseAllowPut":true`), []byte(`"HBaseAllowPut":false`), 1)
			must(db.Model(&policy).Update("audit_role", model.JSON(changed)).Error)
			if bindOrderApproval(&o, "reviewer", 1) == nil {
				t.Fatal("DBA snapshot survived a rule change")
			}
			must(db.Model(&policy).Update("audit_role", original).Error)
		}
		must(bindOrderApproval(&o, "reviewer", 1))
		if !moveToWaiting(id) {
			t.Fatal("waiting failed")
		}
		must(db.First(&o, o.ID).Error)
		if id == "create" {
			must(db.Model(&group).Update("permissions", model.JSON(`{}`)).Error)
			if _, err := executeAdmittedOrder(t.Context(), &o, actor, 0, model.OrderStatusWaiting); err == nil {
				t.Fatal("revoked grant accepted")
			}
			must(db.Model(&group).Update("permissions", model.JSON(`{"ddl_source":["ddl","admin"],"dml_source":["dml"]}`)).Error)
		}
		_, err := executeAdmittedOrder(t.Context(), &o, actor, 0, model.OrderStatusWaiting)
		must(err)
		var record model.CoreSqlRecord
		must(db.Where("work_id=?", id).First(&record).Error)
		expected := table
		if id == "create_namespace" || id == "modify_namespace" || id == "drop_namespace" {
			expected = "@namespace"
		}
		if id == "balancer_off" || id == "balancer_on" || id == "normalizer_off" || id == "normalizer_on" {
			expected = "@cluster"
		}
		if o.Table != expected || len(record.Findings) == 0 || record.AffectedKnown != (id != "delete") {
			t.Fatal("missing target or invalid impact")
		}
		if record.ExecutionState != "succeeded" || record.AttemptState != "succeeded" || len(record.RulesSnapshot) == 0 || scheduler.CheckExecutionRecords([]model.CoreSqlRecord{record}) == nil {
			t.Fatal("invalid execution evidence")
		}
		t.Log(id, record.ExecutionState)
	}
	var admin *model.CoreDataSource
	if cluster != "" {
		admin = source("admin", os.Getenv("YEARNING_HBASE_TEST_ADMIN"))
		run("create_namespace", admin, `{"op":"create_namespace","confirm":"namespace:pv010change","description":"fixture"}`)
		run("modify_namespace", admin, `{"op":"modify_namespace","confirm":"namespace:pv010change","description":"updated"}`)
	}
	run("create", ddl, fmt.Sprintf(`{"op":"create_table","table":"%s","family":"cf","max_versions":3,"ttl_seconds":86400}`, table))
	run("add", ddl, fmt.Sprintf(`{"op":"add_family","table":"%s","family":"extra","max_versions":2,"ttl_seconds":7200}`, table))
	stamp := time.Now().UnixMilli() - 10000
	for i, v := range []string{"older", "victim", "newer", "neighbor"} {
		q := "q"
		if i == 3 {
			q = "other"
		}
		run(v, dml, fmt.Sprintf(`{"op":"put","table":"%s","family":"cf","row":{"encoding":"utf8","value":"row"},"qualifier":{"encoding":"utf8","value":"%s"},"timestamp":%d,"value":{"encoding":"utf8","value":"%s"}}`, table, q, stamp+int64(i), v))
	}
	run("delete", dml, fmt.Sprintf(`{"op":"delete_version","table":"%s","family":"cf","row":{"encoding":"utf8","value":"row"},"qualifier":{"encoding":"hex","value":"71"},"timestamp":%d}`, table, stamp+1))

	if admin == nil {
		return
	}
	checkRows := func(n int) {
		t.Helper()
		cfg := *ddl.Connection.HBase
		cfg.Access = ""
		cfg.Port = port(os.Getenv("YEARNING_HBASE_TEST_READ"))
		cfg.ProbeTable = table
		client, err := calls.Client()
		must(err)
		res, err := client.Read(t.Context(), &api.ReadRequest{Version: api.DataSourceContractVersion, Actor: "tester", Schema: ns, Source: &api.DataSource{Kind: "hbase", Production: ddl.IsProduction, SourceID: "read", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: &cfg}}, RuleSet: &api.AuditRole{}, Limit: 1, SQL: fmt.Sprintf(`{"op":"get","table":"%s","row":{"encoding":"utf8","value":"row"},"columns":[{"family":"cf","qualifier":{"encoding":"utf8","value":"q"}}]}`, table)})
		must(err)
		if !res.Ok || len(res.Results) != 1 || len(res.Results[0].Data) != n {
			t.Fatal("unexpected rows", res.Error)
		}
	}
	checkRows(1)
	for _, op := range []string{"grant", "revoke"} {
		run(op, admin, fmt.Sprintf(`{"op":"%s","table":"%s","principal":"ftreader","action":"READ","confirm":"pv010change:%[2]s:ftreader:READ"}`, op, table))
	}
	run("modify_family", admin, fmt.Sprintf(`{"op":"modify_family","table":"%s","family":"cf","max_versions":2,"ttl_seconds":3600,"confirm":"pv010change:%[1]s:cf"}`, table))
	run("drop_family", admin, fmt.Sprintf(`{"op":"drop_family","table":"%s","family":"extra","confirm":"pv010change:%[1]s:extra"}`, table))
	run("truncate_table", admin, fmt.Sprintf(`{"op":"truncate_table","table":"%s","confirm":"pv010change:%[1]s"}`, table))
	checkRows(0)
	run("drop_table", admin, fmt.Sprintf(`{"op":"drop_table","table":"%s","confirm":"pv010change:%[1]s"}`, table))
	run("drop_namespace", admin, `{"op":"drop_namespace","confirm":"namespace:pv010change"}`)
	for _, v := range []struct {
		id, op  string
		enabled bool
	}{{"balancer_off", "set_balancer", false}, {"balancer_on", "set_balancer", true}, {"normalizer_off", "set_normalizer", false}, {"normalizer_on", "set_normalizer", true}} {
		run(v.id, admin, fmt.Sprintf(`{"op":"%s","enabled":%t,"confirm":"cluster:%s"}`, v.op, v.enabled, cluster))
	}
}
