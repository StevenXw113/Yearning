package datasource

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	model "engine/internal/sourceconn"

	"engine/ruleset"
)

// Doris shares the MySQL transport; connection and retry policies remain specific.
type dorisEngine struct{ sqlEngine }

func init() {
	register(model.DBTypeDoris, dorisEngine{sqlEngine{
		kind:       "doris",
		dbType:     model.DBTypeDoris,
		dialect:    ruleset.DialectDoris,
		sysSchemas: []string{"information_schema", "__internal_schema", "mysql"},
		policy: Policy{
			SupportsDDL:    true,
			GlobalRowLimit: true,
			Retry:          RetryByEvidence,
			Query:          FlavorSQL,
		},
	}})
}

func (e dorisEngine) ValidateConnection(src *model.CoreDataSource) error {
	if err := e.sqlEngine.ValidateConnection(src); err != nil {
		return err
	}
	if strings.TrimSpace(src.IP) == "" || src.Port < 1 || src.Port > 65535 {
		return errors.New("Doris 需要有效的 FE 地址和 MySQL 协议端口（默认 9030）")
	}
	if strings.TrimSpace(src.Username) == "" {
		return errors.New("Doris 账号不能为空")
	}
	return nil
}

func (e dorisEngine) TestConnection(ctx context.Context, src *model.CoreDataSource, password string) error {
	if err := e.ValidateConnection(src); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	connector, err := model.MySQLConnector(model.DSN{
		Username: src.Username, Password: password, Host: src.IP, Port: src.Port,
		CA: src.CAFile, Cert: src.Cert, Key: src.KeyFile, DBType: model.DBTypeDoris,
	})
	if err != nil {
		return err
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	return db.PingContext(ctx)
}
