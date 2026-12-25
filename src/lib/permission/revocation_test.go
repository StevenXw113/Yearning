package permission

import (
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func permissionDB(t *testing.T, query func(*gorm.DB)) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(mysql.New(mysql.Config{DSN: "unused@tcp(127.0.0.1:1)/unused", SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	t.Cleanup(func() { _ = pool.Close() })
	if err := db.Callback().Query().Replace("gorm:query", query); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestRoleMatrixAndRevocation(t *testing.T) {
	ac := model.CoreMember{ID: 1, Username: "person"}
	var rows []model.CoreMemberRole
	outage := false
	db := permissionDB(t, func(tx *gorm.DB) {
		switch d := tx.Statement.Dest.(type) {
		case *model.CoreMember:
			*d = ac
		case *[]model.CoreMemberRole:
			*d = rows
			if outage {
				tx.AddError(errors.New("unavailable"))
			}
		case *[]model.CoreDataSource:
			*d = []model.CoreDataSource{
				{ID: 1, SourceId: "test", EnvironmentTag: "test", IsQuery: 2}, {ID: 2, SourceId: "write", IsProduction: true}, {ID: 3, SourceId: "read", IsProduction: true, IsQuery: 1}, {ID: 4, SourceId: "conflict", EnvironmentTag: "test", IsProduction: true, IsQuery: 2}, {ID: 5, SourceId: "mixed", EnvironmentTag: "production", IsQuery: 2}, {ID: 6, SourceId: "stage", EnvironmentTag: "staging", IsQuery: 2}}
		}
		tx.RowsAffected = 1
	})
	p := NewPermissionService(db)
	for _, role := range []string{Tester, Developer, Approver, Auditor, SystemAdmin, "unknown"} {
		rows = []model.CoreMemberRole{{Role: role}}
		admin := role == SystemAdmin
		dev := role == Developer || admin
		perms := p.CreatePermissionList(ac.Username)
		if !slices.Contains(perms.QuerySource, "test") || slices.Contains(perms.QuerySource, "read") != admin || slices.Contains(perms.QuerySource, "mixed") || slices.Contains(perms.QuerySource, "conflict") || slices.Contains(perms.DDLSource, "test") != dev || slices.Contains(perms.DMLSource, "write") != dev || slices.Contains(perms.DMLSource, "read") || slices.Contains(perms.DMLSource, "stage") != admin || slices.Contains(perms.DMLSource, "conflict") || p.CanViewRecords(ac.Username) != admin || p.HasRole(ac.Username, Approver) != (admin || role == Approver) || p.HasRole(ac.Username, Auditor) != (admin || role == Auditor) {
			t.Fatalf("%s: %+v", role, perms)
		}
	}
	rows = []model.CoreMemberRole{{Role: SystemAdmin}}
	outage = true
	if p.HasRole(ac.Username, SystemAdmin) || len(p.CreatePermissionList(ac.Username).QuerySource) != 0 {
		t.Fatal("partial read granted access")
	}
	outage = false
	rows = nil
	ac.Username = "admin"
	if p.HasRole("admin", SystemAdmin) || p.HasRole("Admin", SystemAdmin) {
		t.Fatal("admin identity mismatch")
	}
	ac.Disabled = true
	if p.HasRole("admin", SystemAdmin) || len(p.CreatePermissionList("admin").QuerySource) > 0 {
		t.Fatal("disabled account")
	}
}

func TestPermissionLiveRevocationAcrossServices(t *testing.T) {
	dsn := os.Getenv("YEARING_TEST_META_DSN")
	if dsn == "" {
		t.Skip("set YEARING_TEST_META_DSN for real metadata authorization checks")
	}
	cfg, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid metadata test configuration")
	}
	admin, err := gorm.Open(mysql.New(mysql.Config{DSN: dsn}), &gorm.Config{})
	if err != nil {
		t.Fatal("metadata connection failed")
	}
	adminPool, _ := admin.DB()
	t.Cleanup(func() { adminPool.Close() })
	database := "auth_security_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := admin.Exec("CREATE DATABASE `" + database + "`").Error; err != nil {
		t.Fatal("isolated metadata fixture creation failed")
	}

	t.Cleanup(func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") != "1" {
			if err := admin.Exec("DROP DATABASE IF EXISTS `" + database + "`").Error; err != nil {
				t.Errorf("isolated metadata cleanup failed: %v", err)
			}
		}
	})

	cfg.DBName = database
	db, err := gorm.Open(mysql.New(mysql.Config{DSN: cfg.FormatDSN()}), &gorm.Config{})
	if err != nil {
		t.Fatal("isolated metadata connection failed")
	}
	pool, _ := db.DB()
	t.Cleanup(func() { pool.Close() })
	if err := db.AutoMigrate(&model.CoreMemberRole{}, &model.CoreMember{}, &model.CoreDataSource{}); err != nil {
		t.Fatal("metadata fixture migration failed")
	}
	if err := db.Create(&model.CoreMember{ID: 1, Username: "security-reader", RoleVersion: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CoreDataSource{ID: 1, SourceId: "security-source", IsQuery: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CoreMemberRole{MemberID: 1, Role: SystemAdmin}).Error; err != nil {
		t.Fatal("fixture assignment creation failed")
	}
	first, second := NewPermissionService(db), NewPermissionService(db)
	control := &Control{User: "security-reader", Kind: vars.QUERY, SourceId: "security-source"}
	if !first.Equal(control) {
		t.Fatal("live fixture grant missing")
	}
	if err := db.Where("member_id=?", 1).Delete(&model.CoreMemberRole{}).Error; err != nil {
		t.Fatal("live permission revocation failed")
	}
	var workers sync.WaitGroup
	for range 32 {
		workers.Go(func() {
			if first.Equal(control) || second.Equal(control) {
				t.Error("committed live revocation was bypassed")
			}
		})
	}
	workers.Wait()
	pool.Close()
	if first.Equal(control) {
		t.Fatal("metadata outage accepted an old grant")
	}
	t.Logf("isolated authorization fixture: %s", database)
}
