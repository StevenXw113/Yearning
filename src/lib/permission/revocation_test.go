package permission

import (
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"github.com/cookieY/yee/logger"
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

func TestRevocationIsAuthoritativeAcrossServices(t *testing.T) {
	previous := model.DefaultLogger
	model.DefaultLogger = logger.DefaultLogger
	t.Cleanup(func() { model.DefaultLogger = previous; InvalidateAll() })
	InvalidateAll()
	var revoked atomic.Bool
	db := permissionDB(t, func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreGrained:
			*dest = model.CoreGrained{Group: model.JSON(`["role"]`)}
		case *model.CoreRoleGroup:
			if revoked.Load() {
				*dest = model.CoreRoleGroup{Permissions: model.JSON(`{"query_source":[]}`)}
			} else {
				*dest = model.CoreRoleGroup{Permissions: model.JSON(`{"query_source":["source"]}`)}
			}
		default:
			tx.AddError(errors.New("unexpected permission read"))
		}
		tx.RowsAffected = 1
	})
	first, second := NewPermissionService(db), NewPermissionService(db)
	control := &Control{User: "revocation-user", Kind: vars.QUERY, SourceId: "source"}
	if !first.Equal(control) {
		t.Fatal("initial grant missing")
	}
	revoked.Store(true) // A different application committed revocation; no local invalidation.
	var workers sync.WaitGroup
	for range 32 {
		workers.Go(func() {
			if first.Equal(control) || second.Equal(control) {
				t.Error("committed revocation was bypassed by a cached grant")
			}
		})
	}
	workers.Wait()
}

func TestPermissionReadFailureDiscardsPartialGrants(t *testing.T) {
	previous := model.DefaultLogger
	model.DefaultLogger = logger.DefaultLogger
	t.Cleanup(func() { model.DefaultLogger = previous; InvalidateAll() })
	for _, malformed := range []bool{false, true} {
		InvalidateAll()
		var groups atomic.Int32
		db := permissionDB(t, func(tx *gorm.DB) {
			switch dest := tx.Statement.Dest.(type) {
			case *model.CoreGrained:
				*dest = model.CoreGrained{Group: model.JSON(`["valid","broken"]`)}
			case *model.CoreRoleGroup:
				if groups.Add(1) == 1 {
					*dest = model.CoreRoleGroup{Permissions: model.JSON(`{"query_source":["source"]}`)}
				} else if malformed {
					*dest = model.CoreRoleGroup{Permissions: model.JSON(`invalid-json`)}
				} else {
					tx.AddError(errors.New("permission database unavailable"))
				}
			}
			tx.RowsAffected = 1
		})
		if NewPermissionService(db).Equal(&Control{User: "partial-user", Kind: vars.QUERY, SourceId: "source"}) {
			t.Fatal("partial permission read granted access")
		}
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
	if err := db.AutoMigrate(&model.CoreGrained{}, &model.CoreRoleGroup{}); err != nil {
		t.Fatal("metadata fixture migration failed")
	}
	group := model.CoreRoleGroup{GroupId: "security-role", Name: "security fixture", Permissions: model.JSON(`{"query_source":["security-source"]}`)}
	if err := db.Create(&group).Error; err != nil {
		t.Fatal("fixture role creation failed")
	}
	if err := db.Create(&model.CoreGrained{Username: "security-reader", Group: model.JSON(`["security-role"]`)}).Error; err != nil {
		t.Fatal("fixture assignment creation failed")
	}
	first, second := NewPermissionService(db), NewPermissionService(db)
	control := &Control{User: "security-reader", Kind: vars.QUERY, SourceId: "security-source"}
	if !first.Equal(control) {
		t.Fatal("live fixture grant missing")
	}
	if err := db.Model(&model.CoreRoleGroup{}).Where("group_id = ?", "security-role").Update("permissions", model.JSON(`{"query_source":[]}`)).Error; err != nil {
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
