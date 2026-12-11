package sourceconn

import (
	"context"
	"engine/api"
	"testing"
)

func TestPostgreSQLRequiresConnectionNamespace(t *testing.T) {
	for _, source := range []*CoreDataSource{nil, {DBType: DBTypePostgreSQL, IP: "127.0.0.1", Port: 5432, Username: "postgres"}, {DBType: DBTypePostgreSQL, Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "localhost", Port: 6379, Mode: "standalone"}}}} {
		if _, err := source.ConnectPostgreSQLWith(context.Background(), "", ""); err == nil {
			t.Fatal("PostgreSQL must reject missing/mismatched namespaces without legacy fallback")
		}
	}
}
