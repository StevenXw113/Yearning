package audit

import (
	"Yearning-go/src/model"
	"context"
	"engine/api"
	"engine/governance"
	"errors"
	"strings"
	"testing"
)

type oscRPC func(context.Context, *api.OSCRequest) (*api.OSCReply, error)

func (f oscRPC) OSC(ctx context.Context, req *api.OSCRequest) (*api.OSCReply, error) {
	return f(ctx, req)
}

func TestOSCConfirmationRejectsUnboundOrIncompleteProof(t *testing.T) {
	order := &model.CoreSqlOrder{WorkId: "id", SourceId: "source", DataBase: "schema", SQL: "ALTER TABLE t ADD c int", SQLRevision: 3}
	valid := api.OSCReply{Ok: true, JobID: order.WorkId, State: "succeeded", Owner: "owner", Epoch: 1, OrderDigest: api.OSCOrderDigest(order.WorkId, order.SourceId, order.DataBase, order.SQL, order.SQLRevision), Evidence: `{"committed":true,"target_hash":"` + strings.Repeat("ab", 32) + `","old_hash":"` + strings.Repeat("cd", 32) + `"}`}
	for name, change := range map[string]func(*api.OSCReply){
		"missing digest": func(r *api.OSCReply) { r.OrderDigest = "" },
		"different revision": func(r *api.OSCReply) {
			r.OrderDigest = api.OSCOrderDigest(order.WorkId, order.SourceId, order.DataBase, order.SQL, 4)
		},
		"missing hashes": func(r *api.OSCReply) { r.Evidence = `{"committed":true}` },
		"null hashes":    func(r *api.OSCReply) { r.Evidence = `{"committed":true,"target_hash":null,"old_hash":null}` },
		"missing owner":  func(r *api.OSCReply) { r.Owner = "" },
		"missing epoch":  func(r *api.OSCReply) { r.Epoch = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			rep := valid
			change(&rep)
			if persistOSCConfirmation(order, "test", &rep) == nil {
				t.Fatal("incomplete proof reached metadata transaction")
			}
		})
	}
}

func TestRemoteOSCCommitsEvidenceBeforeDispatchAndBlocksReplay(t *testing.T) {
	store := executionHarness(t, 0, nil)
	calls := 0
	job := &remoteOSCJob{
		request: &api.OSCRequest{Version: api.DataSourceContractVersion, JobID: store.order.WorkId, Execution: &api.ExecRequest{RuleSet: &api.AuditRole{}}},
		client: oscRPC(func(ctx context.Context, req *api.OSCRequest) (*api.OSCReply, error) {
			if req.Operation == "start" {
				calls++
			}
			if (req.Operation != "start" && req.Operation != "status") || len(store.records) != 1 || store.records[0].AttemptState != "unknown" {
				t.Fatal("OSC reached the engine without committed unknown evidence")
			}
			if _, ok := ctx.Deadline(); !ok {
				t.Fatal("OSC transport has no deadline")
			}
			return nil, errors.New("transport lost after dispatch")
		}),
	}
	if err := runRemoteOSC(&store.order, "tester", job, &store.rule); err == nil {
		t.Fatal("uncertain dispatch reported success")
	}
	if err := runRemoteOSC(&store.order, "tester", job, &store.rule); err == nil || calls != 1 {
		t.Fatal("uncertain OSC was replayed")
	}
}

func TestRemoteOSCStatusDoesNotTransmitCredentials(t *testing.T) {
	job := &remoteOSCJob{
		request: &api.OSCRequest{Version: 1, JobID: "fixture", Options: "private options", Execution: &api.ExecRequest{Source: &api.DataSource{Password: "private"}}},
		client: oscRPC(func(_ context.Context, req *api.OSCRequest) (*api.OSCReply, error) {
			if req.Execution != nil || req.Options != "" || req.JobID != "fixture" {
				t.Fatal("status/cancel transmitted execution credentials")
			}
			return &api.OSCReply{Ok: true, State: "unknown"}, nil
		}),
	}
	for _, operation := range []string{"status", "cancel"} {
		if _, err := job.call(operation); err != nil {
			t.Fatal(err)
		}
	}
	if job.request.Execution == nil {
		t.Fatal("status mutated the job's original request")
	}
}

func TestRemoteOSCShutdownPreservesEvidenceWithoutRemoteCancel(t *testing.T) {
	store := executionHarness(t, 0, nil)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	previous := orders
	orders = newRuntime(ctx, governance.Defaults())
	t.Cleanup(func() { orders = previous })
	job := &remoteOSCJob{request: &api.OSCRequest{JobID: store.order.WorkId, Execution: &api.ExecRequest{RuleSet: &api.AuditRole{}}}, client: oscRPC(func(ctx context.Context, r *api.OSCRequest) (*api.OSCReply, error) {
		if r.Operation != "start" {
			t.Fatalf("unexpected operation %s", r.Operation)
		}
		stop()
		return &api.OSCReply{Ok: true, State: "running"}, nil
	})}
	err := runRemoteOSC(&store.order, "tester", job, &store.rule)
	if !errors.Is(err, context.Canceled) || len(store.records) != 1 || store.records[0].AttemptState != "unknown" {
		t.Fatalf("lost evidence on shutdown: %v", err)
	}
}
