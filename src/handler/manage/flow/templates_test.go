package flow

import (
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestStepValidation(t *testing.T) {
	submit := Tpl{Desc: "submit", Type: -1}
	review := Tpl{Desc: "review", Type: 0}
	end := Tpl{Desc: "approve", Type: 1}
	for _, tc := range []struct {
		steps             []Tpl
		production, valid bool
	}{
		{[]Tpl{submit, end}, true, true},
		{[]Tpl{submit, {Desc: "approval", Type: 1, Auditor: []string{"a", "a"}}}, false, false},
		{[]Tpl{submit, review, end}, true, false},
		{[]Tpl{submit, review, end}, false, true},
		{[]Tpl{submit, end, end}, false, false},
		{[]Tpl{submit, review}, false, false},
		{[]Tpl{submit, {Desc: "execute", Type: 1, Auditor: []string{"alice"}}}, false, true},
	} {
		in := tplTypes{Steps: tc.steps, Production: tc.production, Source: "example"}
		err := validateSteps(&in)
		if (err == nil) != tc.valid {
			t.Fatalf("invalid validation outcome %+v %v", tc, err)
		}
	}
}

func TestLocalTemplateLifecycle(t *testing.T) {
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
	name := "flow_fixture_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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
	must(db.AutoMigrate(&model.CoreMember{}, &model.CoreDataSource{}, &model.CoreWorkflowTpl{}, &model.CoreSqlOrder{}))
	must(db.Create(&model.CoreMember{Username: "approver"}).Error)
	must(SeedTemplates(db))
	must(db.AutoMigrate(&model.CoreMemberRole{}))
	adminMember := model.CoreMember{Username: "admin"}
	must(db.Create(&adminMember).Error)
	must(db.Create(&model.CoreMemberRole{MemberID: adminMember.ID, Role: permission.SystemAdmin}).Error)
	must(SeedTemplates(db))
	var count int64
	must(db.Model(&model.CoreWorkflowTpl{}).Count(&count).Error)
	if count != 3 {
		t.Fatal("seed duplicated templates")
	}
	var single model.CoreWorkflowTpl
	must(db.Where("preset=?", "general-single").Take(&single).Error)
	if single.Draft || deleteTemplate(db, int(single.ID)) == nil {
		t.Fatal("preset must use fixed roles and resist deletion")
	}
	in := tplTypes{Source: "new name", ID: int(single.ID), Version: single.Version, Steps: []Tpl{{Desc: "submit"}, {Desc: "review", Type: 1, Auditor: []string{"admin"}}}}
	must(saveTemplate(db, in))
	if saveTemplate(db, in) == nil {
		t.Fatal("stale edit accepted")
	}
	must(SeedTemplates(db))
	must(db.First(&single, single.ID).Error)
	if single.Draft || single.Source != in.Source || single.Version != 2 {
		t.Fatal("edited template overwritten")
	}
	in.ID = 0
	in.Source = "custom"
	must(saveTemplate(db, in))
	var custom model.CoreWorkflowTpl
	must(db.Where("source=?", in.Source).Take(&custom).Error)
	in.ID = int(custom.ID)
	in.Version = custom.Version
	must(db.Create(&model.CoreDataSource{SourceId: "live", FlowID: in.ID, IsProduction: true}).Error)
	if saveTemplate(db, in) == nil || deleteTemplate(db, in.ID) == nil {
		t.Fatal("production template changed in place")
	}
	checkTemplateAPI(t, db, custom.ID)
	must(db.First(&single, single.ID).Error)
	if single.Version != 2 || single.Source != "new name" {
		t.Fatal("legacy migration overwrote edits")
	}
	checkRoleSteps(t, db)
}

func checkRoleSteps(t *testing.T, db *gorm.DB) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	input := tplTypes{Source: "role-review", Production: true, Steps: []Tpl{{Desc: "submit"}, {Type: 1, Desc: "approval", Auditor: []string{"approver"}}}}
	if saveTemplate(db, input) == nil {
		t.Fatal("tester assigned to approval")
	}
	var a model.CoreMember
	must(db.Where("username=?", "approver").Take(&a).Error)
	must(db.Create(&model.CoreMemberRole{MemberID: a.ID, Role: permission.Approver}).Error)
	must(saveTemplate(db, input))
	var tpl model.CoreWorkflowTpl
	must(db.Where("source=?", input.Source).Take(&tpl).Error)
	s := model.CoreDataSource{SourceId: "production", EnvironmentTag: "production", FlowID: int(tpl.ID)}
	steps, ops, err := ResolveSteps(db, &s, "author")
	must(err)
	if !slices.Equal(steps[1].Auditor, []string{"approver"}) || !slices.Equal(ops, []string{"admin"}) {
		t.Fatal("invalid candidates")
	}
	if _, _, err := ResolveSteps(db, &s, "approver"); err == nil {
		t.Fatal("self approval allowed")
	}
	must(db.Model(&a).Update("disabled", true).Error)
	if _, _, err := ResolveSteps(db, &s, "author"); err == nil {
		t.Fatal("disabled approver")
	}
}
