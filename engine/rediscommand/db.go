package rediscommand

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseDB accepts only db-prefixed nonnegative decimal schemas (dbN).
// Invalid or missing schemas are errors; callers must not fall back to DB 0.
func ParseDB(schema string) (int, error) {
	s := strings.TrimSpace(schema)
	if len(s) < 3 || !strings.EqualFold(s[:2], "db") {
		return 0, fmt.Errorf("invalid Redis DB %q: expected dbN", schema)
	}
	s = s[2:]
	if s == "" {
		return 0, fmt.Errorf("invalid Redis DB %q", schema)
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid Redis DB %q", schema)
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("invalid Redis DB %q: %w", schema, err)
	}
	return n, nil
}
