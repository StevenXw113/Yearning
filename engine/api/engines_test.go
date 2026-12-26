package api

import "testing"

func TestEngineDescriptors(t *testing.T) {
	for _, kind := range []string{"mysql", "postgres", "mongodb", "redis", "doris", "hbase"} {
		d, ok := EngineByKind(kind)
		if !ok || d.Kind != kind || d.Name == "" || d.DefaultPort < 1 || d.DefaultPort > 65535 || d.CustomRulesForChanges != (kind == "hbase") {
			t.Fatalf("descriptor %q: %+v", kind, d)
		}
		byID, ok := EngineByDBType(d.DBType)
		if !ok || byID.Kind != kind {
			t.Fatalf("id mapping %q", kind)
		}
	}
	if _, ok := EngineByKind("unknown"); ok {
		t.Fatal("unknown kind accepted")
	}
	if _, ok := EngineByDBType(99); ok {
		t.Fatal("unknown DBType accepted")
	}
	d, _ := EngineByKind("redis")
	if d.Resource != "key" || d.AffectUnit != "key" || d.Indexes {
		t.Fatalf("Redis capabilities: %+v", d)
	}
	d.ChangeTypes[0] = 99
	d.ObjectTabs[0] = "changed"
	fresh, _ := EngineByKind("redis")
	if fresh.ChangeTypes[0] == 99 || fresh.ObjectTabs[0] == "changed" {
		t.Fatal("mutable descriptor leaked")
	}
}
