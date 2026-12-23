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
		if _, err := plan(tc.text, tc.access, api.HBaseRules{AllowedTables: "events", AllowedFamilies: "cf"}); err == nil || !strings.Contains(err.Error(), tc.id) {
			t.Fatalf("missing %s denial: %v", tc.id, err)
		}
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
	req := &api.ExecRequest{Order: order, Source: source, RuleSet: rules, DBAApproval: &api.DBAApproval{Approved: true, Approver: "dba", Reason: "approved"}}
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
	req.DBAApproval.Approver = "author"
	deny("不匹配")
	req.DBAApproval.Approver = "dba"
	order.Type = 0
	req.Authorization.Digest = api.ApprovalDigest(order, source, rules)
	deny("不匹配")
	if _, err := prepare(source, "demo", scan, rules, 0); err == nil {
		t.Fatal("write identity queried")
	}
}
