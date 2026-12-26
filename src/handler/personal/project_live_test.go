package personal

import (
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"bytes"
	"database/sql"
	"encoding/json"
	"engine/api"
	"fmt"
	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"github.com/go-sql-driver/mysql"
	driver "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// A disposable metadata schema and the package's in-process checking engine.
// No connection to the configured application data sources is needed.
func TestMultiEngineProjectLive(t *testing.T) {
	dsn := os.Getenv("YEARNING_OSC_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated metadata fixture required")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid private DSN")
	}
	cfg.DBName = ""
	cfg.MultiStatements = false
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	cfg.DBName = fmt.Sprintf("project_fixture_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE DATABASE " + cfg.DBName); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE " + cfg.DBName)
	db, err := gorm.Open(driver.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err := db.AutoMigrate(&model.CoreRules{}, &model.CoreSqlOrder{}, &model.CoreDataSource{}, &model.CoreWorkflowTpl{}, &model.CoreWorkflowDetail{}, &model.CoreOrderRelevant{}, &model.CoreMember{}, &model.CoreCustomRule{}); err != nil {
		t.Fatal(err)
	}
	old, general := model.DB(), model.C.General
	defer func() { model.UseDB(old); model.C.General = general; activeSubmission.Store(nil) }()
	model.UseDB(db)
	saved := model.DefaultLogger
	defer func() { model.DefaultLogger = saved }()
	model.DefaultLogger = yeelogger.DefaultLogger
	i18n.MakeBuild(i18n.CN)
	model.C.General.SecretKey = "isolated-project-fixture-secret"
	model.C.General.RpcAddr = autoTaskEngineURL
	app := yee.New()
	app.Use(factory.JwtMiddleware(model.JwtSigningKey()))
	app.POST("/post", BatchOrderPost)

	token, err := factory.JwtAuth(factory.Token{Username: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path string, body any) []byte {
		t.Helper()
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w.Body.Bytes()
	}
	exchange := &submissionExchange{reply: &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 2}}}, requests: make(chan api.CheckRequest, 32)}
	activeSubmission.Store(exchange)
	ddl, dml := 0, 1
	items := []batchItem{
		{Type: &ddl, SourceId: "mysql", DataBase: "inventory", SQL: "ALTER TABLE a ADD x INT"},
		{Type: &dml, SourceId: "mongodb", DataBase: "documents", SQL: `{"insert":"fixture","documents":[{"value":1}]}`},
		{Type: &dml, SourceId: "redis", DataBase: "db0", SQL: "SET fixture value EX 60"},
		{Type: &dml, SourceId: "postgres", DataBase: "app", SQL: "UPDATE a SET x=1 WHERE id=1"},
		{Type: &ddl, SourceId: "doris", DataBase: "warehouse", SQL: "CREATE TABLE fixture (id INT) DISTRIBUTED BY HASH(id) BUCKETS 1"},
	}
	for _, dialect := range []string{"mysql", "mongodb", "redis", "postgres", "doris"} {
		row := submissionPolicy(t, dialect, &api.AuditRole{})
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, name := range []string{"mysql", "mongodb", "redis", "postgres", "doris", "test", "readonly"} {
		tpl := model.CoreWorkflowTpl{Source: name, Steps: model.JSON(fmt.Sprintf(`[{"auditor":["admin"]},{"auditor":["review-%s"]}]`, name))}
		if err := db.Create(&tpl).Error; err != nil {
			t.Fatal(err)
		}
		s := model.CoreDataSource{SourceId: name, Source: name, IP: "fixture.invalid", Port: 3306, Username: "fixture", Password: enc.Encrypt(model.C.General.SecretKey, "fixture"), FlowID: int(tpl.ID), EnvironmentTag: "production", IsProduction: true, DBType: []int{0, 2, 3, 1, 4, 3, 1}[i]}
		switch name {
		case "test":
			s.EnvironmentTag = "test"
			s.IsProduction = false
		case "readonly":
			s.IsQuery = 1
		case "mongodb":
			s.Connection = &api.ConnectionConfig{Kind: name, MongoDB: &api.MongoConnectionConfig{Address: s.IP, Port: 27017, AuthDB: "admin"}}
		case "redis":
			s.Connection = &api.ConnectionConfig{Kind: name, Redis: &api.RedisConnectionConfig{Address: s.IP, Port: 6379, Mode: "cluster"}}
		case "postgres":
			s.Connection = &api.ConnectionConfig{Kind: name, Postgres: &api.PostgresConnectionConfig{Address: s.IP, Port: 5432, Database: "inventory", SSLMode: "disable"}}
		}
		if err := db.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}
	post := func(rows []batchItem, ok bool) {
		t.Helper()
		raw := request("POST", "/post", batchOrderReq{Items: rows, TxMode: 1, Backup: 1, Delay: "none"})
		var response struct {
			Code int
			Text string
		}
		if json.Unmarshal(raw, &response) != nil || (response.Code == 1200) != ok {
			t.Fatalf("submission: %s", raw)
		}
	}
	for _, name := range []string{"test", "readonly"} {
		bad := items[2]
		bad.SourceId = name
		post([]batchItem{items[0], bad}, false)
	}
	bad := items[1]
	bad.Type = &ddl
	post([]batchItem{items[0], bad}, false)
	bad.Type = nil
	post([]batchItem{items[0], bad}, false)
	var count int64
	if err := db.Model(&model.CoreSqlOrder{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("partial project persisted")
	}
	before := exchange.calls.Load()
	post(items, true)
	var got []model.CoreSqlOrder
	if err := db.Order("id").Find(&got).Error; err != nil || len(got) != len(items) || exchange.calls.Load()-before != int32(len(items)) {
		t.Fatalf("expected five independently checked children, got %d", len(got))
	}
	for i, o := range got {
		it := items[i]
		if o.BatchId == "" || o.BatchId != got[0].BatchId || o.SourceId != it.SourceId || o.DataBase != it.DataBase || o.Type != *it.Type || o.SQL != it.SQL || o.ChangeEngine == "" || o.Assigned != "review-"+it.SourceId || o.Status != model.OrderStatusAuditing || o.Delay != "manual" || o.TestExempt || o.QueueState != "" || (o.Backup == 1) != (i == 0) || (o.TxMode == 1) != (i == 3) {
			t.Fatalf("incorrect child %d: %s %s %s", i, o.SourceId, o.Assigned, o.ChangeEngine)
		}
	}
}
