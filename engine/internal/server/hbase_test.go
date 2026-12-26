package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"engine/api"
	"engine/governance"
	wire "engine/internal/hbasethrift"

	"github.com/apache/thrift/lib/go/thrift"
)

type demoHBase struct {
	t               *testing.T
	denyDescriptors *atomic.Bool
	oversized       *atomic.Bool
}

func (g demoHBase) GetTableNamesByNamespace(_ context.Context, name string) ([]*wire.TTableName, error) {
	if name != "demo" {
		g.t.Error("unexpected namespace")
	}
	return []*wire.TTableName{{Ns: []byte(name), Qualifier: []byte("events")}}, nil
}
func (g demoHBase) GetTableDescriptor(_ context.Context, name *wire.TTableName) (*wire.TDescriptor, error) {
	if g.denyDescriptors.Load() {
		return nil, &wire.TIOError{}
	}
	if string(name.Ns) != "demo" || string(name.Qualifier) != "events" {
		g.t.Error("wrong descriptor")
	}
	ttl := int32(3600)
	return &wire.TDescriptor{TableName: name, Columns: []*wire.TFamily{{Name: []byte("cf"), TimeToLive: &ttl}}}, nil
}
func (g demoHBase) row(table []byte, cols []*wire.TColumn) *wire.TResult_ {
	if string(table) != "demo:events" || len(cols) != 1 || string(cols[0].Family) != "cf" || string(cols[0].Qualifier) != "q" {
		g.t.Error("wrong projection")
	}
	value := []byte{0, 255}
	if g.oversized.Load() {
		value = make([]byte, (64<<10)+1)
	}
	ts := int64(9007199254740993)
	return &wire.TResult_{Row: []byte("abc"), ColumnValues: []*wire.TCell{{Family: []byte("cf"), Qualifier: []byte("q"), Value: value, Timestamp: &ts}}}
}
func (g demoHBase) Get(_ context.Context, table []byte, req *wire.TGet) (*wire.TResult_, error) {
	if string(req.Row) != "abc" || req.GetMaxVersions() != 1 {
		g.t.Error("wrong get")
	}
	return g.row(table, req.Columns), nil
}
func (g demoHBase) GetScannerResults(_ context.Context, table []byte, req *wire.TScan, n int32) ([]*wire.TResult_, error) {
	if string(req.StartRow) != "abc" || string(req.StopRow) != "abd" || req.GetMaxVersions() != 1 || req.GetLimit() != 3 || n != 3 {
		g.t.Error("wrong scan bounds")
	}
	return []*wire.TResult_{g.row(table, req.Columns)}, nil
}
func demoSource(host string, port int) *api.DataSource {
	return &api.DataSource{Kind: "hbase", SourceID: "test", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: &api.HBaseConnectionConfig{Address: host, Port: port, Namespace: "demo", ProbeTable: "events", Transport: "buffered", Protocol: "binary", AuthMode: "simple"}}}
}

const demoGet = `{"op":"get","table":"events","row":{"encoding":"utf8","value":"abc"},"columns":[{"family":"cf","qualifier":{"encoding":"utf8","value":"q"}}]}`

func demoRead(s *api.DataSource) *api.ReadRequest {
	return &api.ReadRequest{Version: api.DataSourceContractVersion, Source: s, Actor: "tester", Schema: "demo", SQL: demoGet, Limit: 3, RuleSet: &api.AuditRole{}}
}

func TestHBaseThrift2(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var denyDescriptors, oversized atomic.Bool
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				stream := thrift.NewStreamTransportRW(c)
				proto := thrift.NewTBinaryProtocolConf(stream, nil)
				processor := wire.NewGatewayProcessor(demoHBase{t: t, denyDescriptors: &denyDescriptors, oversized: &oversized})
				for {
					ok, e := processor.Process(t.Context(), proto, proto)
					if !ok || e != nil {
						return
					}
				}
			})
		}
	})
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	e := NewEngine()
	ctx := t.Context()
	s := demoSource("127.0.0.1", ln.Addr().(*net.TCPAddr).Port)
	req := &api.SourceRequest{Version: api.DataSourceContractVersion, Source: s, Operation: api.SourceTest, Database: "demo", Object: "events"}
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "false")
	if e.Source(ctx, req).Ok {
		t.Fatal("disabled gateway accepted")
	}
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "true")
	for _, op := range []api.SourceOperation{api.SourceTest, api.SourceTreeDatabases, api.SourceCollections, api.SourceFields, api.SourceInspect} {
		req.Operation = op
		req.Inspect = api.ObjectRequest{Database: "demo", Object: "events", Tab: "fields"}
		r := e.Source(ctx, req)
		if !r.Ok || op == api.SourceTreeDatabases && len(r.Nodes) != 1 || op == api.SourceCollections && (len(r.Names) != 1 || r.Names[0] != "events") || op == api.SourceFields && (len(r.Fields) != 2 || r.Fields[1].Extra != "TTL=3600") || op == api.SourceInspect && (r.Detail == nil || len(r.Detail.Rows) != 2) {
			t.Fatalf("%s: %+v", op, r)
		}
	}
	// HBase 2.5.11 AccessController allows READ without granting CREATE or ADMIN.
	denyDescriptors.Store(true)
	if e.Source(ctx, req).Ok {
		t.Fatal("descriptor denial ignored")
	}
	req.Operation = api.SourceTest
	if r := e.Source(ctx, req); !r.Ok {
		t.Fatalf("read-only probe requires descriptor permission: %s", r.Error)
	}
	s.Connection.HBase.ProbeTable = "unlisted"
	if e.Source(ctx, req).Ok {
		t.Fatal("invisible probe table accepted")
	}
	s.Connection.HBase.ProbeTable = "events"
	q := demoRead(s)
	check := &api.CheckRequest{Source: s, Mode: "query", Schema: "demo", Sql: q.SQL, RuleSet: q.RuleSet}
	if r, err := e.Check(ctx, check); err != nil || !r.Ok {
		t.Fatalf("%+v %v", r, err)
	}
	check.Mode = "change"
	if r, _ := e.Check(ctx, check); r.Ok {
		t.Fatal("change preflight accepted")
	}
	if r, err := e.Exec(ctx, &api.ExecRequest{Source: s, Order: &api.Order{Sql: q.SQL}, RuleSet: q.RuleSet}); err != nil || r.Ok || r.ExecutionState != "not_started" || r.Error != api.HBaseReadOnly {
		t.Fatalf("%+v %v", r, err)
	}
	for _, sql := range []string{demoGet, strings.NewReplacer(`"get"`, `"scan"`, `"row"`, `"prefix"`).Replace(demoGet)} {
		q.SQL = sql
		r, err := e.Read(ctx, q)
		if err != nil || !r.Ok || len(r.Results) != 1 || len(r.Results[0].Data) != 1 {
			t.Fatalf("%+v %v", r, err)
		}
		row := r.Results[0].Data[0]
		if row["value"] != "AP8=" || row["row_key"] != "YWJj" || row["timestamp"] != "9007199254740993" {
			t.Fatal(row)
		}
	}
	// The mock gateway sees the platform limit of 3, but audit checks the requested 100.
	q.RuleSet.HBaseRules = api.HBaseRules{RequireLimit: true, MaxScanRows: 5, MaxScanCells: 99, RuleLevels: map[string]string{
		"HBaseRequireLimit": "observe", "HBaseMaxScanRows": "warn", "HBaseMaxScanCells": "observe",
	}}
	if r, err := e.Read(ctx, q); err != nil || !r.Ok || !strings.Contains(r.Audit, "HBaseRequireLimit OBSERVE") || !strings.Contains(r.Audit, "HBaseMaxScanRows WARN") || !strings.Contains(r.Audit, "HBaseMaxScanCells OBSERVE") {
		t.Fatalf("missing non-blocking read audit: %+v %v", r, err)
	}
	q.RuleSet.HBaseRules = api.HBaseRules{}
	before := governance.Sockets.Render()
	oversized.Store(true)
	if r, _ := e.Read(ctx, q); r.Ok || !strings.Contains(r.Error, "预算") || len(r.Results) != 0 || governance.Sockets.Render() != before {
		t.Fatal("oversize response leaked results or socket budget")
	}
	oversized.Store(false)
	q.RuleSet.ForceMask = true
	if r, _ := e.Read(ctx, q); !r.Ok || r.Results[0].Data[0]["value"] != "******" {
		t.Fatal("rule masking failed")
	}
	q.RuleSet.ForceMask = false
	s.InsulateWordList = "secret"
	if r, _ := e.Read(ctx, q); !r.Ok || r.Results[0].Data[0]["row_key"] != "******" {
		t.Fatal(r)
	}
	q.Schema = "other"
	if r, _ := e.Read(ctx, q); r.Ok {
		t.Fatal("cross namespace allowed")
	}
	s.Production = true
	if e.Source(ctx, req).Ok {
		t.Fatal("production metadata allowed")
	}
}

// Opt in only for a dedicated test fixture; do not use production data.
func TestHBaseLive(t *testing.T) {
	address := os.Getenv("YEARNING_HBASE_TEST_ADDR")
	if address == "" {
		t.Skip("requires isolated demo:events fixture")
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	s := demoSource(host, n)
	const token = "pv010-isolated-test"
	base, stop := startHTTPTest(t, token)
	defer stop()
	cli := &http.Client{Timeout: 15 * time.Second}
	call := func(t *testing.T, path string, request, response any) {
		t.Helper()
		res, body := postJSON(t, cli, base+path, token, request)
		if res.StatusCode != http.StatusOK || json.Unmarshal(body, response) != nil {
			t.Fatalf("invalid %s response: HTTP %d", path, res.StatusCode)
		}
	}
	source := func(t *testing.T, op api.SourceOperation) api.SourceReply {
		t.Helper()
		var r api.SourceReply
		call(t, "/source", &api.SourceRequest{Version: api.DataSourceContractVersion, Source: s, Operation: op, Database: "demo", Object: "events"}, &r)
		return r
	}
	read := func(t *testing.T, text string) api.ReadReply {
		t.Helper()
		q := demoRead(s)
		q.SQL = text
		var r api.ReadReply
		call(t, "/read", q, &r)
		return r
	}
	if r := source(t, api.SourceTest); !r.Ok {
		t.Fatalf("probe: %s", r.Error)
	}
	tables := source(t, api.SourceCollections)
	if !tables.Ok || !slices.Contains(tables.Names, "events") {
		t.Fatalf("list: events not visible: %s", tables.Error)
	}
	scan := strings.NewReplacer(`"get"`, `"scan"`, `"row"`, `"prefix"`).Replace(demoGet)
	for _, tc := range []struct{ name, sql string }{{"get", demoGet}, {"scan", scan}} {
		t.Run(tc.name, func(t *testing.T) {
			r := read(t, tc.sql)
			if !r.Ok || len(r.Results) != 1 || len(r.Results[0].Data) == 0 {
				t.Fatalf("fixture read failed: %s", r.Error)
			}
			row := r.Results[0].Data[0]
			if row["row_key"] != "YWJj" || row["family"] != "cf" || row["qualifier"] != "cQ==" {
				t.Fatal("unexpected row or projection")
			}
		})
	}
	t.Run("masked", func(t *testing.T) {
		s.InsulateWordList = "q"
		defer func() { s.InsulateWordList = "" }()
		r := read(t, demoGet)
		if !r.Ok || len(r.Results) != 1 || len(r.Results[0].Data) != 1 {
			t.Fatalf("masked get failed: %s", r.Error)
		}
		row := r.Results[0].Data[0]
		for _, k := range []string{"row_key", "qualifier", "value"} {
			if row[k] != "******" {
				t.Errorf("%s is not masked", k)
			}
		}
	})
	t.Run("disabled_gateway", func(t *testing.T) {
		t.Setenv("ENGINE_HBASE_TEST_ENABLED", "false")
		if r := source(t, api.SourceTest); r.Ok || !strings.Contains(r.Error, "未启用") {
			t.Fatal("gateway probe was not disabled")
		}
		if r := read(t, demoGet); r.Ok || !strings.Contains(r.Error, "未启用") || len(r.Results) != 0 {
			t.Fatal("gateway read was not disabled")
		}
	})
	if os.Getenv("YEARNING_HBASE_TEST_FIXTURE") == "true" {
		t.Run("unknown_family", func(t *testing.T) {
			if r := read(t, strings.Replace(demoGet, `"cf"`, `"notfound"`, 1)); r.Ok || r.Error == "" || len(r.Results) != 0 {
				t.Fatal("unknown family accepted")
			}
		})
		t.Run("bounded_scanner_release", func(t *testing.T) {
			q := demoRead(s)
			q.SQL = strings.Replace(scan, `"op"`, `"limit":1,"op"`, 1)
			q.RuleSet.HBaseRules = api.HBaseRules{RequireLimit: true, MaxScanRows: 1, MinPrefixBytes: 3, MaxColumns: 1, AllowedTables: "events", AllowedFamilies: "cf", ForceMask: true}
			before := governance.Sockets.Render()
			for range 12 {
				var r api.ReadReply
				call(t, "/read", q, &r)
				if !r.Ok || len(r.Results) != 1 || len(r.Results[0].Data) != 1 || r.Results[0].Data[0]["value"] != "******" || governance.Sockets.Render() != before {
					t.Fatalf("bounded scan failed or socket not released: %s", r.Error)
				}
			}
		})
		interval := strings.Replace(scan, `"prefix"`, `"stop_row":{"encoding":"hex","value":"616264"},"start_row"`, 1)
		for _, tc := range []struct {
			name, sql string
			limit     uint64
			values    []string
		}{
			{"latest_only", demoGet, 3, []string{"pv010-live"}},
			{"prefix_bounds", scan, 3, []string{"pv010-live", "prefix-second"}},
			{"interval_bounds", interval, 3, []string{"pv010-live", "prefix-second"}},
			{"platform_limit", scan, 1, []string{"pv010-live"}},
			{"scan_limit", strings.Replace(scan, `"op"`, `"limit":1,"op"`, 1), 3, []string{"pv010-live"}},
			{"empty_get", strings.Replace(demoGet, "abc", "no-such-key", 1), 3, nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				q := demoRead(s)
				q.SQL = tc.sql
				q.Limit = tc.limit
				var r api.ReadReply
				call(t, "/read", q, &r)
				if !r.Ok || len(r.Results) != 1 || len(r.Results[0].Data) != len(tc.values) {
					t.Fatalf("unexpected fixture result: %s", r.Error)
				}
				for i, v := range tc.values {
					if r.Results[0].Data[i]["value"] != base64.StdEncoding.EncodeToString([]byte(v)) {
						t.Fatalf("unexpected cell at %d", i)
					}
				}
			})
		}
	}
	// Only request the negative-control table when the operator has configured it.
	if os.Getenv("YEARNING_HBASE_TEST_ACL") == "true" {
		t.Run("read_only_acl", func(t *testing.T) {
			s.Connection.HBase.ProbeTable = "restricted"
			hidden := source(t, api.SourceTest)
			s.Connection.HBase.ProbeTable = "events"
			if hidden.Ok || hidden.Error == "" {
				t.Fatal("invisible probe table accepted")
			}
			if slices.Contains(tables.Names, "restricted") {
				t.Fatal("unexpected table visibility")
			}
			if r := source(t, api.SourceFields); r.Ok || r.Error == "" || len(r.Fields) != 0 {
				t.Fatal("expected descriptor access to be denied")
			}
			for _, text := range []string{demoGet, scan} {
				r := read(t, strings.Replace(text, "events", "restricted", 1))
				if r.Ok || r.Error == "" || len(r.Results) != 0 {
					t.Fatal("expected restricted table access to be denied")
				}
			}
			if r := read(t, demoGet); !r.Ok {
				t.Fatalf("authorized read after denial failed: %s", r.Error)
			}
		})
	}
}

func TestHBaseCancelClosesSocket(t *testing.T) {
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "true")
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_ = ln.SetDeadline(time.Now().Add(3 * time.Second))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := demoSource("127.0.0.1", ln.Addr().(*net.TCPAddr).Port)
	done := make(chan *api.SourceReply, 1)
	go func() {
		done <- NewEngine().Source(ctx, &api.SourceRequest{Version: api.DataSourceContractVersion, Source: s, Operation: api.SourceTest})
	}()
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 256)
	if _, err = c.Read(buf); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case r := <-done:
		if r.Ok {
			t.Fatal("cancelled call succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation stalled")
	}
	for {
		if _, err = c.Read(buf); err != nil {
			if e, ok := err.(net.Error); ok && e.Timeout() {
				t.Fatal("socket still open")
			}
			break
		}
	}
}

func TestHBasePolicyParity(t *testing.T) {
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "false")
	e := NewEngine()
	s := demoSource("127.0.0.1", 9090)
	scan := strings.NewReplacer(`"get"`, `"scan"`, `"row"`, `"prefix"`).Replace(demoGet)
	interval := strings.Replace(scan, `"prefix"`, `"stop_row":{"encoding":"utf8","value":"abd"},"start_row"`, 1)
	two := strings.Replace(demoGet, `"columns":[`, `"columns":[{"family":"meta","qualifier":{"encoding":"utf8","value":"q"}},`, 1)
	for _, tc := range []struct {
		id, text string
		rules    api.HBaseRules
	}{
		{"HBaseForbidScan", scan, api.HBaseRules{ForbidScan: true}},
		{"HBaseRequireLimit", scan, api.HBaseRules{RequireLimit: true}},
		{"HBaseMaxScanRows", strings.Replace(scan, `"op"`, `"limit":8,"op"`, 1), api.HBaseRules{MaxScanRows: 7}},
		{"HBaseMaxScanRows", scan, api.HBaseRules{MaxScanRows: 99}},
		{"HBaseAllowedTables", demoGet, api.HBaseRules{AllowedTables: "Events,other"}},
		{"HBaseAllowedFamilies", two, api.HBaseRules{AllowedFamilies: "meta"}},
		{"HBaseMaxColumns", two, api.HBaseRules{MaxColumns: 1}},
		{"HBaseMinPrefixBytes", interval, api.HBaseRules{MinPrefixBytes: 1}},
		{"HBaseMinPrefixBytes", strings.Replace(scan, `"utf8","value":"abc"`, `"hex","value":"616263"`, 1), api.HBaseRules{MinPrefixBytes: 4}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			req := demoRead(s)
			req.SQL = tc.text
			req.RuleSet.HBaseRules = tc.rules
			check, err := e.Check(t.Context(), &api.CheckRequest{Source: s, Schema: "demo", Mode: "query", Sql: req.SQL, RuleSet: req.RuleSet})
			if err != nil || check.Ok || len(check.Records) != 1 || len(check.Records[0].Findings) != 1 || check.Records[0].Findings[0].RuleID != tc.id || !strings.HasPrefix(check.Error, tc.id) {
				t.Fatalf("check: %+v %v", check, err)
			}
			r, err := e.Read(t.Context(), req)
			if err != nil || r.Ok || len(r.Results) > 0 || r.Error != check.Error {
				t.Fatalf("read: %+v %v", r, err)
			}
		})
	}
}

func TestHBaseScanCellsAndOrderedFindings(t *testing.T) {
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "false")
	e := NewEngine()
	q := demoRead(demoSource("127.0.0.1", 9090)) // Platform limit 3 does not reduce the requested cells.
	get := strings.Replace(demoGet, `"columns":[`, `"columns":[{"family":"cf","qualifier":{"encoding":"utf8","value":"private"}},`, 1)
	scan := strings.NewReplacer(`"get"`, `"scan"`, `"row"`, `"prefix"`).Replace(get)
	limited := strings.Replace(scan, `"op"`, `"limit":20,"op"`, 1)
	check := func(text string, rules api.HBaseRules) *api.CheckReply {
		t.Helper()
		q.SQL, q.RuleSet.HBaseRules = text, rules
		r, err := e.Check(t.Context(), &api.CheckRequest{Source: q.Source, Schema: q.Schema, Mode: "query", Sql: text, RuleSet: q.RuleSet})
		if err != nil || len(r.Records) != 1 {
			t.Fatalf("check: %+v %v", r, err)
		}
		if !r.Ok {
			read, err := e.Read(t.Context(), q)
			if err != nil || read.Ok || read.Error != r.Error || len(read.Results) != 0 {
				t.Fatalf("check %s vs read %+v %v", r.Error, read, err)
			}
		}
		return r
	}
	for _, tc := range []struct {
		text string
		max  int
	}{{get, 1}, {scan, 0}, {scan, 200}, {limited, 40}} {
		if r := check(tc.text, api.HBaseRules{MaxScanCells: tc.max}); !r.Ok || len(r.Records[0].Findings) != 0 {
			t.Errorf("unexpected scan restriction: %+v", r)
		}
	}
	if r := check(limited, api.HBaseRules{MaxScanCells: 39}); r.Ok || !strings.HasPrefix(r.Error, "HBaseMaxScanCells") {
		t.Errorf("20 rows × 2 columns: %+v", r)
	}
	rules := api.HBaseRules{AllowedTables: "events,secretTable", AllowedFamilies: "cf,secretFamily", ForbidScan: true, RequireLimit: true, MaxScanCells: 199, RuleLevels: map[string]string{"HBaseForbidScan": "observe", "HBaseRequireLimit": "warn"}}
	r := check(scan, rules)
	rec := r.Records[0]
	if r.Ok || rec.Level != 1 || !strings.HasPrefix(r.Error, "HBaseMaxScanCells") || rec.Error != r.Error || len(rec.Findings) != 3 {
		t.Fatalf("lost or obscured block: %+v", rec)
	}
	// The host records just the error when Read is blocked. It must stand on
	// its own without copying the command, the allowlists, or the block twice.
	wantError := "HBaseMaxScanCells：" + rec.Findings[2].Message + "；[HBaseForbidScan OBSERVE] 仅允许单行 Get；[HBaseRequireLimit WARN] Scan 必须显式指定 limit"
	if r.Error != wantError || rec.Error != wantError || strings.Contains(rec.Findings[2].Message, "[HBase") {
		t.Errorf("incomplete or duplicated audit: %s / %s", r.Error, rec.Error)
	}
	for _, secret := range []string{"abc", "private", "secretTable", "secretFamily", "events", "qualifier"} {
		if strings.Contains(r.Error, secret) || strings.Contains(rec.Error, secret) {
			t.Error("sensitive data in audit error")
		}
	}
	for i, want := range []struct{ id, action string }{{"HBaseForbidScan", "OBSERVE"}, {"HBaseRequireLimit", "WARN"}, {"HBaseMaxScanCells", "BLOCK"}} {
		f := rec.Findings[i]
		if f.RuleID != want.id || f.Action != want.action || strings.Contains(f.Message, "abc") || strings.Contains(f.Message, "private") {
			t.Errorf("finding %d: %+v", i, f)
		}
	}
	rules.RuleLevels["HBaseMaxScanCells"] = "warn"
	if r := check(scan, rules); !r.Ok || r.Records[0].Level != 2 || len(r.Records[0].Findings) != 3 {
		t.Errorf("non-blocking scan: %+v", r.Records[0])
	}
	delete(rules.RuleLevels, "HBaseRequireLimit")
	if r := check(scan, rules); r.Ok || !strings.HasPrefix(r.Error, "HBaseRequireLimit") || len(r.Records[0].Findings) != 2 {
		t.Errorf("did not stop at first block: %+v", r.Records[0])
	}
}

func TestHBaseQuerySeverity(t *testing.T) {
	e := NewEngine()
	scan := strings.NewReplacer(`"get"`, `"scan"`, `"row"`, `"prefix"`).Replace(demoGet)
	rules := api.HBaseRules{ForbidScan: true, RequireLimit: true, MinPrefixBytes: 4, RuleLevels: map[string]string{
		"HBaseForbidScan": "observe", "HBaseRequireLimit": "warn", "HBaseMinPrefixBytes": "observe",
	}}
	check := func() *api.CheckReply {
		t.Helper()
		r, err := e.Check(t.Context(), &api.CheckRequest{Source: demoSource("127.0.0.1", 9090), Schema: "demo", Mode: "query", Sql: scan, RuleSet: &api.AuditRole{HBaseRules: rules}})
		if err != nil || len(r.Records) != 1 {
			t.Fatalf("check: %+v %v", r, err)
		}
		return r
	}
	if r := check(); !r.Ok || r.Records[0].Level != 2 || len(r.Records[0].Findings) != 3 || strings.Contains(r.Records[0].Error, "abc") {
		t.Fatalf("warning should outrank observations without exposing keys: %+v", r.Records[0])
	}
	rules.RuleLevels["HBaseRequireLimit"] = "observe"
	if r := check(); !r.Ok || r.Records[0].Level != 3 || r.Records[0].Findings[0].Action != "OBSERVE" {
		t.Fatalf("observe: %+v", r.Records[0])
	}
	for _, level := range []string{"error", ""} {
		if level == "" {
			delete(rules.RuleLevels, "HBaseMinPrefixBytes")
		} else {
			rules.RuleLevels["HBaseMinPrefixBytes"] = level
		}
		if r := check(); r.Ok || !strings.HasPrefix(r.Error, "HBaseMinPrefixBytes") || r.Records[0].Level != 1 {
			t.Fatalf("earlier observation hid a blocking rule: %+v", r)
		}
	}
}

func TestHBaseGatewayFailuresReleaseBudget(t *testing.T) {
	for _, mode := range []string{"protocol", "disconnect", "cancel", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("ENGINE_HBASE_TEST_ENABLED", "true")
			ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			q := demoRead(demoSource("127.0.0.1", ln.Addr().(*net.TCPAddr).Port))
			q.SQL = strings.NewReplacer(`"get"`, `"scan"`, `"row"`, `"prefix"`).Replace(demoGet)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			before := governance.Sockets.Render()
			if mode == "disabled" {
				t.Setenv("ENGINE_HBASE_TEST_ENABLED", "false")
			}
			done := make(chan *api.ReadReply, 1)
			go func() { r, _ := NewEngine().Read(ctx, q); done <- r }()
			if mode != "disabled" {
				_ = ln.SetDeadline(time.Now().Add(2 * time.Second))
				c, err := ln.Accept()
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(2 * time.Second))
				buf := make([]byte, 512)
				if _, err = c.Read(buf); err != nil {
					t.Fatal(err)
				}
				switch mode {
				case "protocol":
					_, err = c.Write([]byte("HTTP/1.1 400 Bad Request"))
				case "disconnect":
					err = c.Close()
				case "cancel":
					cancel()
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			select {
			case r := <-done:
				if r == nil || r.Ok || r.Error == "" || len(r.Results) != 0 {
					t.Fatal("failed read returned data")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("gateway call stalled")
			}
			if governance.Sockets.Render() != before {
				t.Fatal("connection budget leaked")
			}
			if mode == "disabled" {
				_ = ln.SetDeadline(time.Now().Add(100 * time.Millisecond))
				if c, err := ln.Accept(); err == nil {
					c.Close()
					t.Fatal("disabled gateway was contacted")
				} else if e, ok := err.(net.Error); !ok || !e.Timeout() {
					t.Fatal(err)
				}
			}
		})
	}
}
