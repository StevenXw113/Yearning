package audit

import (
	"database/sql"
	"engine/api"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"Yearning-go/src/i18n"
	"Yearning-go/src/model"
	"github.com/go-sql-driver/mysql"
	driver "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestOSCConfirmationAtomicAndIdempotentLive(t *testing.T) {
	dsn := os.Getenv("YEARNING_OSC_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated MySQL test DSN required")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid test DSN")
	}
	cfg.DBName = ""
	cfg.MultiStatements = false
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := fmt.Sprintf("pv009_host_%d", time.Now().UnixNano())
	if _, err = admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE " + name)
	cfg.DBName = name
	db, err := gorm.Open(driver.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	if err = db.AutoMigrate(&model.CoreSqlOrder{}, &model.CoreSqlRecord{}, &model.CoreWorkflowDetail{}); err != nil {
		t.Fatal(err)
	}
	previous := workOrderDB
	workOrderDB = func() *gorm.DB { return db }
	defer func() { workOrderDB = previous }()
	i18n.MakeBuild(i18n.CN)
	order := model.CoreSqlOrder{WorkId: name, SQL: "ALTER TABLE fixture ADD COLUMN added int NULL", SQLRevision: 3, DDLMethod: model.DDLMethodGhost, Status: model.OrderStatusExecuting}
	if err = db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	policy := executionPolicy(t, "mysql", &api.AuditRole{})
	if _, err = prepareExecution(db, &order, 0, &policy, &api.AuditRole{}); err != nil {
		t.Fatal(err)
	}
	rep := &api.OSCReply{Ok: true, JobID: name, State: "succeeded", Owner: "fixture", Epoch: 1, OrderDigest: api.OSCOrderDigest(order.WorkId, order.SourceId, order.DataBase, order.SQL, order.SQLRevision), Evidence: `{"committed":true,"target_hash":"` + strings.Repeat("ab", 32) + `","old_hash":"` + strings.Repeat("cd", 32) + `"}`}
	if err = db.Exec(`CREATE TRIGGER reject_history BEFORE INSERT ON core_workflow_details FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='PV009 injected workflow failure'`).Error; err != nil {
		t.Fatal(err)
	}
	if persistOSCConfirmation(&order, "test", rep) == nil {
		t.Fatal("audit failure reported completion")
	}
	var current model.CoreSqlOrder
	var record model.CoreSqlRecord
	if err = db.First(&current, "work_id=?", name).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.First(&record, "work_id=?", name).Error; err != nil {
		t.Fatal(err)
	}
	if current.Status != model.OrderStatusExecuting || record.ExecutionState != "unknown" || record.AttemptState != "unknown" {
		t.Fatal("failed audit transaction changed state")
	}
	if err = db.Exec("DROP TRIGGER reject_history").Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	failures := make(chan error, 16)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := persistOSCConfirmation(&order, "OSCReconciler", rep); err != nil {
				failures <- err
			}
		}()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	db.First(&current, "work_id=?", name)
	db.First(&record, "work_id=?", name)
	var count int64
	if err = db.Model(&model.CoreWorkflowDetail{}).Where("work_id=?", name).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if current.Status != model.OrderStatusFinished || record.ExecutionState != "succeeded" || record.AttemptState != "succeeded" || count != 1 {
		t.Fatalf("confirmation mismatch: status=%d record=%s history=%d", current.Status, record.ExecutionState, count)
	}
	changed := order
	changed.SQLRevision++
	if persistOSCConfirmation(&changed, "test", rep) == nil {
		t.Fatal("changed SQL revision accepted")
	}
	unknown := *rep
	unknown.State = "unknown"
	if persistOSCConfirmation(&order, "test", &unknown) == nil {
		t.Fatal("unknown result completed order")
	}
}
