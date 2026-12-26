package hbase

import (
	"bytes"
	"strings"
	"testing"

	"engine/api"
	wire "engine/internal/hbasethrift"
)

const scan = `{"op":"scan","table":"events","prefix":{"encoding":"hex","value":"00ff"},"columns":[{"family":"cf","qualifier":{"encoding":"base64","value":"/w=="}}]}`

func parse(text string, platformLimit uint64) (command, error) {
	return parseWithRules(text, platformLimit, api.HBaseRules{})
}

func TestStrictScan(t *testing.T) {
	c, err := parse(scan, 3)
	if err != nil || !bytes.Equal(c.start, []byte{0, 255}) || !bytes.Equal(c.stop, []byte{1}) || c.limit != 3 || c.columns[0].Qualifier[0] != 255 {
		t.Fatalf("%+v: %v", c, err)
	}
	explicit := strings.Replace(scan, `"prefix"`, `"stop_row":{"encoding":"utf8","value":"a"},"start_row"`, 1)
	if _, err := parse(explicit, 0); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{scan + scan, `[]`, strings.Replace(explicit, "00ff", "ff", 1), strings.Replace(scan, "events", string([]byte{255}), 1)} {
		if _, err := parse(text, 0); err == nil {
			t.Error("invalid input accepted")
		}
	}
	for _, pair := range [][2]string{{"00ff", "ffff"}, {"00ff", "0"}, {"/w==", "/x=="}, {"events", "other:events"}, {"scan", "put"}, {"prefix", "start_row"}, {"prefix", "row"}, {"columns", "Columns"}, {`"op"`, `"op":"get","op"`}, {`"op"`, `"limit":null,"op"`}, {`"op"`, `"limit":101,"op"`}, {`"op"`, `"limit":0,"op"`}, {`"op"`, `"max_versions":2,"op"`}, {`"op"`, `"filter":"x","op"`}, {`"prefix"`, `"start_row":{"encoding":"hex","value":"01"},"prefix"`}, {`[{"family":"cf","qualifier":{"encoding":"base64","value":"/w=="}}]`, `[]`}} {
		if _, err := parse(strings.Replace(scan, pair[0], pair[1], 1), 0); err == nil {
			t.Errorf("accepted %v", pair)
		}
	}
}
func TestRenderFailsClosed(t *testing.T) {
	c, err := parse(scan, 1)
	if err != nil {
		t.Fatal(err)
	}
	ts := int64(123)
	yes := true
	cell := &wire.TCell{Family: []byte("cf"), Qualifier: []byte{255}, Timestamp: &ts, Value: []byte("data")}
	r := &wire.TResult_{Row: c.start, ColumnValues: []*wire.TCell{cell}}
	result, err := render([]*wire.TResult_{r}, c, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"row_key", "qualifier", "value"} {
		if result.Data[0][k] != "******" {
			t.Fatal(k)
		}
	}
	for _, rs := range [][]*wire.TResult_{{r, r}, {{Row: c.stop}}, {{Row: c.start, Partial: &yes}}, {{Row: c.start, Stale: &yes}}, {{Row: c.start, ColumnValues: []*wire.TCell{cell, cell}}}} {
		if v, e := render(rs, c, false); v != nil || e == nil {
			t.Error("invalid response accepted")
		}
	}
	cell.Value = make([]byte, maxValue+1)
	if _, err := render([]*wire.TResult_{r}, c, false); err != errBudget {
		t.Fatal(err)
	}
	cell.Family = []byte("other")
	if _, err := render([]*wire.TResult_{r}, c, false); err != errGateway {
		t.Fatal(err)
	}
}

func TestScanResultBudgets(t *testing.T) {
	c, err := parse(scan, 0)
	if err != nil {
		t.Fatal(err)
	}
	ts := int64(123)
	columns := make([]*wire.TColumn, 16)
	cells := make([]*wire.TCell, 16)
	for i := range columns {
		columns[i] = &wire.TColumn{Family: []byte("cf"), Qualifier: []byte{byte(i)}}
		cells[i] = &wire.TCell{Family: columns[i].Family, Qualifier: columns[i].Qualifier, Timestamp: &ts, Value: []byte("ok")}
	}
	c.columns = columns
	rows := make([]*wire.TResult_, 63)
	for i := range rows {
		rows[i] = &wire.TResult_{Row: []byte{0, 255, byte(i)}, ColumnValues: cells}
	}
	if data, err := render(rows[:62], c, false); err != nil || len(data.Data) != 992 {
		t.Fatalf("expected 992 cells: %v", err)
	}
	if data, err := render(rows, c, false); data != nil || err != errBudget {
		t.Fatal("accepted more than 1000 cells")
	}
	for _, cell := range cells {
		cell.Value = make([]byte, maxValue)
	}
	if data, err := render(rows[:4], c, false); data != nil || err != errBudget {
		t.Fatal("accepted more than 4 MiB")
	}
}

func TestHBaseBlockedReadRetainsNotes(t *testing.T) {
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "false")
	cfg := &api.HBaseConnectionConfig{Address: "127.0.0.1", Port: 9090, Namespace: "demo", ProbeTable: "events", Transport: "buffered", Protocol: "binary", AuthMode: "simple"}
	src := &api.DataSource{Kind: "hbase", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: cfg}}
	role := &api.AuditRole{HBaseRules: api.HBaseRules{RequireLimit: true, MaxScanRows: 99, RuleLevels: map[string]string{"HBaseRequireLimit": "warn"}}}
	check := Preflight(t.Context(), &api.CheckRequest{Source: src, Schema: "demo", Mode: "query", Sql: scan, RuleSet: role})
	result, err := Read(t.Context(), &api.ReadRequest{Source: src, Schema: "demo", SQL: scan, RuleSet: role, Limit: 1})
	if check.Ok || result != nil || err == nil || err.Error() != check.Error ||
		!strings.HasPrefix(check.Error, "HBaseMaxScanRows：") || !strings.HasSuffix(check.Error, "；[HBaseRequireLimit WARN] Scan 必须显式指定 limit") ||
		strings.Contains(check.Error, "00ff") || strings.Contains(check.Error, "/w==") {
		t.Fatalf("check %q vs read %v", check.Error, err)
	}
}
