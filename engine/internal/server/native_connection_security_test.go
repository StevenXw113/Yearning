package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"engine/api"
	"engine/internal/sqltext"
)

func TestNativeConnectionErrorHidesCauseAndPreservesClassification(t *testing.T) {
	cause := errors.New("postgres://user:password-sentinel@host/db")
	err := &nativeConnectionError{cause: cause}
	if strings.Contains(err.Error(), "password-sentinel") || !errors.Is(err, cause) {
		t.Fatal("connection diagnostics leaked or error classification was lost")
	}
}

func TestNativeConnectionFailuresNeverExposeCredentials(t *testing.T) {
	const secret = "native-password-sentinel"
	for _, tc := range []struct {
		kind    string
		dialect sqltext.Dialect
		source  *api.DataSource
	}{
		{"mysql", sqltext.MySQL, &api.DataSource{Kind: "mysql", Ip: secret, Port: -1, Username: "u", Password: secret}},
		{"postgres", sqltext.Postgres, &api.DataSource{Kind: "postgres", Username: "u", Password: secret, Ca: secret, Connection: &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: "localhost", Port: 5432, Database: "test", SSLMode: "verify-full"}}}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			for range 3 {
				_, err := openNativeSQL(t.Context(), tc.source, "test", tc.dialect)
				var connectionErr *nativeConnectionError
				if !errors.As(err, &connectionErr) || strings.Contains(err.Error(), secret) {
					t.Fatal("native connection error was not sanitized")
				}
				reply := queryDialect(t.Context(), tc.dialect, &api.QueryRequest{Kind: tc.kind, Source: tc.source, Schema: "test", Sql: "SELECT 1"})
				if reply.Ok || strings.Contains(reply.Error, secret) {
					t.Fatal("query exposed connection credentials or succeeded")
				}
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := openNativeSQL(ctx, &api.DataSource{Kind: "mysql", Ip: "127.0.0.1", Port: 3306}, "", sqltext.MySQL)
	if !errors.Is(err, context.Canceled) {
		t.Fatal("connection wrapper lost context cancellation")
	}
}
