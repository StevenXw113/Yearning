package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/model"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
	"gorm.io/gorm/logger"
)

// Exercise GORM callbacks without opening a metadata or business database.
func maintenanceDB(t *testing.T, query func(*gorm.DB)) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: &archiveSQLStore{}, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", query); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestLegacyAccountFilter(t *testing.T) {
	for _, tc := range []struct {
		columns         []string
		valid, identity bool
	}{
		{[]string{"id", "username", "password"}, true, false},
		{[]string{"username", "oidc_identity"}, true, true},
		{[]string{"username"}, false, false},
		{[]string{"id", "oidc_identity"}, false, false},
		{nil, false, false},
	} {
		filter, err := legacyAccountFilter(tc.columns)
		if (err == nil) != tc.valid || tc.valid && (!strings.Contains(filter, "BINARY username <> 'admin'") || strings.Contains(filter, "oidc_identity IS NOT NULL") != tc.identity) {
			t.Errorf("columns %v: filter=%s error=%v", tc.columns, filter, err)
		}
	}
}

func TestMaintenanceProviderBeforeMemberCheck(t *testing.T) {
	old := model.C
	t.Cleanup(func() { model.C = old })
	const issuer = "https://identity.example.invalid"
	t.Setenv("OIDC_ENABLE", "")
	t.Setenv("OIDC_ISSUER", issuer)
	t.Setenv("OIDC_CLIENT_SECRET", "fixture-only")
	for _, mode := range []string{"platform", "deployment", "disabled", "invalid", "read failure"} {
		t.Run(mode, func(t *testing.T) {
			model.C = model.Config{}
			model.C.LocalAdmin.Enable = true
			if mode == "deployment" {
				model.C.OIDC = model.OIDCConfig{Enable: true, Issuer: issuer, ClientID: "deployment"}
			}
			checked, loaded := false, false
			db := maintenanceDB(t, func(tx *gorm.DB) {
				switch dest := tx.Statement.Dest.(type) {
				case *model.CoreGlobalConfiguration:
					loaded = true
					if mode == "read failure" {
						tx.AddError(errors.New("read failure"))
						return
					}
					raw, err := json.Marshal(model.OIDCProviderSettings{Enable: mode != "disabled", Issuer: issuer, ClientID: "platform", RedirectURI: "https://127.0.0.1:8443/sso/callback"})
					if err != nil {
						t.Fatal(err)
					}
					if mode == "invalid" {
						raw = []byte(`{}`)
					}
					dest.OIDCProvider = raw
					tx.RowsAffected = 1
				case *[]model.CoreMember:
					checked = true // No recently verified administrator.
				default:
					t.Fatalf("unexpected access to %T", dest)
				}
			})
			err := FinalizeMembers(db)
			enabled := mode == "platform" || mode == "deployment"
			if err == nil || checked != enabled || loaded != (mode != "deployment") || model.EnterpriseEnabled() != enabled || enabled && model.C.OIDC.ClientID != mode {
				t.Fatalf("mode=%s loaded=%v checked=%v err=%v", mode, loaded, checked, err)
			}
		})
	}
}

func TestGlobalConfigurationCanResumeWithoutOverwriting(t *testing.T) {
	var saved *model.CoreGlobalConfiguration
	writes := 0
	failRead := true
	db := maintenanceDB(t, func(tx *gorm.DB) {
		if failRead {
			tx.AddError(errors.New("read"))
			return
		}
		if saved == nil {
			tx.AddError(gorm.ErrRecordNotFound)
			return
		}
		*tx.Statement.Dest.(*model.CoreGlobalConfiguration) = *saved
		tx.RowsAffected = 1
	})
	if err := db.Callback().Create().Replace("gorm:create", func(tx *gorm.DB) {
		writes++
		if writes == 1 {
			tx.AddError(errors.New("write"))
			return
		}
		saved = tx.Statement.Dest.(*model.CoreGlobalConfiguration)
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	init := func(limit uint64) error {
		return ensureGlobalConfig(db, &model.Other{Limit: limit}, &model.Message{}, &model.AI{})
	}
	if init(10) == nil || writes != 0 {
		t.Fatal("created after read error")
	}
	failRead = false
	if init(10) == nil || saved != nil {
		t.Fatal("ignored insert error")
	}
	if err := init(20); err != nil {
		t.Fatal(err)
	}
	if err := init(30); err != nil {
		t.Fatal(err)
	}
	var got model.Other
	if saved == nil || writes != 2 || saved.Authorization != "global" || json.Unmarshal(saved.Other, &got) != nil || got.Limit != 20 {
		t.Fatal("did not preserve initialized configuration")
	}
}

func TestYesterdayTicketsCalendarAndRetries(t *testing.T) {
	for _, tc := range []struct{ today, yesterday string }{{"2026-01-01", "2025-12-31"}, {"2024-03-01", "2024-02-29"}} {
		t.Run(tc.today, func(t *testing.T) {
			now, err := time.ParseInLocation("2006-01-02 15:04", tc.today+" 02:15", time.FixedZone("local", 8*3600))
			if err != nil {
				t.Fatal(err)
			}
			var saved model.CoreTotalTickets
			creates, updates := 0, 0
			failCount := true
			db := maintenanceDB(t, func(tx *gorm.DB) {
				callbacks.BuildQuerySQL(tx)
				switch dest := tx.Statement.Dest.(type) {
				case *int64:
					args := tx.Statement.Vars
					if !strings.Contains(tx.Statement.SQL.String(), "date >= ? AND date < ?") || len(args) != 2 || args[0] != tc.yesterday || args[1] != tc.today {
						t.Fatalf("unexpected day: %v", args)
					}
					*dest = 9
					if tx.Statement.Table == "core_query_orders" {
						if failCount {
							tx.AddError(errors.New("count failed"))
							return
						}
						*dest = 4
					}
					tx.RowsAffected = 1
				case *model.CoreTotalTickets:
					if tx.Statement.Vars[0] != tc.yesterday {
						t.Fatal("looked up wrong day")
					}
					if saved.ID != 0 {
						*dest = saved
						tx.RowsAffected = 1
					}
				default:
					t.Fatalf("unexpected query %T", dest)
				}
			})
			if err := db.Callback().Create().Replace("gorm:create", func(tx *gorm.DB) {
				creates++
				saved = *tx.Statement.Dest.(*model.CoreTotalTickets)
				saved.ID = 1
				tx.RowsAffected = 1
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
				updates++
				if tx.Statement.Model.(*model.CoreTotalTickets).ID != 1 {
					t.Fatal("wrong row updated")
				}
				tx.RowsAffected = 1
			}); err != nil {
				t.Fatal(err)
			}
			if saveYesterdayTickets(db, now) == nil || creates+updates != 0 {
				t.Fatal("wrote a summary despite a failed count")
			}
			failCount = false
			for range 2 {
				if err := saveYesterdayTickets(db, now); err != nil {
					t.Fatal(err)
				}
			}
			if creates != 1 || updates != 1 || saved.Date != tc.yesterday || saved.TotalOrder != 9 || saved.TotalQuery != 4 {
				t.Fatalf("creates %d updates %d saved %+v", creates, updates, saved)
			}
		})
	}
}

func TestMemberFinalizationLegacyChecks(t *testing.T) {
	old := model.C
	t.Cleanup(func() { model.C = old })
	model.C = model.Config{}
	model.C.SSO.Enable = true
	for _, mode := range []string{"baseline", "oidc", "absent", "unknown", "column error", "pending user", "pending role", "audit history"} {
		t.Run(mode, func(t *testing.T) {
			db := maintenanceDB(t, func(tx *gorm.DB) {
				callbacks.BuildQuerySQL(tx)
				tx.RowsAffected = 1
				switch dest := tx.Statement.Dest.(type) {
				case *[]model.CoreMember:
					*dest = []model.CoreMember{{Subject: model.MemberSubject(17), SSOUserID: "17"}}
				case *[]string:
					switch mode {
					case "column error":
						tx.AddError(errors.New("columns"))
					case "unknown":
						*dest = []string{"username"}
					case "oidc":
						*dest = []string{"username", "oidc_identity"}
					default:
						*dest = []string{"id", "username", "password"}
					}
				case *int64:
					switch tx.Statement.Table {
					case "tables":
						if mode != "absent" {
							*dest = 1
						}
					case "core_accounts":
						sql := tx.Statement.SQL.String()
						if !strings.Contains(sql, "WHERE") {
							*dest = 1
							return
						}
						if strings.Contains(sql, "oidc_identity") != (mode == "oidc") {
							t.Fatalf("wrong schema: %s", sql)
						}
						if mode == "pending user" {
							*dest = 1
						}
					case "core_account_roles":
						if mode == "pending role" {
							*dest = 1
						}
					case "core_role_events":
						if mode == "audit history" {
							*dest = 1
						}
					default:
						t.Fatalf("unexpected table %q", tx.Statement.Table)
					}
				default:
					t.Fatalf("unexpected result %T", dest)
				}
			})
			// The recording pool cannot execute SQL, including the final cleanup statement.
			store := db.ConnPool.(*archiveSQLStore)
			err := FinalizeMembers(db)
			allowed := mode == "baseline" || mode == "oidc" || mode == "absent"
			if (err == nil) != allowed || (len(store.statements) == 1) != allowed {
				t.Fatalf("mode %s: err=%v recorded=%d", mode, err, len(store.statements))
			}
		})
	}
}
