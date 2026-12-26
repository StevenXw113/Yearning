package hbase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"engine/api"
	mutation "engine/internal/hbasechange"
)

const validPut = `{"op":"put","table":"events","family":"cf","row":{"encoding":"utf8","value":"row"},"qualifier":{"encoding":"hex","value":"71"},"timestamp":123,"value":{"encoding":"base64","value":"AP8="}}`
const validDDL = `{"op":"create_table","table":"events","family":"cf","max_versions":3,"ttl_seconds":86400}`

func TestHBaseStrictChange(t *testing.T) {
	rules := api.HBaseRules{AllowedTables: "events", AllowedFamilies: "cf", AllowPut: true, AllowDeleteVersion: true, AllowCreateTable: true, AllowAddFamily: true}
	plan := func(text, access string, r api.HBaseRules) (operation, error) {
		var c change
		if !decodeStrict(text, &c, 128<<10) {
			return nil, badChange
		}
		return c.plan(&api.HBaseConnectionConfig{Access: access, Namespace: "demo"}, r)
	}
	del := strings.Replace(strings.Split(validPut, `,"value":{"encoding":"base64"`)[0]+"}", "put", "delete_version", 1)
	for _, tc := range []struct{ access, text, id string }{{"dml", validPut, "HBaseAllowPut"}, {"dml", del, "HBaseAllowDeleteVersion"}, {"ddl", validDDL, "HBaseAllowCreateTable"}, {"ddl", strings.Replace(validDDL, "create_table", "add_family", 1), "HBaseAllowAddFamily"}} {
		if _, err := plan(tc.text, tc.access, rules); err != nil {
			t.Fatal(err)
		}
		requireChangeBlock(t, tc.access, tc.text, api.HBaseRules{}, tc.id)
		requireChangeBlock(t, tc.access, strings.Replace(tc.text, "events", "other", 1), rules, "HBaseAllowedTables")
		requireChangeBlock(t, tc.access, strings.Replace(tc.text, `"cf"`, `"other"`, 1), rules, "HBaseAllowedFamilies")
		for _, access := range []string{"", "ddl", "dml"} {
			if access != tc.access {
				if _, err := plan(tc.text, access, rules); err == nil {
					t.Fatal("cross-profile operation")
				}
			}
		}
		for _, bad := range []string{tc.text + tc.text, "[" + tc.text + "]", strings.Replace(tc.text, "events", "demo:events", 1), strings.Replace(tc.text, "events", "other", 1), strings.Replace(tc.text, `"cf"`, `"other"`, 1), `{"op":"drop_table",` + tc.text[1:], `{"x":null,` + tc.text[1:], `{"family":"cf",` + tc.text[1:]} {
			if _, err := plan(bad, tc.access, rules); err == nil {
				t.Error("invalid change accepted")
			}
		}
	}
	for _, bad := range []string{strings.Replace(del, "123", "0", 1), strings.Replace(del, "123", "9223372036854775807", 1), strings.Replace(del, "71", "", 1), strings.Replace(del, `"timestamp":123`, `"timestamp":null`, 1), strings.Replace(del, `"timestamp":123`, `"ttl_seconds":0`, 1), strings.Replace(validPut, "put", "delete_version", 1), strings.Replace(validPut, "AP8=", strings.Repeat("AAAA", 22000), 1), `{"max_versions":0,` + del[1:]} {
		if _, err := plan(bad, "dml", rules); err == nil {
			t.Error("unsafe version or payload accepted")
		}
	}
	for _, bad := range []string{strings.Replace(validDDL, "86400", "0", 1), strings.Replace(validDDL, "86400", "31536001", 1), strings.Replace(validDDL, ":3", ":11", 1), strings.Replace(validDDL, "create_table", "delete_table", 1), `{"timestamp":0,` + validDDL[1:]} {
		if _, err := plan(bad, "ddl", rules); err == nil {
			t.Error("unsafe schema accepted")
		}
	}
	op, err := plan(del, "dml", rules)
	if err != nil {
		t.Fatal(err)
	}
	if err := op(t.Context(), deleteCapture{}); err != nil {
		t.Fatal(err)
	}
}

type deleteCapture struct{ mutation.Changes }

func (deleteCapture) DeleteSingle(_ context.Context, table []byte, d *mutation.TDelete) error {
	if string(table) != "demo:events" || d.DeleteType != 0 || string(d.Row) != "row" || len(d.Columns) != 1 || string(d.Columns[0].Family) != "cf" || string(d.Columns[0].Qualifier) != "q" || d.Columns[0].Timestamp != 123 {
		return errors.New("wrong delete scope")
	}
	return nil
}

func TestHBaseChangeApprovalAndGateway(t *testing.T) {
	cfg := &api.HBaseConnectionConfig{Address: "127.0.0.1", Port: 10001, Transport: "buffered", Protocol: "binary", AuthMode: "simple", Access: "dml", Namespace: "demo", ProbeTable: "events"}
	source := &api.DataSource{Kind: "hbase", SourceID: "test", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: cfg}}
	order := &api.Order{WorkId: "1", SourceId: "test", Type: 1, Username: "author", Sql: validPut, DataBase: "demo"}
	rules := &api.AuditRole{HBaseRules: api.HBaseRules{AllowPut: true, AllowedTables: "events", AllowedFamilies: "cf"}}
	req := &api.ExecRequest{Order: order, Source: source, RuleSet: rules}
	deny := func(reason string) {
		t.Helper()
		reply := Execute(t.Context(), req)
		if reply.Ok || reply.ExecutionState != "not_started" || !strings.Contains(reply.Error, reason) {
			t.Fatal(reply.Error)
		}
	}
	deny("HBaseApprovalIntegrity")
	req.Authorization = &api.ExecutionAuthorization{ApprovedBy: "reviewer", ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour), ObjectsHash: "evidence", Digest: api.ApprovalDigest(order, source, rules)}
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "true")
	t.Setenv("ENGINE_HBASE_DML_GATEWAY", "")
	t.Setenv("ENGINE_HBASE_DDL_GATEWAY", "")
	deny("未启用")
	cfg.Port++
	deny("HBaseApprovalIntegrity")
	cfg.Port--
	rules.AllowPut = false
	deny("HBaseApprovalIntegrity")
	rules.AllowPut = true
	order.Sql += " "
	deny("HBaseApprovalIntegrity")
	order.Sql = validPut
	req.Authorization.ApprovedBy = order.Username
	deny("HBaseApprovalIntegrity")
	req.Authorization.ApprovedBy = "reviewer"
	order.Type = 0
	req.Authorization.Digest = api.ApprovalDigest(order, source, rules)
	deny("不匹配")
	if _, err := prepare(source, "demo", scan, rules, 0); err == nil {
		t.Fatal("write identity queried")
	}
}

// Both paths must decide statically, even with the gateway disabled.
func requireChangeBlock(t *testing.T, access, text string, rules api.HBaseRules, id string) {
	t.Helper()
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "false")
	cfg := &api.HBaseConnectionConfig{Address: "127.0.0.1", Port: 10001, Namespace: "demo", ProbeTable: "events", Access: access, Transport: "buffered", Protocol: "binary", AuthMode: "simple"}
	if access == "admin" {
		cfg.ProbeTable, cfg.Transport, cfg.Protocol, cfg.ClusterID = "", "mtls", "admin-v1", "id"
	}
	src := &api.DataSource{Kind: "hbase", SourceID: "test", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: cfg}}
	role := &api.AuditRole{HBaseRules: rules}
	check := Preflight(t.Context(), &api.CheckRequest{Source: src, Schema: "demo", Mode: "write", Sql: text, RuleSet: role})
	if check.Ok || !strings.HasPrefix(check.Error, id+"：") || len(check.Records) != 1 || len(check.Records[0].Findings) != 1 {
		t.Errorf("expected %s, got %+v", id, check)
		return
	}
	f := check.Records[0].Findings[0]
	if f.RuleID != id || f.Level != "error" || f.Action != "BLOCK" || f.Category != "change" || api.HBaseReviewHash(check.Records) != "" {
		t.Errorf("unexpected block: %+v", f)
	}
	order := &api.Order{Sql: text, WorkId: "test", SourceId: src.SourceID, DataBase: "demo", Username: "writer"}
	if access == "dml" {
		order.Type = 1
	}
	auth := &api.ExecutionAuthorization{Digest: api.ApprovalDigest(order, src, role), ObjectsHash: "evidence", ApprovedBy: "reviewer", ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)}
	exec := Execute(t.Context(), &api.ExecRequest{Order: order, Source: src, RuleSet: role, Authorization: auth})
	if exec.Ok || exec.ExecutionState != "not_started" || exec.Error != check.Error || len(exec.Records) != 1 || len(exec.Records[0].Findings) != 1 || exec.Records[0].Findings[0].RuleID != id {
		t.Errorf("check %s vs execution %+v", check.Error, exec)
	}
}

func TestHBaseChangeThresholds(t *testing.T) {
	const modify = `{"op":"modify_family","table":"events","family":"cf","max_versions":3,"ttl_seconds":86400,"confirm":"demo:events:cf"}`
	allowed := api.HBaseRules{AllowedTables: "events", AllowedFamilies: "cf", AllowPut: true, AllowCreateTable: true, AllowAddFamily: true, AllowModifyFamily: true}
	// An accepted static plan must not need a live transport or dispatch a write.
	accept := func(access, text string, rules api.HBaseRules) {
		t.Helper()
		cfg := &api.HBaseConnectionConfig{Access: access, Namespace: "demo"}
		if access == "admin" {
			if _, _, err := parseAdmin(text, cfg, rules); err != nil {
				t.Fatal(err)
			}
			return
		}
		var c change
		if !decodeStrict(text, &c, 128<<10) {
			t.Fatal("invalid fixture")
		}
		if op, err := c.plan(cfg, rules); err != nil || op == nil {
			t.Fatalf("%s: %v", c.Op, err)
		}
	}
	for _, tc := range []struct {
		encoding, value string
		size            int
	}{{"base64", "AP8=", 2}, {"hex", "00ff", 2}, {"utf8", "汉", 3}} {
		text := strings.NewReplacer("base64", tc.encoding, "AP8=", tc.value).Replace(validPut)
		rules := allowed
		accept("dml", text, rules)
		rules.MaxPutValueBytes = tc.size
		accept("dml", text, rules)
		rules.MaxPutValueBytes--
		requireChangeBlock(t, "dml", text, rules, "HBaseMaxPutValueBytes")
	}
	for _, tc := range []struct{ access, text string }{{"ddl", validDDL}, {"ddl", strings.Replace(validDDL, "create_table", "add_family", 1)}, {"admin", modify}} {
		rules := allowed
		accept(tc.access, tc.text, rules)
		rules.MaxFamilyVersions, rules.MaxFamilyTTLSeconds = 3, 86400
		accept(tc.access, tc.text, rules)
		rules.MaxFamilyVersions = 2
		requireChangeBlock(t, tc.access, tc.text, rules, "HBaseMaxFamilyVersions")
		rules.MaxFamilyVersions, rules.MaxFamilyTTLSeconds = 3, 86399
		requireChangeBlock(t, tc.access, tc.text, rules, "HBaseMaxFamilyTTLSeconds")
	}
}

func TestHBaseChangeValidationPrecedesPolicy(t *testing.T) {
	rules := api.HBaseRules{MaxPutValueBytes: 1, MaxFamilyVersions: 1, MaxFamilyTTLSeconds: 60}
	requireChangeBlock(t, "dml", validPut, rules, "HBaseAllowPut")
	requireChangeBlock(t, "ddl", validDDL, rules, "HBaseAllowCreateTable")
	for _, tc := range []struct{ access, text string }{
		{"dml", strings.Replace(validPut, "AP8=", "invalid", 1)},
		{"dml", strings.Replace(validPut, "123", "0", 1)},
		{"dml", strings.Replace(validPut, "put", "delete_version", 1)},
		{"ddl", strings.Replace(validDDL, "86400", "59", 1)},
		{"ddl", strings.Replace(validDDL, "create_table", "drop_table", 1)},
		{"dml", validDDL}, {"ddl", validPut},
	} {
		var c change
		if !decodeStrict(tc.text, &c, 128<<10) {
			t.Fatal("invalid fixture")
		}
		if _, err := c.plan(&api.HBaseConnectionConfig{Access: tc.access}, rules); err != badChange {
			t.Errorf("%s/%s: expected command error, got %v", tc.access, c.Op, err)
		}
	}
	for _, text := range []string{
		`{"op":"grant","table":"events","principal":"bad user","action":"READ","confirm":"demo:events:bad user:READ"}`,
		`{"op":"modify_family","table":"events","family":"cf","max_versions":11,"ttl_seconds":3600,"confirm":"demo:events:cf"}`,
		`{"op":"set_balancer","enabled":false,"table":"","confirm":"cluster:id"}`,
	} {
		if _, _, err := parseAdmin(text, &api.HBaseConnectionConfig{Namespace: "demo", ClusterID: "id"}, rules); err != errAdmin {
			t.Errorf("expected parameter error, got %v", err)
		}
	}
}
