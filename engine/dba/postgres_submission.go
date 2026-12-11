package dba

import (
	"engine/internal/sqltext"
	"fmt"
	"strings"
)

// CheckPostgresSubmission rejects credentials before the platform persists a work order.
func CheckPostgresSubmission(text string) error {
	tokens, err := sqltext.Scan(text, sqltext.Options{Dialect: sqltext.Postgres})
	if err != nil {
		return err
	}
	for _, tok := range tokens {
		if tok.Is("PASSWORD") || tok.Is("SECRET") || tok.Is("ACCESS_KEY") || tok.Is("TOKEN") || tok.Literal && (strings.Contains(strings.ToLower(tok.Text), "password=") || strings.Contains(strings.ToLower(tok.Text), "postgres://")) {
			return fmt.Errorf("PostgresCredentialExposure：SQL 包含凭据，拒绝保存；请使用专用凭据管理")
		}
	}
	return nil
}
