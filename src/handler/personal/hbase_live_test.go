package personal_test

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/apis"
	"Yearning-go/src/handler/common"
	managedb "Yearning-go/src/handler/manage/db"
	"Yearning-go/src/handler/manage/roles"
	"Yearning-go/src/handler/order/query"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"engine/api"
	"github.com/cookieY/yee"
	"github.com/vmihailenco/msgpack/v5"
	"golang.org/x/net/websocket"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Run alone, with a dedicated engine, the demo:events fixture and a fresh
// disposable MySQL database. Never migrate or truncate an existing platform.
func TestHBasePlatformLive(t *testing.T) {
	if os.Getenv("YEARNING_HBASE_TEST_META") == "" {
		t.Skip("requires disposable HBase platform fixture")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	address := func(name string) string {
		a := os.Getenv("YEARNING_HBASE_TEST_" + name)
		host, port, err := net.SplitHostPort(a)
		must(err)
		n, err := strconv.Atoi(port)
		must(err)
		if host != "127.0.0.1" || n < 1 || n > 65535 {
			t.Fatal("expected loopback fixture")
		}
		return a
	}
	addr := address("ADDR")
	_, p, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(p)
	meta := address("META")
	rpc := address("ENGINE")
	pw := os.Getenv("YEARNING_HBASE_TEST_META_PASSWORD")
	if pw == "" {
		t.Fatal("missing disposable MySQL password")
	}
	db, err := gorm.Open(mysql.Open("pv010:"+pw+"@tcp("+meta+")/yearning_hbase_ft?timeout=5s&readTimeout=10s&writeTimeout=10s"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(err)
	sqlDB, err := db.DB()
	must(err)
	defer sqlDB.Close()
	tables, err := db.Migrator().GetTables()
	must(err)
	if len(tables) != 0 {
		t.Fatal("expected empty metadata database")
	}
	must(db.AutoMigrate(&model.CoreAccount{}, &model.CoreRules{}, &model.CoreRuleSetHistory{}, &model.CoreRoleGroup{}, &model.CoreGrained{}, &model.CoreDataSource{}, &model.CoreQueryOrder{}, &model.CoreQueryRecord{}))
	oldDB, oldGeneral, oldOther := model.DB(), model.C.General, model.GloOther.Swap(&model.Other{Query: true, ExQueryTime: 10, Limit: 5})
	defer func() { model.UseDB(oldDB); model.C.General = oldGeneral; model.GloOther.Store(oldOther) }()
	model.UseDB(db)
	model.C.General.SecretKey = "hbase-platform-local-fixture"
	model.C.General.RpcAddr = rpc
	model.C.General.RpcToken = os.Getenv("YEARNING_HBASE_TEST_TOKEN")
	i18n.MakeBuild(i18n.CN)
	const reader = "pv010_reader"
	if permission.IsSuperUser(reader) {
		t.Fatal("ordinary account required")
	}
	group := model.CoreRoleGroup{GroupId: "pv010_group", Permissions: model.JSON(`{}`)}
	must(db.Create(&group).Error)
	must(db.Create(&model.CoreGrained{Username: reader, Group: model.JSON(`["pv010_group"]`)}).Error)
	app := yee.New()
	app.Use(factory.JwtMiddleware(model.JwtSigningKey()))
	app.GET("/query/:tp", apis.YearningQueryForGet)
	app.POST("/query/:tp", apis.YearningQueryForPost)
	app.POST("/approve/:tp", query.QueryHandlerSets)
	app.POST("/rules/add", roles.SuperRolesAdd)
	app.POST("/rules/update", roles.SuperRoleUpdate)
	server := httptest.NewServer(app)
	defer server.Close()
	token := func(user string) string { v, e := factory.JwtAuth(factory.Token{Username: user}); must(e); return v }
	post := func(path, user string, body any) {
		t.Helper()
		b, e := json.Marshal(body)
		must(e)
		r := httptest.NewRequest("POST", path, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token(user))
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		var result common.Resp
		must(json.Unmarshal(w.Body.Bytes(), &result))
		if result.Code != 1200 {
			t.Fatalf("%s: %d %s", path, result.Code, result.Text)
		}
	}
	policy := model.CoreRules{Desc: "PV010", Dialect: "hbase", Scope: "data_source", AuditRole: model.JSON(`{"hbase":{"HBaseForbidScan":true,"HBaseForceMask":true}}`)}
	// The normal UI omits a nil Definition.
	post("/rules/add", "admin", map[string]any{"desc": policy.Desc, "dialect": policy.Dialect, "audit_role": policy.AuditRole})
	must(db.First(&policy).Error)
	source := model.CoreDataSource{Source: "PV010", DBType: model.DBTypeHBase, RuleId: int(policy.ID), Principal: "pv010_reviewer", IsQuery: 1, EnvironmentTag: "test", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: &api.HBaseConnectionConfig{Address: "127.0.0.1", Port: port, Namespace: "demo", ProbeTable: "events", Transport: "buffered", Protocol: "binary", AuthMode: "simple"}}}
	if r := managedb.SuperCreateSource(&source); r.Code != 1200 {
		t.Fatal(r.Text)
	}
	cfg, err := websocket.NewConfig(strings.Replace(server.URL, "http://", "ws://", 1)+"/query/results?source_id="+source.SourceId, server.URL)
	must(err)
	cfg.Protocol = []string{token(reader)}
	ws, err := websocket.DialConfig(cfg)
	must(err)
	defer ws.Close()
	const get = `{"op":"get","table":"events","row":{"encoding":"utf8","value":"abc"},"columns":[{"family":"cf","qualifier":{"encoding":"utf8","value":"q"}}]}`
	scan := strings.NewReplacer(`"get"`, `"scan"`, `"row"`, `"prefix"`).Replace(get)
	type reply struct {
		Status  bool               `msgpack:"status"`
		Export  bool               `msgpack:"export"`
		Error   string             `msgpack:"error"`
		Results []*api.QueryResult `msgpack:"results"`
	}
	read := func(text string) reply {
		t.Helper()
		must(ws.SetDeadline(time.Now().Add(20 * time.Second)))
		b, e := msgpack.Marshal(map[string]any{"sql": text, "schema": "demo"})
		must(e)
		must(websocket.Message.Send(ws, b))
		must(websocket.Message.Receive(ws, &b))
		var r reply
		must(msgpack.Unmarshal(b, &r))
		return r
	}
	denied := func(stage string) {
		t.Helper()
		r := read(get)
		if !r.Status || r.Export || len(r.Results) != 0 {
			t.Fatalf("expected no access: %s", stage)
		}
		t.Log(stage)
	}
	grant := func(ids ...string) {
		b, e := json.Marshal(model.PermissionList{QuerySource: ids})
		must(e)
		must(db.Model(&group).Update("permissions", model.JSON(b)).Error)
	}
	apply := func(export int) model.CoreQueryOrder {
		post("/query/post", reader, map[string]any{"source_id": source.SourceId, "export": export, "text": "fixture"})
		var order model.CoreQueryOrder
		must(db.Last(&order).Error)
		if order.Status != 1 || order.WorkId == "" {
			t.Fatal("pending order missing")
		}
		return order
	}
	approve := func(order model.CoreQueryOrder) {
		post("/approve/agreed", source.Principal, map[string]string{"work_id": order.WorkId})
	}
	first := apply(0)
	denied("approval pending")
	approve(first)
	denied("approved but no explicit grant")
	grant(source.SourceId)
	masked := func(export bool) {
		t.Helper()
		r := read(get)
		if r.Error != "" || r.Status || r.Export != export || len(r.Results) != 1 || len(r.Results[0].Data) != 1 {
			t.Fatalf("expected masked result export=%v, status=%v, error=%s", export, r.Status, r.Error)
		}
		for _, key := range []string{"row_key", "qualifier", "value"} {
			if r.Results[0].Data[0][key] != "******" {
				t.Fatal("unmasked " + key)
			}
		}
	}
	masked(false)
	t.Log("granted, masked, export denied")
	if r := read(scan); !strings.Contains(r.Error, "HBaseForbidScan") || len(r.Results) != 0 {
		t.Fatal("scan policy missing: " + r.Error)
	}
	grant()
	denied("revoked on open socket")
	grant(source.SourceId)
	must(db.Model(&first).Update("approval_time", time.Now().Add(-time.Hour).Format("2006-01-02 15:04")).Error)
	denied("approval expired")
	must(db.First(&first).Error)
	if first.Status != 3 {
		t.Fatal("expired order still active")
	}
	second := apply(1)
	approve(second)
	masked(true)
	t.Log("new approval, masked, export allowed")
	post("/rules/update", "admin", map[string]any{"id": policy.ID, "desc": policy.Desc, "dialect": "hbase", "audit_role": model.JSON(`{"hbase":{"HBaseRequireLimit":true,"HBaseForceMask":true}}`)})
	if r := read(scan); !strings.Contains(r.Error, "HBaseRequireLimit") || r.Export || len(r.Results) != 0 {
		t.Fatal("revised policy missing: " + r.Error)
	}
	var records []model.CoreQueryRecord
	must(db.Order("id").Find(&records).Error)
	if len(records) != 4 || records[0].SQL != get || records[0].WorkId != first.WorkId || records[0].Source != source.Source || records[0].Schema != "demo" || records[1].SQL != scan || !strings.Contains(records[1].Audit, "HBaseForbidScan") || records[2].WorkId != second.WorkId || !strings.Contains(records[3].Audit, "HBaseRequireLimit") {
		t.Fatal("unexpected persisted audit trail")
	}
	t.Log("live policy change and four query audit records verified")
}
