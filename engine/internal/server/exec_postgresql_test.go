package server

import (
	"context"
	"engine/api"
	"testing"
)

func TestPostgreSQLRejectsLegacyConnection(t *testing.T) {
	for _, src := range []*api.DataSource{nil, {}, {Kind: "postgres", Ip: "127.0.0.1", Port: 5432, Username: "postgres"}} {
		if _, err := connectPostgreSQL(context.Background(), src, "public"); err == nil {
			t.Fatal("legacy IP/port must not bypass explicit connection configuration")
		}
	}
}
