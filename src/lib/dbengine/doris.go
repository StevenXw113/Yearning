package dbengine

import (
	"context"
	"engine/api"
	"errors"
	"strings"

	"Yearning-go/src/model"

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
	_, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTest}, &password)
	return err
}
