package sourceconn

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"engine/governance"
	"engine/sqlpool"
	"errors"
	"fmt"
	mmsql "github.com/go-sql-driver/mysql"
	drive "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"net"
	"strings"
	"time"
)

type DSN struct {
	Username string
	Password string
	Host     string
	Port     int
	DBName   string
	CA       string
	Cert     string
	Key      string
	// DBType 决定走哪个方言的 DSN / gorm 驱动：0 mysql（默认）、1 postgres。
	DBType int
}

func NewDBSub(dsn DSN, contexts ...context.Context) (*gorm.DB, error) {
	connector, err := MySQLConnector(dsn)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(dsn)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("metadata-mysql|%x", sha256.Sum256(encoded))
	ctx := context.Background()
	if len(contexts) > 0 && contexts[0] != nil {
		ctx = contexts[0]
	}
	lease, err := sqlpool.Acquire(ctx, key, func() (*sql.DB, error) { return sql.OpenDB(connector), nil })
	if err != nil {
		return nil, err
	}
	pool := lease.DB
	var db *gorm.DB
	db, err = gorm.Open(drive.New(drive.Config{
		Conn:                      pool,
		DefaultStringSize:         256,  // string 类型字段的默认长度
		SkipInitializeWithVersion: true, // 根据当前 MySQL 版本自动配置
	}), &gorm.Config{Logger: newSafeGormLogger(), DisableAutomaticPing: true})
	if err != nil {
		lease.Close()
		return nil, err
	}
	if err := pool.PingContext(ctx); err != nil {
		lease.Close()
		return nil, err
	}
	db = db.WithContext(ctx)

	return db.Set("engine_pool_release", lease.Close), nil
}

func Close(db *gorm.DB) error {
	if release, ok := db.Get("engine_pool_release"); ok {
		return release.(func() error)()
	}
	orm, err := db.DB()
	if err != nil {
		return err
	}
	return orm.Close()
}

// InitDSN only supports configurations representable without global TLS state.
// Runtime callers use MySQLConnector so credential/certificate rotation does not
// retain certificate material in the driver's process-wide registry.
func InitDSN(dsn DSN) (string, error) {
	if dsn.CA != "" || dsn.Cert != "" || dsn.Key != "" {
		return "", errors.New("custom MySQL TLS requires MySQLConnector")
	}
	cfg, err := newMySQLConfig(dsn)
	if err != nil {
		return "", err
	}
	return cfg.FormatDSN(), nil
}

func MySQLConnector(dsn DSN) (driver.Connector, error) {
	cfg, err := newMySQLConfig(dsn)
	if err != nil {
		return nil, err
	}
	connector, err := mmsql.NewConnector(cfg)
	if err != nil {
		return nil, errors.New("invalid MySQL connection configuration")
	}
	return connector, nil
}

func newMySQLConfig(dsn DSN) (*mmsql.Config, error) {
	if dsn.DBType == DBTypePostgreSQL {
		return nil, errors.New("PostgreSQL requires connection.postgres; use ConnectPostgreSQL")
	}
	var tlsConfig *tls.Config
	if dsn.CA != "" || dsn.Cert != "" || dsn.Key != "" {
		if (dsn.Cert == "") != (dsn.Key == "") {
			return nil, errors.New("MySQL TLS client certificate and key must be configured together")
		}
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: strings.Trim(dsn.Host, "[]")}
		if dsn.CA != "" {
			tlsConfig.RootCAs = x509.NewCertPool()
			if !tlsConfig.RootCAs.AppendCertsFromPEM([]byte(dsn.CA)) {
				return nil, errors.New("invalid MySQL TLS CA certificate")
			}
		}
		if dsn.Cert != "" {
			certs, err := tls.X509KeyPair([]byte(dsn.Cert), []byte(dsn.Key))
			if err != nil {
				return nil, errors.New("invalid MySQL TLS client certificate or key")
			}
			tlsConfig.Certificates = []tls.Certificate{certs}
		}

	}
	cfg := mmsql.Config{
		User:                 dsn.Username,
		Passwd:               dsn.Password,
		Addr:                 net.JoinHostPort(strings.Trim(dsn.Host, "[]"), fmt.Sprint(dsn.Port)), //IP:PORT
		Net:                  "tcp",
		DBName:               dsn.DBName,
		Loc:                  time.Local,
		AllowNativePasswords: true,
		ParseTime:            true,
	}
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 5*time.Second, 30*time.Second, 30*time.Second
	cfg.DialFunc = governance.Sockets.DialContext
	// Doris metadata accepts bound values over COM_QUERY; older FE versions do
	// not implement MySQL's general prepared-statement protocol.
	cfg.InterpolateParams = dsn.DBType == DBTypeDoris
	cfg.TLS = tlsConfig
	if tlsConfig != nil {
		cfg.TLSConfig = "true"
	}
	return &cfg, nil
}
