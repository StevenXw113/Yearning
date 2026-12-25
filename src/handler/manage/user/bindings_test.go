package user

import (
	"Yearning-go/internal/handlertest"
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"Yearning-go/src/scheduler"
	"context"
	"encoding/json"
	"engine/governance"
	"github.com/cookieY/yee"
	"github.com/cookieY/yee/logger"
	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLocalRoleLifecycle(t *testing.T) {
	dsn := os.Getenv("YEARNING_LOCAL_ROLE_TEST_DSN")
	if dsn == "" {
		t.Skip("local isolated fixture only")
	}
	cfg, err := mysqldriver.ParseDSN(dsn)
	if err != nil || cfg.Net != "tcp" || cfg.Addr != "127.0.0.1:13306" || cfg.DBName != "" {
		t.Fatal("expected loopback test server with no selected DB")
	}
	admin, err := gorm.Open(mysql.Open(dsn))
	if err != nil {
		t.Fatal("metadata connection failed")
	}
	ap, _ := admin.DB()
	defer ap.Close()
	name := "role_fixture_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if admin.Exec("CREATE DATABASE `"+name+"`").Error != nil {
		t.Fatal("fixture creation failed")
	}
	defer func() {
		if admin.Exec("DROP DATABASE `"+name+"`").Error != nil {
			t.Error("fixture cleanup failed")
		}
	}()
	cfg.DBName = name
	db, err := gorm.Open(mysql.Open(cfg.FormatDSN()))
	if err != nil {
		t.Fatal("fixture connection failed")
	}
	pool, _ := db.DB()
	defer pool.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.AutoMigrate(&model.CoreMember{}, &model.CoreDataSource{}, &model.CoreMemberRole{}, &model.CoreMemberRoleEvent{}, &model.CoreQueryRecord{}, &model.CoreSqlOrder{}))
	p := permission.NewPermissionService(db)
	prod := model.CoreDataSource{SourceId: "prod", IsProduction: true, FlowID: 1}
	dev := model.CoreDataSource{SourceId: "dev", EnvironmentTag: "test", IsQuery: 2}
	must(db.Create(&prod).Error)
	must(db.Create(&dev).Error)
	for _, u := range []string{"admin", "operator", "other"} {
		must(db.Create(&model.CoreMember{Username: u}).Error)
	}
	var firstAdmin model.CoreMember
	must(db.Where("username=?", "admin").Take(&firstAdmin).Error)
	must(db.Create(&model.CoreMemberRole{MemberID: firstAdmin.ID, Role: permission.SystemAdmin}).Error)
	if !p.Equal(&permission.Control{User: "operator", Kind: vars.QUERY, SourceId: "dev"}) || p.CanSubmitProduction("operator", &prod) {
		t.Fatal("incorrect defaults")
	}
	save := func(actor string, in roleSettings) error {
		return db.Transaction(func(tx *gorm.DB) error { return replaceRoles(tx, actor, in) })
	}
	in := roleSettings{Username: "operator", Roles: []string{permission.Auditor, permission.Developer}}
	if save("other", in) == nil || save("operator", in) == nil || save("admin", roleSettings{Username: "operator", Roles: []string{"operations"}}) == nil {
		t.Fatal("invalid role mutation")
	}
	must(save("admin", in))
	if save("admin", in) == nil || !p.CanSubmitProduction("operator", &prod) || p.CanViewRecords("operator") {
		t.Fatal("version or role check")
	}
	must(db.Create(&model.CoreQueryRecord{WorkId: "query-summary", SQL: "sensitive"}).Error)
	rows, err := auditSummaries(db, "operator")
	must(err)
	if len(rows) != 1 || rows[0].WorkID != "query-summary" {
		t.Fatal("audit summary")
	}
	if _, err := auditSummaries(db, "other"); err == nil {
		t.Fatal("tester read summaries")
	}
	in.Version++
	in.Disabled = true
	must(save("admin", in))
	if p.HasRole("operator", permission.Tester) {
		t.Fatal("disabled")
	}
	in.Version++
	in.Disabled = false
	in.Roles = []string{permission.SystemAdmin}
	must(save("admin", in))
	if !p.CanViewRecords("operator") || save("operator", roleSettings{Username: "operator", Roles: []string{}, Disabled: true}) == nil {
		t.Fatal("admin protection")
	}
	var filter directorySearch
	filter.Expr.Role = permission.SystemAdmin
	page, err := listMembers(db, filter)
	must(err)
	if page.Total != 2 || !slices.Contains(page.Data[0].Roles, permission.Tester) {
		t.Fatal("directory role filter")
	}
	var n int64
	must(db.Model(&model.CoreMemberRoleEvent{}).Count(&n).Error)
	if n != 3 {
		t.Fatal("role history")
	}
	checkLocalProductionFlow(t, db, prod, dev)
}

func checkLocalProductionFlow(t *testing.T, db *gorm.DB, prod, dev model.CoreDataSource) {
	t.Helper()
	previous := model.DB()
	model.UseDB(db)
	defer model.UseDB(previous)
	old := model.DefaultLogger
	model.DefaultLogger = logger.DefaultLogger
	defer func() { model.DefaultLogger = old }()
	i18n.MakeBuild(i18n.CN)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.AutoMigrate(&model.CoreWorkflowTpl{}, &model.CoreWorkflowDetail{}, &model.CoreSqlOrder{}, &model.CoreSqlRecord{}, &model.CoreGlobalConfiguration{}))
	must(db.Create(&model.CoreGlobalConfiguration{}).Error)
	must(db.Create(&model.CoreWorkflowTpl{ID: 1, Production: true, Steps: model.JSON(`[{"desc":"submit"},{"desc":"review"}]`)}).Error)
	for user, role := range map[string]string{"submit": permission.Developer, "arch": permission.Approver, "arch2": permission.Approver} {
		account := model.CoreMember{Username: user, RoleVersion: 1}
		must(db.Create(&account).Error)
		must(db.Create(&model.CoreMemberRole{MemberID: account.ID, Role: role}).Error)
	}
	o := model.CoreSqlOrder{SourceId: prod.SourceId, SourceRevision: model.SourceRevision(&prod), WorkId: "fixture-work", Username: "submit", Status: model.OrderStatusAuditing, Type: 1, SQL: "UPDATE fixture SET v=2 WHERE id=1", Assigned: "arch,arch2", CurrentStep: 1, Delay: "manual", Relevant: model.JSON(`["operator","submit","arch","arch2"]`)}
	must(db.Create(&o).Error)
	if !audit.CanReviewProduction(&o, &prod, "arch") || audit.CanReviewProduction(&o, &prod, "operator") || audit.CanReviewProduction(&o, &dev, "arch") {
		t.Fatal("architect recheck scope")
	}

	req := &audit.Confirm{WorkId: o.WorkId, Flag: 1}
	for _, actor := range []string{"submit", "non-role", "operator"} {
		if audit.MultiAuditOrder(req, actor).Code == 1200 {
			t.Fatalf("invalid review by %s", actor)
		}
	}
	if r := audit.MultiAuditOrder(req, "arch"); r.Code != 1200 {
		t.Fatalf("valid review failed: %v", r.Text)
	}
	if audit.MultiAuditOrder(req, "arch2").Code == 1200 {
		t.Fatal("second group member approved twice")
	}
	var approved model.CoreSqlOrder
	must(db.First(&approved, o.ID).Error)
	if approved.Status != model.OrderStatusWaiting || approved.Assigned != "admin,operator" || approved.QueueState != "" || approved.ProductionApprover != "arch" {
		t.Fatal("wrong approval state")
	}
	for _, actor := range []string{"submit", "non-role", "arch"} {
		if audit.QueueOrder(&approved, actor, 0, "", model.OrderStatusWaiting) == nil {
			t.Fatalf("invalid confirmation by %s", actor)
		}
	}
	must(db.Model(&model.CoreMemberRole{}).Where("role=?", permission.Approver).Update("role", permission.Auditor).Error)
	if audit.CanReviewProduction(&o, &prod, "arch") || audit.QueueOrder(&approved, "operator", 0, "", model.OrderStatusWaiting) == nil {
		t.Fatal("approval survived role revocation")
	}
	must(db.Model(&model.CoreMemberRole{}).Where("role=?", permission.Auditor).Update("role", permission.Approver).Error)
	if r := audit.ExecuteOrder(&audit.Confirm{WorkId: approved.WorkId}, "operator"); r.Code != 1200 {
		t.Fatalf("immediate execution: %v", r.Text)
	}
	var queued model.CoreSqlOrder
	must(db.First(&queued, o.ID).Error)
	if queued.QueueActor != "operator" || queued.QueueState != "queued" || queued.QueueAfter != "" {
		t.Fatal("confirmation not durable")
	}
	// No worker runs in this isolated metadata fixture.
	must(db.Model(&queued).Update("queue_state", "done").Error)
	makeOrder := func(id, batch string) model.CoreSqlOrder {
		a := o
		a.ID, a.WorkId, a.BatchId = 0, id, batch
		must(db.Create(&a).Error)
		return a
	}
	approve := func(a model.CoreSqlOrder) model.CoreSqlOrder {
		r := &audit.Confirm{WorkId: a.WorkId, Flag: 1}
		if res := audit.MultiAuditOrder(r, "arch2"); res.Code != 1200 {
			t.Fatalf("approval: %v", res.Text)
		}
		must(db.First(&a, a.ID).Error)
		if a.QueueState != "" || a.QueueActor != "" || a.Assigned != "admin,operator" || a.ProductionApprover != "arch2" {
			t.Fatal("approval must only assign operations")
		}
		return a
	}
	first := makeOrder("scheduled", "")
	at := time.Now().Add(time.Hour).Truncate(time.Minute)
	plan := &audit.Confirm{WorkId: first.WorkId, Delay: at.UTC().Format(time.RFC3339)}
	if audit.ExecuteOrder(plan, "operator").Code == 1200 {
		t.Fatal("scheduled before approval")
	}
	first = approve(first)
	for _, actor := range []string{"submit", "arch2", "non-role", "Production Workflow", "DelayScheduler", "AutoTask Robot"} {
		if audit.CanOperateOrder(&first, actor) || audit.ExecuteOrder(plan, actor).Code == 1200 {
			t.Fatalf("scheduled by %s", actor)
		}
	}
	for _, invalid := range []string{"none", "manual", time.Now().Add(-time.Hour).Format(time.RFC3339), at.Add(24 * time.Hour).Format(time.RFC3339)} {
		if audit.ExecuteOrder(&audit.Confirm{WorkId: first.WorkId, Delay: invalid}, "operator").Code == 1200 {
			t.Fatal("accepted invalid schedule")
		}
	}
	if res := audit.ExecuteOrder(plan, "operator"); res.Code != 1200 {
		t.Fatalf("schedule: %v", res.Text)
	}
	if audit.ExecuteOrder(&audit.Confirm{WorkId: first.WorkId}, "operator").Code == 1200 {
		t.Fatal("duplicate execution")
	}
	must(db.First(&first, first.ID).Error)
	if first.QueueAfter != at.Format("2006-01-02 15:04") || first.QueueActor != "operator" || first.QueueState != "queued" || first.Delay != "manual" || !audit.CanExecuteOrder(first.WorkId, "operator") {
		t.Fatal("invalid scheduled intent or approval digest")
	}
	q := scheduler.New(func() *gorm.DB { return db }, governance.Defaults())
	q.RunOne(t.Context(), first.ID, func(context.Context, *model.CoreSqlOrder) (bool, error) {
		t.Fatal("claimed a scheduled order before the chosen time")
		return false, nil
	})
	must(db.Model(&first).Update("queue_state", "done").Error)
	a, b := makeOrder("b1", "project"), makeOrder("b2", "project")
	approve(b)
	var operator model.CoreMember
	must(db.Where("username = ?", "operator").First(&operator).Error)
	key := model.C.General.SecretKey
	defer func() { model.C.General.SecretKey = key }()
	model.C.General.SecretKey = uuid.NewString()
	app := yee.New()
	app.Use(handlertest.Claims)
	app.POST("/batch", audit.BatchExecute)
	token, err := factory.JwtAuth(factory.Token{Username: operator.Username, MemberID: operator.ID})
	must(err)
	requestBatch := func() {
		t.Helper()
		body, err := json.Marshal(audit.Confirm{BatchId: a.BatchId, Delay: plan.Delay})
		must(err)
		req := httptest.NewRequest("POST", "/batch", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("batch response status: %d", w.Code)
		}
	}
	requestBatch()
	must(db.First(&b, b.ID).Error)
	if b.QueueState != "" {
		t.Fatal("partial project scheduled")
	}
	approve(a)
	requestBatch()
	must(db.First(&a, a.ID).Error)
	must(db.First(&b, b.ID).Error)
	if a.QueueState != "queued" || b.QueueState != "sequenced" || a.QueueAfter != first.QueueAfter || b.QueueAfter != first.QueueAfter || a.QueueActor != operator.Username || b.QueueActor != operator.Username {
		t.Fatal("project schedule not persisted in sequence")
	}
	direct := model.CoreSqlOrder{SourceId: dev.SourceId, SourceRevision: model.SourceRevision(&dev), WorkId: "fixture-dev", Username: o.Username, Status: model.OrderStatusWaiting, Type: 1, SQL: o.SQL, Delay: "none", ChangeReview: model.ChangeReview{TestExempt: true}, ChangeSummary: model.ChangeSummary{ChangeEngine: "MySQL"}}
	must(db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&direct).Error; err != nil {
			return err
		}
		return audit.FinalizeTestSubmission(tx, &direct)
	}))
	var result model.CoreSqlOrder
	must(db.First(&result, direct.ID).Error)
	if result.QueueActor != o.Username || result.QueueState != "queued" || result.ProductionApprover != "" || result.RequiresDBAApproval {
		t.Fatal("test order was not queued directly")
	}
}
