package service

import (
	"fmt"
	"os"
	"testing"
	"time"

	"Yearning-go/src/model"

	"github.com/cookieY/yee/logger"
	driver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// TestArchiveOnce 集成用例（YEARING_TEST_META_DSN 指向可写 MySQL，缺省跳过）：
// 建齐 6+6 张表 → 植入终态/非终态工单与明细、过期查询日志 → 归档一轮 →
// 验证：终态工单连同明细迁走、非终态与未到期保留、重复归档幂等、查询日志迁走。
func TestArchiveOnce(t *testing.T) {
	dsn := os.Getenv("YEARING_TEST_META_DSN")
	if dsn == "" {
		t.Skip("未设置 YEARING_TEST_META_DSN，跳过集成用例")
	}
	// Each run owns a fresh database so shuffled/repeated tests never erase
	// an existing metadata database or a previous run's retained evidence.
	cfg, err := driver.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid metadata test configuration")
	}
	base, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal("cannot connect to metadata test database")
	}
	pool, err := base.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	cfg.DBName = fmt.Sprintf("yearning_archive_test_%x", time.Now().UnixNano())
	if err := base.Exec("CREATE DATABASE `" + cfg.DBName + "`").Error; err != nil {
		t.Fatal("cannot create isolated archive test database")
	}
	dsn = cfg.FormatDSN()
	t.Logf("isolated archive database=%s", cfg.DBName)
	logger.LogCreator(3)
	gdb, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("连接元库失败: %v", err)
	}
	db := gdb.Session(&gorm.Session{AllowGlobalUpdate: true})
	previousDB := model.DB()
	model.UseDB(gdb) // RunArchiveOnce 内部走 model.DB()
	defer model.UseDB(previousDB)
	isolatedPool, err := gdb.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer isolatedPool.Close()

	tables := []interface{}{
		&model.CoreSqlOrder{}, &model.CoreSqlRecord{}, &model.CoreRollback{},
		&model.CoreOrderComment{}, &model.CoreWorkflowDetail{},
		&model.CoreQueryRecord{},
		&model.CoreSqlOrderArchive{}, &model.CoreSqlRecordArchive{}, &model.CoreRollbackArchive{},
		&model.CoreOrderCommentArchive{}, &model.CoreWorkflowDetailArchive{},
		&model.CoreQueryRecordArchive{},
	}
	for _, tb := range tables {
		if err := db.AutoMigrate(tb); err != nil {
			t.Fatalf("migrate %T: %v", tb, err)
		}
	}
	defer func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			t.Logf("retained archive database=%s", cfg.DBName)
			return
		}
		_ = base.Exec("DROP DATABASE `" + cfg.DBName + "`").Error
	}()

	old := time.Now().AddDate(0, 0, -400).Format("2006-01-02 15:04")
	recent := time.Now().AddDate(0, 0, -3).Format("2006-01-02 15:04")

	// 植入：W-OLD 终态(完成)带明细/回滚/流水；W-AUDIT 非终态(审核中)带明细；W-RECENT 终态但未到期。
	// 用 gorm 结构体 Create：列多且多有 NOT NULL 约束，手写 INSERT 极易漏列。
	seedOrder := func(workId string, status int, date string) {
		o := model.CoreSqlOrder{
			WorkId: workId, Username: "u", Status: uint(status), Type: 1, Backup: 0,
			IDC: "idc-demo", Source: "demo-mysql", SourceId: "src-" + workId,
			DataBase: "demo", Table: "", Date: date,
			SQL: "SELECT " + workId, Text: workId, Assigned: "admin",
			Delay: "none", RealName: "tester", CurrentStep: 1,
		}
		if err := db.Create(&o).Error; err != nil {
			t.Fatalf("seed order %s: %v", workId, err)
		}
	}
	seedOrder("W-OLD", 1, old)
	seedOrder("W-AUDIT", 2, old)
	seedOrder("W-RECENT", 1, recent)

	mustCreate := func(v interface{}) {
		t.Helper()
		if err := db.Create(v).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	mustCreate(&model.CoreSqlRecord{WorkId: "W-OLD", SQL: "SELECT W-OLD", State: "已执行", Affectrow: 1, Time: old})
	mustCreate(&model.CoreSqlRecord{WorkId: "W-AUDIT", SQL: "SELECT W-AUDIT", State: "已执行", Affectrow: 1, Time: old})
	mustCreate(&model.CoreRollback{WorkId: "W-OLD", SQL: "ROLLBACK"})
	mustCreate(&model.CoreWorkflowDetail{WorkId: "W-OLD", Username: "u", Time: old, Action: "executed"})
	for i := 0; i < 3; i++ {
		mustCreate(&model.CoreQueryRecord{WorkId: "Q-OLD", SQL: "SELECT * FROM t", ExTime: 10, Time: old, Source: "s", Schema: "db", Audit: ""})
	}

	prevDays := model.C.General.ArchiveDays
	model.C.General.ArchiveDays = 180
	defer func() { model.C.General.ArchiveDays = prevDays }()

	orders, queryRecords := RunArchiveOnce()
	if orders != 1 {
		t.Fatalf("应归档 1 单（终态且到期），实际 %d", orders)
	}
	if queryRecords != 3 {
		t.Fatalf("应归档 3 行查询日志，实际 %d", queryRecords)
	}

	// 终态工单 + 明细全部迁走
	assertTableCount(t, db, "core_sql_orders", "work_id='W-OLD'", 0)
	assertTableCount(t, db, "core_sql_records", "work_id='W-OLD'", 0)
	assertTableCount(t, db, "core_rollbacks", "work_id='W-OLD'", 0)
	assertTableCount(t, db, "core_workflow_details", "work_id='W-OLD'", 0)
	assertTableCount(t, db, "core_sql_orders_archive", "work_id='W-OLD'", 1)
	assertTableCount(t, db, "core_sql_records_archive", "work_id='W-OLD'", 1)
	assertTableCount(t, db, "core_rollbacks_archive", "work_id='W-OLD'", 1)
	// 非终态（审核中）与未到期工单必须保留
	assertTableCount(t, db, "core_sql_orders", "work_id='W-AUDIT'", 1)
	assertTableCount(t, db, "core_sql_records", "work_id='W-AUDIT'", 1)
	assertTableCount(t, db, "core_sql_orders", "work_id='W-RECENT'", 1)
	// 查询日志迁走
	assertTableCount(t, db, "core_query_records", "1=1", 0)
	assertTableCount(t, db, "core_query_records_archive", "1=1", 3)

	// 幂等：重跑一轮，无迁移、无报错、无重复行
	orders2, q2 := RunArchiveOnce()
	if orders2 != 0 || q2 != 0 {
		t.Fatalf("重跑应无迁移: orders=%d q=%d", orders2, q2)
	}
	assertTableCount(t, db, "core_sql_orders_archive", "work_id='W-OLD'", 1)
	assertTableCount(t, db, "core_query_records_archive", "1=1", 3)
}

func assertTableCount(t *testing.T, db *gorm.DB, table, where string, want int64) {
	t.Helper()
	var n int64
	if err := db.Table(table).Where(where).Count(&n).Error; err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	if n != want {
		t.Fatalf("%s WHERE %s = %d, want %d", table, where, n, want)
	}
}
