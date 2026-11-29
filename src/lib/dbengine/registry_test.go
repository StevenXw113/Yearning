package dbengine

import "testing"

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
