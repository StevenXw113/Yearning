package postgresconn

import (
	"context"
	"strings"
	"testing"
)

func TestConfigUsesExactDatabaseAndCredentials(t *testing.T) {
	c := Config{Address: "localhost", Port: 5432, Database: "business db", SSLMode: "disable", Username: `reader ' \`, Password: "p a'ss\\word", Schema: `Mixed " schema`}
	p, err := Parse(c)
	if err != nil {
		t.Fatal(err)
	}
	if p.Database != c.Database || p.User != c.Username || p.Password != c.Password {
		t.Fatal("connection values changed")
	}
	if p.RuntimeParams["search_path"] != `"Mixed "" schema"` {
		t.Fatalf("search path incorrectly quoted: %q", p.RuntimeParams["search_path"])
	}
	if p.TLSConfig != nil || len(p.Fallbacks) != 0 {
		t.Fatal("disable must be plaintext without fallback")
	}
}

func TestConfigRejectsInvalidAndIgnoresEnvironment(t *testing.T) {
	t.Setenv("PGHOST", "wrong-host")
	t.Setenv("PGDATABASE", "wrong-db")
	t.Setenv("PGOPTIONS", "-c search_path=wrong")
	c := Config{Address: "localhost", Port: 5432, Database: "business", SSLMode: "verify-full", Username: "user", Password: "private-value"}
	p, err := Parse(c)
	if err != nil {
		t.Fatal(err)
	}
	if p.Host != "localhost" || p.Database != "business" || p.RuntimeParams["options"] != "" || len(p.Fallbacks) != 0 || p.TLSConfig == nil || p.TLSConfig.InsecureSkipVerify {
		t.Fatal("configuration inherited environment or weakened TLS")
	}
	for _, invalid := range []Config{
		{}, {Address: "localhost", Port: 5432, Database: "db", Username: "user", SSLMode: "disable", CA: "private-value"},
		{Address: "localhost", Port: 5432, Database: "db", Username: "user", SSLMode: "verify-full", CA: "private-value"},
		{Address: "localhost", Port: 5432, Database: "db", Username: "user", SSLMode: "require", Cert: "private-value"},
	} {
		_, err := Parse(invalid)
		if err == nil || strings.Contains(err.Error(), "private-value") {
			t.Fatal("invalid config accepted or secret leaked")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Open(ctx, c); err == nil {
		t.Fatal("canceled context accepted")
	}
}
