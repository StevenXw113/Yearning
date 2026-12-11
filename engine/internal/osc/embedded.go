package osc

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"engine/api"
	model "engine/internal/sourceconn"
	"github.com/github/gh-ost/go/base"
	"github.com/github/gh-ost/go/compat/log"
	"github.com/github/gh-ost/go/logic"
	ghostmysql "github.com/github/gh-ost/go/mysql"
)

var errOSCAborted = errors.New("OSC 执行失败或已中止，请人工核对执行状态，禁止自动重试")

type oscMigration struct {
	stopMu           sync.Mutex
	finished         bool
	context          *base.MigrationContext
	progress         ghostProgressWriter
	releaseReplicaID func()
}

func newOSCMigration(order *api.Order, source *model.CoreDataSource, password, table, alter, extra string) (*oscMigration, error) {
	if !safeOSCAlter(alter) {
		return nil, errors.New("OSC 仅支持不含字面量和表达式的列及索引定义")
	}
	ctx := base.NewMigrationContext()
	ctx.Log = &ghostLogger{context: ctx}
	migration := &oscMigration{context: ctx}
	ready := false
	defer func() {
		if !ready {
			migration.close()
		}
	}()
	ctx.DatabaseName, ctx.OriginalTableName, ctx.AlterStatement = order.DataBase, table, alter
	// These defaults are set by upstream's CLI rather than NewMigrationContext.
	ctx.AlterStatementOptions = alter
	ctx.ThrottleHTTPIntervalMillis, ctx.ThrottleHTTPTimeoutMillis = 100, 1000
	ctx.HooksStatusIntervalSec = 60
	ctx.ConcurrentCountTableRows = true
	ctx.ExponentialBackoffMaxInterval = 64
	ctx.AllowedRunningOnMaster, ctx.AssumeRBR = true, true
	ctx.CutOverType = base.CutOverAtomic
	ctx.SetHeartbeatIntervalMilliseconds(100)
	if err := ctx.SetConnectionConfig("innodb"); err != nil {
		return nil, errors.New("OSC 连接配置无效")
	}
	ctx.SetConnectionCharset("")
	ctx.InspectorConnectionConfig.Key = ghostmysql.InstanceKey{Hostname: source.IP, Port: source.Port}
	ctx.InspectorConnectionConfig.User, ctx.InspectorConnectionConfig.Password = source.Username, password
	// Bound network operations so cancellation can complete even on a lost connection.
	ctx.InspectorConnectionConfig.Timeout = 30
	tlsConfig, err := ghostTLSConfig(source)
	if err != nil {
		return nil, err
	}
	if tlsConfig != nil {
		if err := ctx.InspectorConnectionConfig.SetTLSConfig(tlsConfig); err != nil {
			return nil, errors.New("OSC TLS 配置失败")
		}
	}
	if err := applyGhostOptions(ctx, extra); err != nil {
		return nil, err
	}
	replicaID, release, err := reserveOSCReplicaID()
	if err != nil {
		return nil, err
	}
	ctx.ReplicaServerId, migration.releaseReplicaID = uint(replicaID), release
	ready = true
	return migration, nil
}

func (m *oscMigration) abort() bool {
	m.stopMu.Lock()
	defer m.stopMu.Unlock()
	if m.finished {
		return false
	}
	m.context.SetAbortError(errOSCAborted)
	m.context.CancelContext()
	m.context.CancelTableRowsCount()
	return true
}

func (m *oscMigration) close() {
	m.context.CancelContext()
	m.context.CancelTableRowsCount()
	m.context.Wait()
	ghostmysql.CloseDBs(m.context.Uuid)
	m.context.InspectorConnectionConfig.DeregisterTLSConfigs()
	if m.releaseReplicaID != nil {
		m.releaseReplicaID()
	}
}

// Kept as a narrow seam for the existing execution/persistence fixtures.
var migrateGhost = func(ctx *base.MigrationContext, status io.Writer) error {
	migrator := logic.NewMigrator(ctx, "Yearning (embedded gh-ost v1.1.11)")
	migrator.SetStatusWriter(status)
	return migrator.Migrate()
}

func (m *oscMigration) migrate() (err error) {
	defer func() {
		if recover() != nil {
			m.abort()
			err = errOSCAborted
		}
		m.context.CancelContext()
		m.context.CancelTableRowsCount()
		// Closing pools interrupts outstanding queries before awaiting worker exit.
		ghostmysql.CloseDBs(m.context.Uuid)
		m.context.Wait()
		m.stopMu.Lock()
		defer m.stopMu.Unlock()
		m.finished = true
		if m.context.GetAbortError() != nil {
			err = errOSCAborted
		}
	}()
	if m.context.GetContext().Err() != nil {
		return errOSCAborted
	}
	if err := migrateGhost(m.context, &m.progress); err != nil {
		return errOSCAborted
	}
	if atomic.LoadInt64(&m.context.CutOverCompleteFlag) != 1 {
		return errOSCAborted
	}
	return nil
}

func ghostTLSConfig(source *model.CoreDataSource) (*tls.Config, error) {
	if (source.Cert == "") != (source.KeyFile == "") {
		return nil, errors.New("OSC TLS 客户端证书配置不完整")
	}
	if source.CAFile == "" && source.Cert == "" {
		return nil, nil
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: source.IP}
	if source.CAFile != "" {
		config.RootCAs = x509.NewCertPool()
		if !config.RootCAs.AppendCertsFromPEM([]byte(source.CAFile)) {
			return nil, errors.New("OSC TLS CA 无效")
		}
	}
	if source.Cert != "" {
		pair, err := tls.X509KeyPair([]byte(source.Cert), []byte(source.KeyFile))
		if err != nil {
			return nil, errors.New("OSC TLS 客户端证书无效")
		}
		config.Certificates = []tls.Certificate{pair}
	}
	return config, nil
}

// Map the existing allowlist directly to context fields, without process flags.
func applyGhostOptions(ctx *base.MigrationContext, extra string) error {
	parts := strings.Fields(extra)
	for i := 0; i < len(parts); i++ {
		option, value, hasValue := strings.Cut(parts[i], "=")
		switch option {
		case "--skip-port-validation", "--skip-foreign-key-checks", "--skip-metadata-lock-check", "--exact-rowcount", "--concurrent-rowcount", "--panic-on-warnings":
			if !hasValue {
				value = "true"
			}
			if value != "true" && value != "false" {
				return errors.New("OSC 布尔参数无效")
			}
			enabled := value == "true"
			switch option {
			case "--skip-port-validation":
				ctx.SkipPortValidation = enabled
			case "--skip-foreign-key-checks":
				ctx.SkipForeignKeyChecks = enabled
			case "--skip-metadata-lock-check":
				ctx.SkipMetadataLockCheck = enabled
			case "--exact-rowcount":
				ctx.CountTableRows = enabled
			case "--concurrent-rowcount":
				ctx.ConcurrentCountTableRows = enabled
			case "--panic-on-warnings":
				ctx.PanicOnWarnings = enabled
			}
		case "--chunk-size", "--dml-batch-size", "--max-lag-millis", "--default-retries", "--cut-over-lock-timeout-seconds", "--max-load", "--critical-load":
			if !hasValue {
				i++
				if i >= len(parts) {
					return errors.New("OSC 附加参数缺少值")
				}
				value = parts[i]
			}
			if option == "--max-load" || option == "--critical-load" {
				if !ghostLoadPattern.MatchString(value) {
					return errors.New("OSC 负载参数无效")
				}
				var err error
				if option == "--max-load" {
					err = ctx.ReadMaxLoad(value)
				} else {
					err = ctx.ReadCriticalLoad(value)
				}
				if err != nil {
					return errors.New("OSC 负载参数无效")
				}
				continue
			}
			n, err := strconv.ParseUint(value, 10, 32)
			if err != nil || n == 0 {
				return errors.New("OSC 数值参数无效")
			}
			switch option {
			case "--chunk-size":
				ctx.SetChunkSize(int64(n))
			case "--dml-batch-size":
				ctx.SetDMLBatchSize(int64(n))
			case "--max-lag-millis":
				ctx.SetMaxLagMillisecondsThrottleThreshold(int64(n))
			case "--default-retries":
				ctx.SetDefaultNumRetries(int64(n))
			case "--cut-over-lock-timeout-seconds":
				if err := ctx.SetCutOverLockTimeoutSeconds(int64(n)); err != nil {
					return errors.New("OSC 切换锁超时必须在 1 到 10 秒之间")
				}
			}
		default:
			return errors.New("OSC 附加参数不在安全白名单中")
		}
	}
	return nil
}

// Retain only complete, validated numeric status lines, with bounded buffering.
type ghostProgressWriter struct {
	sync.Mutex
	line      []byte
	oversized bool
	value     string
}

func (w *ghostProgressWriter) Write(p []byte) (int, error) {
	w.Lock()
	defer w.Unlock()
	for _, b := range p {
		if b == '\n' {
			if !w.oversized {
				if value := safeOSCProgress(string(bytes.TrimSpace(w.line))); value != "" {
					w.value = value
				}
			}
			w.line = w.line[:0]
			w.oversized = false
		} else if !w.oversized {
			if len(w.line) >= 4096 {
				w.line = w.line[:0]
				w.oversized = true
			} else {
				w.line = append(w.line, b)
			}
		}
	}
	return len(p), nil
}

func (w *ghostProgressWriter) latest() string { w.Lock(); defer w.Unlock(); return w.value }

// gh-ost errors may contain SQL, row values or connection details. Keep them
// internal; Yearning reports a fixed error and numeric progress to its users.
type ghostLogger struct{ context *base.MigrationContext }

func (*ghostLogger) Debug(...interface{})                         {}
func (*ghostLogger) Debugf(string, ...interface{})                {}
func (*ghostLogger) Info(...interface{})                          {}
func (*ghostLogger) Infof(string, ...interface{})                 {}
func (*ghostLogger) Warning(args ...interface{}) error            { return errors.New(fmt.Sprint(args...)) }
func (*ghostLogger) Warningf(f string, args ...interface{}) error { return fmt.Errorf(f, args...) }
func (*ghostLogger) Error(args ...interface{}) error              { return errors.New(fmt.Sprint(args...)) }
func (*ghostLogger) Errorf(f string, args ...interface{}) error   { return fmt.Errorf(f, args...) }
func (*ghostLogger) Errore(err error) error                       { return err }
func (l *ghostLogger) Fatal(...interface{}) error {
	l.context.SetAbortError(errOSCAborted)
	l.context.CancelContext()
	return errOSCAborted
}
func (l *ghostLogger) Fatalf(string, ...interface{}) error { return l.Fatal() }
func (l *ghostLogger) Fatale(error) error                  { return l.Fatal() }
func (*ghostLogger) SetLevel(log.LogLevel)                 {}
func (*ghostLogger) SetPrintStackTrace(bool)               {}
