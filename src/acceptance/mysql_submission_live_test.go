package acceptance_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"engine/api"
	"engine/ruleset"
	"github.com/cookieY/yee"
	mysql "github.com/go-sql-driver/mysql"
)

// Opt-in: changes a dedicated test server's TIMESTAMP default, restores it,
// and retains submitted/cancelled platform orders and their audit evidence.
func TestMySQLSubmissionLive(t *testing.T) {
	config, sourceID := os.Getenv("YEARNING_ACCEPTANCE_CONFIG"), os.Getenv("YEARNING_MYSQL_SUBMISSION_SOURCE")
	if config == "" || sourceID == "" {
		t.Skip("set YEARNING_ACCEPTANCE_CONFIG and YEARNING_MYSQL_SUBMISSION_SOURCE for a dedicated MySQL test source")
	}
	model.DBNew(config)
	meta := model.DB()
	var active int64
	if err := meta.Model(&model.CoreSqlOrder{}).Where("status = ?", model.OrderStatusExecuting).Count(&active).Error; err != nil || active != 0 {
		t.Fatal("cannot change test server settings while orders are executing")
	}
	var source model.CoreDataSource
	if err := meta.Where("source_id = ?", sourceID).First(&source).Error; err != nil {
		t.Fatal(err)
	}
	if source.DBType != 0 || source.IsProduction || source.EnvironmentTag != "test" || source.IP != "127.0.0.1" || source.CAFile != "" || source.Cert != "" || source.KeyFile != "" {
		t.Fatal("requires a dedicated non-production MySQL source through a loopback test tunnel")
	}
	wire, err := calls.DataSourceToAPI(&source)
	if err != nil {
		t.Fatal(err)
	}
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd, cfg.Net = wire.Username, wire.Password, "tcp"
	cfg.Addr = net.JoinHostPort(wire.Ip, fmt.Sprint(wire.Port))
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 5*time.Second, 15*time.Second, 15*time.Second
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal("open dedicated MySQL test connection failed")
	}
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	exec := func(command string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, command); err != nil {
			t.Fatal(err)
		}
	}
	var original int
	if err := db.QueryRowContext(ctx, "SELECT @@GLOBAL.explicit_defaults_for_timestamp").Scan(&original); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("SET GLOBAL explicit_defaults_for_timestamp = " + fmt.Sprint(original)); err != nil {
			t.Error("restore test TIMESTAMP setting:", err)
		}
	})
	var random [6]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(random[:])
	database := "pv001_" + nonce
	exec("CREATE DATABASE `" + database + "`")
	t.Cleanup(func() {
		if _, err := db.Exec("DROP DATABASE `" + database + "`"); err != nil {
			t.Error("remove dedicated business database:", err)
		}
	})
	def, err := ruleset.FromRole(ruleset.DialectMySQL, &api.AuditRole{MaxTableNameLen: 64})
	if err != nil {
		t.Fatal(err)
	}
	rule := model.CoreRules{Desc: database, Dialect: "mysql", Scope: "data_source", Definition: factory.JsonStringify(def)}
	if err := meta.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := meta.Delete(&rule).Error; err != nil {
			t.Error(err)
		}
	})
	app := yee.New()
	router.AddRouter(app)
	server := httptest.NewServer(app)
	t.Cleanup(server.Close)
	base := strings.TrimRight(os.Getenv("YEARNING_ACCEPTANCE_URL"), "/")
	if base == "" {
		base = server.URL
	}
	token, err := factory.JwtAuth(factory.Token{Username: "admin", RealName: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(path string, body any) (int, string) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		response, err := (&http.Client{Timeout: 45 * time.Second}).Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var reply struct {
			Code int    `json:"code"`
			Text string `json:"text"`
		}
		if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&reply); err != nil || response.StatusCode != http.StatusOK {
			t.Fatal("invalid platform response", response.StatusCode, err)
		}
		return reply.Code, reply.Text
	}
	for _, on := range []int{0, 1} {
		exec("SET GLOBAL explicit_defaults_for_timestamp = " + fmt.Sprint(on))
		fixture := source
		fixture.EnvironmentTag = "integration" // Review-only fixture: never schedule business writes.
		fixture.ID, fixture.SourceId, fixture.Source = 0, fmt.Sprintf("%s_%d", database, on), database
		fixture.RuleId = int(rule.ID)
		if err := meta.Create(&fixture).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := meta.Where("source_id = ?", fixture.SourceId).Delete(&model.CoreDataSource{}).Error; err != nil {
				t.Error(err)
			}
		})
		for _, tc := range []struct {
			name, definition string
			blocked          bool
		}{
			{"implicit", "TIMESTAMP DEFAULT NULL", on == 0},
			{"nullable", "TIMESTAMP NULL DEFAULT NULL", false},
			{"not_nullable", "TIMESTAMP NOT NULL DEFAULT NULL", true},
		} {
			for _, temporary := range []bool{false, true} {
				for _, batch := range []bool{false, true} {
					t.Run(fmt.Sprintf("parameter_%d/%s/temporary_%t/batch_%t", on, tc.name, temporary, batch), func(t *testing.T) {
						label := fmt.Sprintf("%s_%d_%s_%t_%t", database, on, tc.name, temporary, batch)
						command := "CREATE TABLE `" + database + "`.`probe` (modified_time " + tc.definition + ")"
						if temporary {
							command = strings.Replace(command, "CREATE TABLE", "CREATE TEMPORARY TABLE", 1)
						}
						path := "/api/common/post"
						body := map[string]any{"source_id": fixture.SourceId, "data_base": database, "sql": command, "type": 0, "delay": "manual", "text": label}
						wantOrders := 1
						if batch {
							path, wantOrders = "/api/common/batch", 2
							body = map[string]any{"type": 0, "delay": "manual", "text": label, "items": []map[string]any{
								{"source_id": fixture.SourceId, "data_base": database, "sql": "CREATE TABLE `" + database + "`.`first_probe` (id INT)"},
								{"source_id": fixture.SourceId, "data_base": database, "sql": command},
							}}
						}
						code, text := call(path, body)
						var orders []model.CoreSqlOrder
						if err := meta.Where("source_id = ? AND text = ?", fixture.SourceId, label).Find(&orders).Error; err != nil {
							t.Fatal(err)
						}
						// Accepted fixtures are withdrawn through the API; audits remain.
						defer func() {
							for _, order := range orders {
								if code, text := call("/api/audit/order/state", map[string]any{"work_id": order.WorkId, "tp": "undo"}); code != 1200 {
									t.Error("withdraw fixture order:", text)
								}
							}
						}()
						if tc.blocked {
							if code == 1200 || !strings.Contains(text, "1067") || len(orders) != 0 {
								t.Fatalf("invalid TIMESTAMP crossed submission boundary: code=%d orders=%d error=%s", code, len(orders), text)
							}
						} else if code != 1200 || len(orders) != wantOrders {
							t.Fatalf("valid TIMESTAMP rejected: code=%d orders=%d error=%s", code, len(orders), text)
						}
						for _, order := range orders {
							var records, workflows int64
							if err := meta.Model(&model.CoreSqlRecord{}).Where("work_id = ?", order.WorkId).Count(&records).Error; err != nil {
								t.Fatal(err)
							}
							if err := meta.Model(&model.CoreWorkflowDetail{}).Where("work_id = ?", order.WorkId).Count(&workflows).Error; err != nil {
								t.Fatal(err)
							}
							if order.TestExempt || order.Status != model.OrderStatusAuditing || order.Delay != "manual" || order.QueueState != "" || order.RiskLevel == 0 || len(order.ReviewRules) == 0 || records != 0 || workflows != 1 {
								t.Fatal("submission persisted inconsistent state or executed SQL")
							}
						}
						var tables int
						if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = ?", database).Scan(&tables); err != nil || tables != 0 {
							t.Fatal("submission audit executed DDL", err, tables)
						}
					})
				}
			}
		}
	}
}
