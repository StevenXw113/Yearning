package datasource

import (
	"slices"
	"testing"

	"engine/api"
)

func TestRegisteredSourceCapabilities(t *testing.T) {
	const ddl = 0 // 公共变更类型：0 为 DDL，1 为 DML。
	for _, descriptor := range api.Engines() {
		e := For(descriptor.DBType)
		if e.DBType() != descriptor.DBType || e.Kind() != descriptor.Kind {
			t.Errorf("%s: unexpected adapter %d/%s", descriptor.Kind, e.DBType(), e.Kind())
		}
		if !slices.Equal(e.ObjectTabs(), descriptor.ObjectTabs) {
			t.Errorf("%s: object tabs differ from public catalog", descriptor.Kind)
		}
		if e.Policy().OnlineSchemaChange != descriptor.OnlineSchemaChange || (e.Policy().Query == FlavorSQL) != descriptor.Explain {
			t.Errorf("%s: OSC or EXPLAIN policy differs from public catalog", descriptor.Kind)
		}
		if e.Policy().SupportsDDL != slices.Contains(descriptor.ChangeTypes, ddl) {
			t.Errorf("%s: DDL policy differs from public catalog", descriptor.Kind)
		}
	}
}
