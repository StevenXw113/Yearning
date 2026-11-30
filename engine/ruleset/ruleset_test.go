package ruleset

import (
	"encoding/json"
	"testing"
)

func TestValidateRejectsInvalidRules(t *testing.T) {
	base := Definition{Dialect: DialectMongoDB, Scope: ScopeDataSource}
	cases := []struct {
		name string
		set  Definition
	}{
		{"dialect", Definition{}},
		{"scope", func() Definition {
			d := base
			d.Scope = "bogus"
			return d
		}()},
		{"unknown-rule", func() Definition {
			d := base
			d.Rules = []Rule{{ID: "mongo.unknown", Enabled: true, Level: LevelWarn}}
			return d
		}()},
		{"level", func() Definition {
			d := base
			d.Rules = []Rule{{ID: "mongo.multi_write", Enabled: true, Level: "fatal"}}
			return d
		}()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.set.Validate(map[string]struct{}{"mongo.multi_write": {}}); err == nil {
				t.Fatalf("expected error")
			}
		})
	}
}

func TestDecodeAndLookup(t *testing.T) {
	data := []byte(`{"dialect":"mongodb","rules":[{"id":"mongo.multi_write","enabled":true,"level":"warn"}]}`)
	got, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled("mongo.multi_write") || got.LevelOf("mongo.multi_write", LevelError) != LevelWarn {
		t.Fatalf("unexpected definition: %+v", got)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
}
