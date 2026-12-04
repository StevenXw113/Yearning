// Copyright 2019 HenryYee.
//
// Licensed under the AGPL, Version 3.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    https://www.gnu.org/licenses/agpl-3.0.en.html
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// See the License for the specific language governing permissions and
// limitations under the License.

package model

import (
	"Yearning-go/src/i18n"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/BurntSushi/toml"
	"github.com/cookieY/yee/logger"
	mmsql "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib" // 注册 database/sql 的 postgres 驱动（查询链路 sqlx 用）
	drive "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"net"
	"os"
	"strings"
	"time"
)

var sqlDB *gorm.DB

// sqlPool 原始元数据库连接池（DBNew 自建，经 retryReadPool 包装交给 gorm）。
// gorm.DB().DB() 对自定义 ConnPool 会返回 invalid db，需要原始池的场景
// （单实例互斥持锁连接）从这里取。
var sqlPool *sql.DB

// SQLPool 返回元数据库原始连接池；未初始化（尚未 DBNew）时返回 nil。
func SQLPool() *sql.DB { return sqlPool }

// UseDB 注入已建立的 gorm 连接（测试与离线工具用；正常启动走 DBNew）。
func UseDB(db *gorm.DB) { sqlDB = db }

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

// defaultSecretKeys 是模板中随包分发的示例密钥，使用它们等同于把签名密钥公开
var defaultSecretKeys = map[string]struct{}{
	"dbcjqheupqjsuwsm":                     {},
	"CHANGE_ME_PLEASE_USE_RANDOM_32_CHARS": {},
}

func initConfig(cPath string) {
	_, err := toml.DecodeFile(cPath, &C)
	if err != nil {
		logger.DefaultLogger.Error("配置文件解析失败，请检查 TOML 格式")
	}
	var jwt = os.Getenv("SECRET_KEY")
	var lang = os.Getenv("Y_LANG")
	if jwt != "" {
		C.General.SecretKey = jwt
	}
	if lang != "" {
		C.General.Lang = lang
	}
	// 引擎接入相关：容器部署用环境变量注入比挂载 conf.toml 顺手（SECRET_KEY 同款惯例）
	if v := os.Getenv("RPC_ADDR"); v != "" {
		C.General.RpcAddr = v
	}
	if v := strings.TrimSpace(os.Getenv("RPC_TOKEN")); v != "" {
		C.General.RpcToken = v
	}
	// 主密钥同时用于签发令牌和加密数据源口令，强度不足或沿用示例值必须拒绝启动
	if _, ok := defaultSecretKeys[C.General.SecretKey]; ok || len(C.General.SecretKey) < 16 {
		logger.DefaultLogger.Error("SecretKey 强度不足或仍是模板示例值，请使用随机字符串（建议 32 字符以上）配置 [General].SecretKey 或环境变量 SECRET_KEY")
		os.Exit(1)
	}
	i18n.MakeBuild(C.General.Lang)
	DefaultLogger = logger.LogCreator(int(TransferLogLevel()))
}

func DBNew(cPath string) {
	initConfig(cPath)
	dsn := fmt.Sprintf("%s:%s@tcp(%s)/%s?charset=utf8mb4&parseTime=True&loc=Local", os.Getenv("MYSQL_USER"), os.Getenv("MYSQL_PASSWORD"), os.Getenv("MYSQL_ADDR"), os.Getenv("MYSQL_DB"))
	if os.Getenv("MYSQL_USER") == "" {
		dsn = fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Local", C.Mysql.User, C.Mysql.Password, C.Mysql.Host, C.Mysql.Port, C.Mysql.Db)
	}
	// 自己开池再交给 gorm（不用 DSN 让 dialector 自己开），为的是能挂上读重试：
	// 元数据库在远端，链路上有代理/NAT 会掐掉空闲连接（服务端 wait_timeout 有 8 小时，
	// 掐连接的不是 MySQL 自己），被掐掉的连接下次被取出来用时会报 invalid connection。
	pool, err := sql.Open("mysql", dsn)
	if err != nil {
		logger.DefaultLogger.Error(i18n.DefaultLang.Load(i18n.ER_MYSQL_CONNECTION_FAILED))
		os.Exit(1)
		return
	}
	// 空闲连接由我们自己先回收，不等对端来关；空闲 1 分钟即释放（代价是冷启动多一次握手），
	// 寿命 3 分钟封顶，空闲连接数不需要 15 个那么多
	pool.SetConnMaxIdleTime(time.Minute)
	pool.SetConnMaxLifetime(time.Minute * 3)
	pool.SetMaxOpenConns(50)
	pool.SetMaxIdleConns(5)
	var metadataVersion string
	if err := pool.QueryRow("SELECT VERSION()").Scan(&metadataVersion); err != nil {
		logger.DefaultLogger.Error("无法确认元数据库版本，Yearning 4.0 要求 MySQL 8")
		_ = pool.Close()
		os.Exit(1)
		return
	}
	if !strings.HasPrefix(metadataVersion, "8.") || strings.Contains(strings.ToLower(metadataVersion), "mariadb") {
		logger.DefaultLogger.Error("Yearning 4.0 元数据库仅支持 MySQL 8，请沿用 MySQL 8 元数据库")
		_ = pool.Close()
		os.Exit(1)
		return
	}
	sqlPool = pool

	db, err := gorm.Open(drive.New(drive.Config{
		Conn:                      retryReadPool{pool},
		DefaultStringSize:         256,   // string 类型字段的默认长度
		SkipInitializeWithVersion: false, // 根据当前 MySQL 版本自动配置
	}), &gorm.Config{AllowGlobalUpdate: false, Logger: newSafeGormLogger()}) // 禁止无 WHERE 的全表更新/删除
	if err != nil {
		logger.DefaultLogger.Error(i18n.DefaultLang.Load(i18n.ER_MYSQL_CONNECTION_FAILED))
		os.Exit(1)
		return
	}
	sqlDB = db
}

// readQuerier 只取读路径需要的方法
type readQuerier interface {
	QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
}

// queryWithReadRetry 读查询失败时重试一次，只认「连接已被对端关掉」这一类错误。
//
// go-sql-driver 对「请求已经写出去、读结果时连接已断」返回 ErrInvalidConn，
// 而 database/sql 只会自动重试 driver.ErrBadConn —— 驱动仅在「一个字节都没写出去」时
// 才那样标记（connection.go 的 markBadConn），所以这种错误会直接冒到业务层
// （日志里的 packets.go:58 unexpected EOF + invalid connection 就是它）。
// 只重试读：写重试可能把同一条 UPDATE 打两遍。
func queryWithReadRetry(ctx context.Context, q readQuerier, query string, args ...interface{}) (*sql.Rows, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if errors.Is(err, mmsql.ErrInvalidConn) {
		return q.QueryContext(ctx, query, args...)
	}
	return rows, err
}

// retryReadPool 给连接池的读路径挂上上面那次重试。
// 注意：包装后 gorm 的 db.DB() 不再返回 *sql.DB（类型断言只认 *sql.DB / *sql.Tx），
// 所以池参数在包装前直接设在 pool 上。
type retryReadPool struct {
	*sql.DB
}

func (p retryReadPool) QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error) {
	return queryWithReadRetry(ctx, p.DB, query, args...)
}

func DB() *gorm.DB {
	return sqlDB
}

func NewDBSub(dsn DSN) (*gorm.DB, error) {
	connector, err := MySQLConnector(dsn)
	if err != nil {
		return nil, err
	}
	pool := sql.OpenDB(connector)
	var db *gorm.DB
	db, err = gorm.Open(drive.New(drive.Config{
		Conn:                      pool,
		DefaultStringSize:         256,   // string 类型字段的默认长度
		SkipInitializeWithVersion: false, // 根据当前 MySQL 版本自动配置
	}), &gorm.Config{Logger: newSafeGormLogger()})
	if err != nil {
		pool.Close()
		return nil, err
	}
	// 目标库连接与元库同款池参数:查询页会话、OSC 估算等长持连接,
	// 不设参数时 MaxIdleConns 默认 2、无 lifetime,空闲连接被对端掐断后重连风暴。
	if pool, perr := db.DB(); perr == nil {
		pool.SetConnMaxIdleTime(time.Minute)
		pool.SetConnMaxLifetime(time.Minute * 3)
		pool.SetMaxOpenConns(50)
		pool.SetMaxIdleConns(5)
	}
	return db, nil
}

func Close(db *gorm.DB) error {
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
	cfg.TLS = tlsConfig
	if tlsConfig != nil {
		cfg.TLSConfig = "true"
	}
	return &cfg, nil
}
