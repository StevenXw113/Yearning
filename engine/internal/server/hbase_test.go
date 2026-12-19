package server

import (
	"context"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"engine/api"
	wire "engine/internal/hbasethrift"

	"github.com/apache/thrift/lib/go/thrift"
)

type demoHBase struct{ t *testing.T }

func (g demoHBase) GetTableNamesByNamespace(_ context.Context, name string) ([]*wire.TTableName, error) {
	if name != "demo" {
		g.t.Error("unexpected namespace")
	}
	return []*wire.TTableName{{Ns: []byte(name), Qualifier: []byte("events")}}, nil
}
func (g demoHBase) GetTableDescriptor(_ context.Context, name *wire.TTableName) (*wire.TDescriptor, error) {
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
	ts := int64(9007199254740993)
	return &wire.TResult_{Row: []byte("abc"), ColumnValues: []*wire.TCell{{Family: []byte("cf"), Qualifier: []byte("q"), Value: []byte{0, 255}, Timestamp: &ts}}}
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
				processor := wire.NewGatewayProcessor(demoHBase{t})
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
	e := NewEngine()
	s := demoSource(host, n)
	q := demoRead(s)
	for _, op := range []api.SourceOperation{api.SourceTest, api.SourceCollections} {
		if r := e.Source(t.Context(), &api.SourceRequest{Version: api.DataSourceContractVersion, Source: s, Operation: op, Database: "demo"}); !r.Ok {
			t.Fatal(r.Error)
		}
	}
	for _, text := range []string{demoGet, strings.NewReplacer(`"get"`, `"scan"`, `"row"`, `"prefix"`).Replace(demoGet)} {
		q.SQL = text
		r, err := e.Read(t.Context(), q)
		if err != nil || !r.Ok || len(r.Results) != 1 || len(r.Results[0].Data) == 0 || r.Results[0].Data[0]["row_key"] != "YWJj" {
			t.Fatalf("fixture read failed: %v %s", err, r.GetError())
		}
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
