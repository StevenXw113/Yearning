package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestHBaseConnectionProfile(t *testing.T) {
	const cfg = `{"kind":"hbase","hbase":{"address":"localhost","port":9090,"namespace":"demo","probe_table":"events","transport":"buffered","protocol":"binary","auth_mode":"simple"}}`
	decode := func(text string) (*DataSource, error) {
		var c ConnectionConfig
		if err := json.Unmarshal([]byte(text), &c); err != nil {
			return nil, err
		}
		s := &DataSource{Kind: "hbase", Connection: &c}
		return s, s.ValidateHBase()
	}
	valid, err := decode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{`"kind"`, `"redis":null,"kind"`}, {`"port"`, `"port":1,"port"`}, {`"port"`, `"x":1,"port"`}, {"demo", "hbase"}, {"events", "demo:events"}, {"localhost", "http://host"}, {"9090", "65536"}, {"9090", "0"}, {"simple", "kerberos"}, {"buffered", "framed"}, {"binary", "compact"}} {
		if _, err := decode(strings.Replace(cfg, pair[0], pair[1], 1)); err == nil {
			t.Errorf("accepted %v", pair)
		}
	}
	for _, bad := range []DataSource{{Production: true}, {Ip: "host"}, {Port: 1}, {Username: "user"}, {Password: "pwd"}, {Ca: "CA"}, {Cert: "cert"}, {Key: "key"}, {AuthDb: "db"}} {
		bad.Kind = "hbase"
		bad.Connection = valid.Connection
		if bad.ValidateHBase() == nil {
			t.Error("accepted incompatible source")
		}
	}
	d, ok := EngineByKind("hbase")
	if !ok || d.DBType != 5 || !d.Query || !d.Check || !d.Execute || len(d.ChangeTypes) != 2 || d.Indexes {
		t.Fatalf("unexpected capabilities %+v", d)
	}
}

func TestHBaseRulesContract(t *testing.T) {
	var role AuditRole
	for _, text := range []string{`{"HBaseForbidScan":true}`, `{"HBASE":{}}`, `{"hbase":null}`, `{"hbase":{},"hbase":{}}`, `{"hbase":{"HBaseMaxColumns":null}}`, `{"hbase":{"HBaseForbidScan":true,"HBaseForbidScan":false}}`, `{"hbase":{"RuleLevel":null}}`, `{"hbase":{"HBaseMaxScanRows":101}}`, `{"hbase":{"HBaseMinPrefixBytes":4097}}`, `{"hbase":{"HBaseMaxColumns":17}}`, `{"hbase":{"HBaseMaxColumns":-1}}`, `{"hbase":{"HBaseAllowedTables":"events,*"}}`, `{"hbase":{"HBaseAllowedTables":"demo:events"}}`, `{"hbase":{"HBaseAllowedFamilies":"cf,cf"}}`, `{"hbase":{"HBaseAllowedFamilies":"cf,"}}`} {
		if err := json.Unmarshal([]byte(text), &role); err == nil {
			t.Errorf("accepted %s", text)
		}
	}
	if err := json.Unmarshal([]byte(`{"hbase":{"HBaseAllowedFamilies":"cf,meta","HBaseMaxScanRows":100,"HBaseMaxColumns":16,"HBaseMinPrefixBytes":4096,"HBaseForceMask":true}}`), &role); err != nil || !role.ForceMask || role.AllowedFamilies != "cf,meta" {
		t.Fatal(err)
	}
	role.MaxColumns = 17
	if ValidateRules("hbase", &role) == nil {
		t.Fatal("accepted invalid in-process config")
	}
}

func TestHBaseQueryRuleLevels(t *testing.T) {
	var role AuditRole
	for _, levels := range []string{`{}`, `{"HBaseForbidScan":"warn","HBaseRequireLimit":"observe","HBaseMaxScanRows":"error","HBaseMaxColumns":"observe","HBaseMinPrefixBytes":"warn"}`} {
		if err := json.Unmarshal([]byte(`{"hbase":{"RuleLevel":`+levels+`}}`), &role); err != nil || role.HBaseRules.HasPolicy() {
			t.Fatalf("severity alone is valid but not an active policy: %v", err)
		}
	}
	for _, levels := range []string{
		`{"HBaseForbidScan":"off"}`, `{"HBaseForbidScan":null}`, `{"ForbidScan":"warn"}`,
		`{"HBaseMaxColumns":"warn","HBaseMaxColumns":"observe"}`,
		`{"HBaseAllowedTables":"warn"}`, `{"HBaseAllowedFamilies":"observe"}`,
		`{"HBaseForceMask":"observe"}`, `{"HBaseAllowPut":"warn"}`, `{"HBaseAllowDropTable":"warn"}`,
	} {
		if err := json.Unmarshal([]byte(`{"hbase":{"RuleLevel":`+levels+`}}`), &role); err == nil {
			t.Errorf("accepted invalid levels %s", levels)
		}
	}
	role.HBaseRules.RuleLevels = map[string]string{"HBaseAllowedTables": "observe"}
	if ValidateRules("hbase", &role) == nil {
		t.Fatal("runtime policy allowed a downgraded allowlist")
	}
}

func TestHBaseChangeRulesRequireBothAllowlists(t *testing.T) {
	for _, key := range []string{"HBaseAllowPut", "HBaseAllowDeleteVersion", "HBaseAllowCreateTable", "HBaseAllowAddFamily", "HBaseAllowDropTable", "HBaseAllowTruncateTable", "HBaseAllowDropFamily", "HBaseAllowModifyFamily"} {
		for _, lists := range []string{"", `,"HBaseAllowedTables":"events"`, `,"HBaseAllowedFamilies":"cf"`, `,"HBaseAllowedTables":"events","HBaseAllowedFamilies":"cf"`} {
			var role AuditRole
			err := json.Unmarshal([]byte(`{"hbase":{"`+key+`":true`+lists+`}}`), &role)
			if (err == nil) != (strings.Count(lists, ",") == 2) {
				t.Errorf("%s%s: %v", key, lists, err)
			}
		}
	}
}

func TestHBaseManagementScopes(t *testing.T) {
	for _, rules := range []HBaseRules{
		{AllowSetBalancer: true}, {AllowSetNormalizer: true, AllowedClusters: "*"},
		{AllowGrant: true, AllowedTables: "events", AllowedFamilies: "cf"},
		{AllowRevoke: true, AllowedPrincipals: "reader"},
		{AllowCreateNamespace: true}, {AllowDropNamespace: true, AllowedNamespaces: "default"},
		{AllowModifyNamespace: true, AllowedNamespaces: "hbase"},
	} {
		if rules.Validate() == nil {
			t.Errorf("accepted unscoped management rule %+v", rules)
		}
	}
}
