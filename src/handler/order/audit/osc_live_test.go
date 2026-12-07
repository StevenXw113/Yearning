package audit

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"Yearning-go/src/i18n"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	jwt "github.com/golang-jwt/jwt/v5"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestOSCGhostLive(t *testing.T) {
	runOSCGhostLive(t, os.Getenv("YEARNING_NATIVE_MYSQL_DSN"), nil)
}

func TestOSCGhostLiveTLS(t *testing.T) {
	dsn := os.Getenv("YEARNING_OSC_TLS_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set YEARNING_OSC_TLS_MYSQL_DSN and YEARNING_OSC_TLS_DIR for actual mutual-TLS gh-ost validation")
	}
	dir := os.Getenv("YEARNING_OSC_TLS_DIR")
	source := &model.CoreDataSource{}
	for _, item := range []struct {
		file  string
		value *string
	}{{"ca.pem", &source.CAFile}, {"client-cert.pem", &source.Cert}, {"client-key.pem", &source.KeyFile}} {
		data, err := os.ReadFile(filepath.Join(dir, item.file))
		if err != nil {
			t.Fatal("cannot read private mutual-TLS fixture")
		}
		*item.value = string(data)
	}
	runOSCGhostLive(t, dsn, source)
}

func runOSCGhostLive(t *testing.T, dsn string, tlsSource *model.CoreDataSource) {
	if dsn == "" {
		t.Skip("set YEARNING_NATIVE_MYSQL_DSN for actual gh-ost/MySQL validation")
	}
	config, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid local MySQL fixture configuration")
	}
	if tlsSource != nil {
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM([]byte(tlsSource.CAFile)) {
			t.Fatal("invalid test CA")
		}
		pair, err := tls.X509KeyPair([]byte(tlsSource.Cert), []byte(tlsSource.KeyFile))
		if err != nil {
			t.Fatal("invalid test client key pair")
		}
		const name = "yearning-osc-live-mutual-tls"
		if err := mysqldriver.RegisterTLSConfig(name, &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}); err != nil {
			t.Fatal("cannot configure mutual-TLS fixture")
		}
		t.Cleanup(func() { mysqldriver.DeregisterTLSConfig(name) })
		config.TLSConfig = name
	}
	host, portText, err := net.SplitHostPort(config.Addr)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		t.Fatal("OSC live fixture must be loopback")
	}
	port, _ := strconv.Atoi(portText)
	config.Timeout, config.ReadTimeout, config.WriteTimeout = 10*time.Second, 30*time.Second, 30*time.Second
	config.InterpolateParams = true
	db, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal("cannot configure local MySQL fixture")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal("local MySQL fixture unavailable")
	}
	if tlsSource != nil {
		var name, cipher string
		if err := db.QueryRowContext(ctx, "SHOW STATUS LIKE 'Ssl_cipher'").Scan(&name, &cipher); err != nil || cipher == "" {
			t.Fatal("real MySQL fixture did not negotiate TLS")
		}
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	suffix := hex.EncodeToString(nonce[:])
	sourceSchema := config.DBName
	name, meta, user := "osc_probe_"+suffix, "yearning_osc_"+suffix, "osc_"+suffix
	password := `OSC_CANARY_` + suffix + ` #;"""\tail`
	defer func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		for _, table := range []string{name, "_" + name + "_gho", "_" + name + "_ghc", "_" + name + "_del", name + "_c", "_" + name + "_c_gho", "_" + name + "_c_ghc", "_" + name + "_c_del"} {
			if _, err := db.ExecContext(cleanupCtx, "DROP TABLE IF EXISTS `"+sourceSchema+"`.`"+table+"`"); err != nil {
				t.Error("cannot clean isolated OSC table")
			}
		}
		for _, query := range []string{"DROP DATABASE IF EXISTS `" + meta + "`", "DROP USER IF EXISTS '" + user + "'@'127.0.0.1'", "DROP USER IF EXISTS '" + user + "_ro'@'127.0.0.1'"} {
			if _, err := db.ExecContext(cleanupCtx, query); err != nil {
				t.Error("cannot clean isolated OSC metadata/account")
			}
		}
	}()
	for _, query := range []string{
		"CREATE DATABASE `" + meta + "`",
		"CREATE TABLE `" + config.DBName + "`.`" + name + "` (id INT PRIMARY KEY, payload VARCHAR(50))",
		"INSERT INTO `" + config.DBName + "`.`" + name + "` VALUES(1,'preserved'),(2,'preserved'),(3,'preserved')",
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal("cannot prepare isolated OSC fixture")
		}
	}
	requireTLS := ""
	if tlsSource != nil {
		requireTLS = " REQUIRE X509"
	}
	if _, err := db.ExecContext(ctx, "CREATE USER '"+user+"'@'127.0.0.1' IDENTIFIED BY ?"+requireTLS, password); err != nil {
		t.Fatal("cannot prepare isolated OSC test account")
	}
	for _, grant := range []string{"GRANT ALL PRIVILEGES ON `" + config.DBName + "`.* TO '" + user + "'@'127.0.0.1'", "GRANT SELECT ON performance_schema.* TO '" + user + "'@'127.0.0.1'", "GRANT REPLICATION SLAVE, REPLICATION CLIENT ON *.* TO '" + user + "'@'127.0.0.1'"} {
		if _, err := db.ExecContext(ctx, grant); err != nil {
			t.Fatal("cannot grant isolated OSC test permissions")
		}
	}
	privateDir, err := privateOSCDir()
	if err != nil {
		t.Fatal("cannot retain private OSC test account")
	}
	defer func() {
		for _, file := range []string{"retained-test-account.json", "retained-readonly-username"} {
			if err := os.Remove(filepath.Join(privateDir, file)); err != nil && !os.IsNotExist(err) {
				t.Error("cannot remove private fixture credential")
			}
		}
		if err := os.Remove(privateDir); err != nil {
			t.Error("cannot remove empty private fixture directory")
		}
	}()
	account, _ := json.Marshal(map[string]string{"username": user, "password": password, "host": host, "port": portText, "database": config.DBName, "table": name, "metadata": meta})
	if err := os.WriteFile(filepath.Join(privateDir, "retained-test-account.json"), account, 0600); err != nil {
		t.Fatal(err)
	}
	sourceDB := config.DBName
	config.DBName = meta
	metaDB, err := gorm.Open(mysql.Open(config.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("cannot connect isolated OSC metadata")
	}
	metaPool, err := metaDB.DB()
	if err != nil {
		t.Fatal("cannot access isolated OSC metadata pool")
	}
	defer metaPool.Close()
	if err := metaDB.AutoMigrate(&model.CoreSqlOrder{}, &model.CoreSqlRecord{}, &model.CoreWorkflowDetail{}); err != nil {
		t.Fatal("cannot initialize isolated OSC metadata")
	}
	previousDB, previousArgs := workOrderDB, model.C.General.GhOstArgs
	workOrderDB = func() *gorm.DB { return metaDB }
	model.C.General.GhOstArgs = "--skip-port-validation --chunk-size=100"
	t.Cleanup(func() { workOrderDB = previousDB; model.C.General.GhOstArgs = previousArgs })
	i18n.MakeBuild(i18n.CN)
	order := model.CoreSqlOrder{WorkId: "osc_" + suffix, DataBase: sourceDB, SQL: "ALTER TABLE `" + name + "` ADD COLUMN verified INT NULL", Status: model.OrderStatusExecuting}
	if err := metaDB.Create(&order).Error; err != nil {
		t.Fatal("cannot retain OSC work order")
	}
	source := model.CoreDataSource{IP: host, Port: port, Username: user}
	if tlsSource != nil {
		source.CAFile, source.Cert, source.KeyFile = tlsSource.CAFile, tlsSource.Cert, tlsSource.KeyFile
	}
	timeout := time.AfterFunc(75*time.Second, func() { KillOSC(order.WorkId) })
	defer timeout.Stop()
	if err := runOSCGhostFixture(&order, &source, password, "osc-security-test", name, "ADD COLUMN verified INT NULL"); err != nil {
		t.Fatalf("actual gh-ost migration failed: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM `"+order.DataBase+"`.`"+name+"` WHERE payload='preserved' AND verified IS NULL").Scan(&count); err != nil || count != 3 {
		t.Fatal("actual migration did not preserve the three fixture rows")
	}
	var saved model.CoreSqlOrder
	if err := metaDB.Where("work_id =?", order.WorkId).First(&saved).Error; err != nil || saved.OSCInfo != "OSC 执行完成" {
		t.Fatal("real OSC progress was not persisted")
	}
	var records int64
	if err := metaDB.Model(&model.CoreSqlRecord{}).Where("work_id =?", order.WorkId).Count(&records).Error; err != nil || records != 1 {
		t.Fatal("real OSC execution audit missing")
	}
	if strings.Contains(saved.OSCInfo, password) {
		t.Fatal("OSC panel contains the test credential")
	}
	t.Run("literal rejected before dispatch", func(t *testing.T) {
		badOrder := order
		badOrder.ID = 0
		badOrder.WorkId += "_literal"
		if err := metaDB.Create(&badOrder).Error; err != nil {
			t.Fatal("cannot retain rejected literal test order")
		}
		const secret = "OSC_DDL_LITERAL_CANARY"
		err := runOSCGhostFixture(&badOrder, &source, password, "osc-security-test", name, "ADD COLUMN rejected TEXT COMMENT '"+secret+"'")
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Fatal("literal was dispatched or rejection leaked it")
		}
		var records int64
		if err := metaDB.Model(&model.CoreSqlRecord{}).Where("work_id=?", badOrder.WorkId).Count(&records).Error; err != nil || records != 0 {
			t.Fatal("unsafe literal reached the execution dispatch boundary")
		}
	})
	t.Run("invalid credentials", func(t *testing.T) {
		badOrder := order
		badOrder.ID = 0
		badOrder.WorkId += "_bad"
		if err := metaDB.Create(&badOrder).Error; err != nil {
			t.Fatal("cannot retain rejected OSC order")
		}
		err := runOSCGhostFixture(&badOrder, &source, password+"_wrong", "osc-security-test", name, "ADD COLUMN never_added int")
		if err == nil || strings.Contains(err.Error(), password) {
			t.Fatal("real credential rejection failed or leaked")
		}
		var guard model.CoreSqlRecord
		if err := metaDB.Where("work_id=?", badOrder.WorkId).First(&guard).Error; err != nil || guard.AttemptState != "unknown" {
			t.Fatal("real rejected child did not retain its replay guard")
		}
		if err := metaDB.AutoMigrate(&model.CoreDataSource{}); err != nil {
			t.Fatal("cannot initialize retained OSC source metadata")
		}
		storedSource := source
		storedSource.SourceId = "osc_source_" + suffix
		if err := metaDB.Create(&storedSource).Error; err != nil {
			t.Fatal("cannot retain OSC source metadata")
		}
		badOrder.SourceId = storedSource.SourceId
		badOrder.Status = model.OrderStatusFailed
		if err := metaDB.Model(&badOrder).Updates(map[string]interface{}{"source_id": badOrder.SourceId, "status": badOrder.Status}).Error; err != nil {
			t.Fatal("cannot retain failed OSC order for preview")
		}
		for _, skip := range []bool{false, true} {
			if _, err := retryExecutionSQL(metaDB, &badOrder, skip); err == nil {
				t.Fatal("persisted unknown OSC result permitted ordinary MySQL retry or skip")
			}
		}
		var added int
		t.Run("retry preview blocks unknown result", func(t *testing.T) {
			previous := model.DB()
			model.UseDB(metaDB)
			t.Cleanup(func() { model.UseDB(previous) })
			router := yee.New()
			router.GET("/preview", func(c yee.Context) error {
				c.Put("auth", &jwt.Token{Valid: true, Claims: jwt.MapClaims{"name": "admin"}})
				return FetchRetryPreview(c)
			})
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest("GET", "/preview?work_id="+badOrder.WorkId, nil))
			var reply struct {
				Code    int `json:"code"`
				Payload struct {
					Error         string `json:"error"`
					Remaining     string `json:"remaining"`
					SkipAvailable bool   `json:"skip_available"`
				} `json:"payload"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil || reply.Code != 1200 || reply.Payload.Error == "" || reply.Payload.Remaining != "" || reply.Payload.SkipAvailable {
				t.Fatal("preview allowed replay of unknown OSC outcome")
			}
		})
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=? AND table_name=? AND column_name='never_added'", sourceDB, name).Scan(&added); err != nil || added != 0 {
			t.Fatal("rejected OSC work changed the source table")
		}
	})
	if tlsSource != nil {
		t.Run("TLS rejects untrusted CA and missing client certificate", func(t *testing.T) {
			untrusted := httptest.NewTLSServer(nil)
			untrusted.Close()
			wrongCA := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: untrusted.Certificate().Raw})
			for index, mutate := range []func(*model.CoreDataSource){
				func(s *model.CoreDataSource) { s.CAFile = string(wrongCA) },
				func(s *model.CoreDataSource) { s.Cert, s.KeyFile = "", "" },
			} {
				rejected := source
				mutate(&rejected)
				badOrder := order
				badOrder.ID = 0
				badOrder.WorkId += "_tls_reject_" + strconv.Itoa(index)
				if err := metaDB.Create(&badOrder).Error; err != nil {
					t.Fatal("cannot retain rejected TLS test order")
				}
				if err := runOSCGhostFixture(&badOrder, &rejected, password, "osc-security-test", name, "ADD COLUMN never_added INT"); err == nil {
					t.Fatal("actual gh-ost accepted invalid mutual-TLS configuration")
				}
			}
		})
	}
	t.Run("insufficient source privileges", func(t *testing.T) {
		limitedUser := user + "_ro"
		if _, err := db.ExecContext(ctx, "CREATE USER '"+limitedUser+"'@'127.0.0.1' IDENTIFIED BY ?"+requireTLS, password); err != nil {
			t.Fatal("cannot prepare read-only OSC test account")
		}
		if _, err := db.ExecContext(ctx, "GRANT SELECT ON `"+sourceDB+"`.* TO '"+limitedUser+"'@'127.0.0.1'"); err != nil {
			t.Fatal("cannot grant read-only fixture access")
		}
		// Credentials are already retained privately; this file records the additional account name.
		if err := os.WriteFile(filepath.Join(privateDir, "retained-readonly-username"), []byte(limitedUser), 0600); err != nil {
			t.Fatal("cannot retain read-only fixture identity")
		}
		limitedSource := source
		limitedSource.Username = limitedUser
		limitedOrder := order
		limitedOrder.ID = 0
		limitedOrder.WorkId += "_readonly"
		if err := metaDB.Create(&limitedOrder).Error; err != nil {
			t.Fatal("cannot retain read-only OSC order")
		}
		if err := runOSCGhostFixture(&limitedOrder, &limitedSource, password, "osc-security-test", name, "ADD COLUMN unauthorized INT"); err == nil {
			t.Fatal("read-only source account migrated schema")
		}
		var added int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=? AND table_name=? AND column_name='unauthorized'", sourceDB, name).Scan(&added); err != nil || added != 0 {
			t.Fatal("permission denial changed source schema")
		}
	})
	t.Run("concurrent duplicate dispatch", func(t *testing.T) {
		concurrentTable := name + "_c"
		if _, err := db.ExecContext(ctx, "CREATE TABLE `"+sourceDB+"`.`"+concurrentTable+"` (id INT PRIMARY KEY)"); err != nil {
			t.Fatal("cannot prepare concurrent OSC fixture")
		}
		concurrentOrder := order
		concurrentOrder.ID = 0
		concurrentOrder.WorkId += "_concurrent"
		concurrentOrder.SQL = "ALTER TABLE `" + concurrentTable + "` ADD COLUMN verified INT"
		if err := metaDB.Create(&concurrentOrder).Error; err != nil {
			t.Fatal("cannot retain concurrent OSC order")
		}
		var wg sync.WaitGroup
		results := make(chan error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results <- runOSCGhostFixture(&concurrentOrder, &source, password, "osc-security-test", concurrentTable, "ADD COLUMN verified INT")
			}()
		}
		wg.Wait()
		close(results)
		success, rejected := 0, 0
		for err := range results {
			if err == nil {
				success++
			} else {
				rejected++
			}
		}
		if success != 1 || rejected != 1 {
			t.Fatalf("concurrent execution results success=%d rejected=%d", success, rejected)
		}
		var records int64
		if err := metaDB.Model(&model.CoreSqlRecord{}).Where("work_id=?", concurrentOrder.WorkId).Count(&records).Error; err != nil || records != 1 {
			t.Fatal("concurrent dispatch created duplicate audit records")
		}
	})
	t.Logf("actual gh-ost migration preserved 3 rows; cleaned table=%s metadata=%s; private evidence directory %s", name, meta, filepath.Base(privateDir))
}
