package server

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"engine/api"
	mutation "engine/internal/hbasechange"
	wire "engine/internal/hbasethrift"
	"github.com/apache/thrift/lib/go/thrift"
)

// The gateway consumes the mutation but drops the connection before returning
// the receipt. The engine cannot infer whether the server committed it.
type lostReceipt struct {
	mutation.Changes
	conn    net.Conn
	writes  *atomic.Int32
	cluster *atomic.Int32
}

func (s lostReceipt) GetClusterId(context.Context) (string, error) {
	if s.cluster.Load() != 0 {
		return "changed", nil
	}
	return "original", nil
}
func (s lostReceipt) Put(_ context.Context, _ []byte, _ *mutation.TPut) error {
	s.writes.Add(1)
	return s.conn.Close()
}

func TestHBaseLostReceiptAndTargetDrift(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var writes, cluster atomic.Int32
	wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				p := thrift.NewTBinaryProtocolConf(thrift.NewStreamTransportRW(conn), nil)
				processor := mutation.NewChangesProcessor(lostReceipt{conn: conn, writes: &writes, cluster: &cluster})
				for key, fn := range wire.NewGatewayProcessor(demoHBase{t: t}).ProcessorMap() {
					processor.AddToProcessorMap(key, fn)
				}
				for {
					ok, err := processor.Process(t.Context(), p, p)
					if !ok || err != nil {
						return
					}
				}
			})
		}
	})
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	t.Setenv("ENGINE_HBASE_TEST_ENABLED", "true")
	t.Setenv("ENGINE_HBASE_DML_GATEWAY", ln.Addr().String())
	t.Setenv("ENGINE_HBASE_DDL_GATEWAY", "")
	e := NewEngine()
	src := demoSource("127.0.0.1", ln.Addr().(*net.TCPAddr).Port)
	src.Connection.HBase.Access = "dml"
	const command = `{"op":"put","table":"events","family":"cf","row":{"encoding":"utf8","value":"r"},"qualifier":{"encoding":"utf8","value":"q"},"timestamp":123,"value":{"encoding":"utf8","value":"synthetic"}}`
	rules := &api.AuditRole{HBaseRules: api.HBaseRules{AllowPut: true, AllowedTables: "events", AllowedFamilies: "cf"}}
	review, err := e.Check(t.Context(), &api.CheckRequest{Source: src, Sql: command, Schema: "demo", RuleSet: rules, Mode: "write"})
	if err != nil || !review.Ok || len(review.Records) != 2 || !review.Records[1].RequiresDBAApproval {
		t.Fatalf("missing approval requirement: %v %v", review, err)
	}
	order := &api.Order{Sql: command, WorkId: "test", SourceId: "test", DataBase: "demo", Type: 1, Username: "writer"}
	req := &api.ExecRequest{Source: src, Order: order, RuleSet: rules, Authorization: &api.ExecutionAuthorization{Digest: api.ApprovalDigest(order, src, rules), ObjectsHash: api.HBaseReviewHash(review.Records), ApprovedBy: "reviewer", ApprovedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Hour)}}
	check := func(expected string, n int32) {
		t.Helper()
		reply, err := e.Exec(t.Context(), req)
		if err != nil || reply.Ok || reply.ExecutionState != expected || writes.Load() != n || reply.AffectedKnown != (n == 0) {
			t.Fatalf("unexpected execution %v %v writes=%d", reply, err, writes.Load())
		}
	}
	check("not_started", 0)
	req.DBAApproval = &api.DBAApproval{Approved: true, Approver: "dba", Reason: "test"}
	cluster.Store(1)
	check("not_started", 0)
	cluster.Store(0)
	check("unknown", 1)
}
