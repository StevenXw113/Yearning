package dbengine

import (
	"slices"
	"testing"

	"Yearning-go/src/lib/vars"
	"engine/api"
)

func TestRegisteredSourceCapabilities(t *testing.T) {
	for _, descriptor := range api.Engines() {
		e := For(descriptor.DBType)
		if e.DBType() != descriptor.DBType || e.Kind() != descriptor.Kind {
			t.Errorf("%s: unexpected adapter %d/%s", descriptor.Kind, e.DBType(), e.Kind())
		}
		if e.Policy().OnlineSchemaChange != descriptor.OnlineSchemaChange || (e.Policy().Query == FlavorSQL) != descriptor.Explain {
			t.Errorf("%s: OSC or EXPLAIN policy differs from public catalog", descriptor.Kind)
		}
		if e.Policy().SupportsDDL != slices.Contains(descriptor.ChangeTypes, vars.DDL) {
			t.Errorf("%s: DDL policy differs from public catalog", descriptor.Kind)
		}
	}
}

func TestRegisterChecksDescriptorIdentity(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   int
		e    Engine
	}{{"unknown", 99, sqlEngine{kind: "mysql"}}, {"mismatch", 0, sqlEngine{kind: "redis"}}} {
		t.Run(tc.name, func(t *testing.T) {
			saved := registry
			registry = map[int]Engine{}
			defer func() { registry = saved }()
			defer func() {
				if recover() == nil {
					t.Fatal("invalid registration accepted")
				}
			}()
			register(tc.id, tc.e)
		})
	}
}
