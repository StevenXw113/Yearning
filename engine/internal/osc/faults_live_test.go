package osc

import (
	"bufio"
	"context"
	"encoding/json"
	"engine/api"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Packet-aware fault proxy changes transport only, never database outcomes.
type wireProxy struct {
	listener    net.Listener
	address     string
	mu          sync.Mutex
	blocked     bool
	connections map[net.Conn]bool
	dropRename  atomic.Bool
	dropped     atomic.Bool
}

func newWireProxy(t *testing.T, address string) *wireProxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &wireProxy{listener: l, address: address, connections: map[net.Conn]bool{}}
	go func() {
		for {
			down, err := l.Accept()
			if err != nil {
				return
			}
			p.mu.Lock()
			blocked := p.blocked
			p.mu.Unlock()
			if blocked {
				down.Close()
				continue
			}
			up, err := net.DialTimeout("tcp", address, 2*time.Second)
			if err != nil {
				down.Close()
				continue
			}
			p.mu.Lock()
			if p.blocked {
				p.mu.Unlock()
				down.Close()
				up.Close()
				continue
			}
			p.connections[down] = true
			p.connections[up] = true
			p.mu.Unlock()
			var pending atomic.Bool
			copyPackets := func(dst, src net.Conn, requests bool) {
				defer func() {
					down.Close()
					up.Close()
					p.mu.Lock()
					delete(p.connections, down)
					delete(p.connections, up)
					p.mu.Unlock()
				}()
				for {
					var head [4]byte
					if _, err := io.ReadFull(src, head[:]); err != nil {
						return
					}
					n := int(head[0]) | int(head[1])<<8 | int(head[2])<<16
					data := make([]byte, n)
					if _, err := io.ReadFull(src, data); err != nil {
						return
					}
					if requests && n > 1 && data[0] == 3 && strings.HasPrefix(strings.ToLower(string(data[1:])), "rename /* gh-ost */ table") {
						pending.Store(true)
					}
					if !requests && pending.Swap(false) && n > 0 && data[0] == 0 && p.dropRename.CompareAndSwap(true, false) {
						p.dropped.Store(true)
						return
					}
					if _, err := dst.Write(append(head[:], data...)); err != nil {
						return
					}
				}
			}
			go copyPackets(up, down, true)
			go copyPackets(down, up, false)
		}
	}()
	t.Cleanup(func() { l.Close(); p.partition(true) })
	return p
}
func (p *wireProxy) partition(block bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.blocked = block
	if block {
		for c := range p.connections {
			c.Close()
		}
	}
}
func proxyRequest(req *api.OSCRequest, p *wireProxy) {
	host, port, _ := net.SplitHostPort(p.listener.Addr().String())
	n, _ := strconv.Atoi(port)
	req.Execution.Source.Ip = host
	req.Execution.Source.Port = int32(n)
}
func awaitArtifact(t *testing.T, j *journal, id string) {
	t.Helper()
	name := "_yosc_" + digest([]byte(id))[:32] + "_gho"
	until := time.Now().Add(35 * time.Second)
	for time.Now().Before(until) {
		var n int
		if j.db.QueryRow(`SELECT count(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name=?`, name).Scan(&n) == nil && n == 1 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("copy phase not reached")
}
func assertUnknownOriginal(t *testing.T, j *journal, req *api.OSCRequest) {
	t.Helper()
	row, err := j.get(context.Background(), req.JobID)
	if err != nil || row.State != "unknown" || row.Target == "" {
		t.Fatal("ambiguous task lost reservation or outcome")
	}
	var count int
	if err = j.db.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='fixture' AND column_name='added'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("cancelled copy changed target schema")
	}
	var sum int
	if err = j.db.QueryRow(`SELECT sum(value) FROM fixture`).Scan(&sum); err != nil || sum != 33 {
		t.Fatal("original data changed")
	}
}
func expireTask(t *testing.T, j *journal, id string) {
	t.Helper()
	if _, err := j.db.Exec("UPDATE osc_tasks SET lease_until=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE job_id=?", id); err != nil {
		t.Fatal(err)
	}
}

func TestOSCNetworkPartitionsLive(t *testing.T) {
	for _, side := range []string{"source", "journal"} {
		t.Run(side, func(t *testing.T) {
			j, req, dsn := liveJournal(t)
			cfg, _ := mysql.ParseDSN(dsn)
			p := newWireProxy(t, cfg.Addr)
			req.Options += " --max-load=Threads_running=0"
			control := j
			if side == "source" {
				proxyRequest(req, p)
			} else {
				cfg.Addr = p.listener.Addr().String()
				var err error
				control, err = openJournal(context.Background(), cfg.FormatDSN(), strings.Repeat("ab", 32))
				if err != nil {
					t.Fatal(err)
				}
			}
			m := liveManager(t, control, "partitioned")
			if rep := m.Handle(context.Background(), req); !rep.Ok {
				t.Fatal(rep.Error)
			}
			awaitArtifact(t, j, req.JobID)
			p.partition(true)
			awaitLocal(t, m, req.JobID)
			other := liveManager(t, j, "observer")
			if rep := other.Handle(context.Background(), &api.OSCRequest{Version: 1, JobID: req.JobID, Operation: "cancel"}); !rep.Ok || !rep.CancelRequested {
				t.Fatal("partition lost durable cancel")
			}
			expireTask(t, j, req.JobID)
			other.reconcile(context.Background())
			assertUnknownOriginal(t, j, req)
			p.partition(false)
			expireTask(t, j, req.JobID)
			other.reconcile(context.Background())
			assertUnknownOriginal(t, j, req)
			if rep := other.Handle(context.Background(), req); rep.Ok {
				t.Fatal("partition allowed replay")
			}
		})
	}
}

func TestOSCCutoverAcknowledgementLostLive(t *testing.T) {
	j, req, dsn := liveJournal(t)
	cfg, _ := mysql.ParseDSN(dsn)
	p := newWireProxy(t, cfg.Addr)
	p.dropRename.Store(true)
	proxyRequest(req, p)
	m := liveManager(t, j, "lost-ack")
	if rep := m.Handle(context.Background(), req); !rep.Ok {
		t.Fatal(rep.Error)
	}
	awaitLocal(t, m, req.JobID)
	if !p.dropped.Load() {
		t.Fatal("did not lose a real cutover OK packet")
	}
	row, err := j.get(context.Background(), req.JobID)
	if err != nil || row.State != "succeeded" {
		t.Fatalf("committed cutover lost: state=%v err=%v", row.State, err)
	}
}

func TestOSCCrossInstanceCancelLive(t *testing.T) {
	j, req, _ := liveJournal(t)
	req.Options += " --max-load=Threads_running=0"
	m := liveManager(t, j, "executor")
	other := liveManager(t, j, "router")
	if rep := m.Handle(context.Background(), req); !rep.Ok {
		t.Fatal(rep.Error)
	}
	awaitArtifact(t, j, req.JobID)
	if rep := other.Handle(context.Background(), &api.OSCRequest{Version: 1, JobID: req.JobID, Operation: "cancel"}); !rep.Ok || !rep.CancelRequested {
		t.Fatal("cancel was not persisted")
	}
	awaitLocal(t, m, req.JobID)
	assertUnknownOriginal(t, j, req)
}

func TestOSCDispatchResponseLostLive(t *testing.T) {
	j, req, _ := liveJournal(t)
	m := liveManager(t, j, "worker")
	other := liveManager(t, j, "router")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in api.OSCRequest
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			t.Error("bad request")
			return
		}
		rep := m.Handle(r.Context(), &in)
		if !rep.Ok {
			t.Error(rep.Error)
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
	}))
	defer srv.Close()
	reader, writer := io.Pipe()
	go func() { _ = json.NewEncoder(writer).Encode(req); writer.Close() }()
	if rep, err := http.Post(srv.URL, "application/json", reader); err == nil {
		rep.Body.Close()
		t.Fatal("dispatch reply was not lost")
	}
	awaitLocal(t, m, req.JobID)
	rep := other.Handle(context.Background(), &api.OSCRequest{Version: 1, JobID: req.JobID, Operation: "status"})
	if !rep.Ok || rep.State != "succeeded" {
		t.Fatal("other instance could not resolve lost response")
	}
	if rep := other.Handle(context.Background(), req); rep.Ok {
		t.Fatal("lost response permitted double execution")
	}
}

func TestOSCWorkerProcess(t *testing.T) {
	if os.Getenv("PV009_WORKER") != "1" {
		return
	}
	var req api.OSCRequest
	if json.Unmarshal([]byte(os.Getenv("PV009_REQUEST")), &req) != nil {
		t.Fatal("worker request")
	}
	m, err := OpenManager(context.Background(), os.Getenv("PV009_DSN"), strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	if rep := m.Handle(context.Background(), &req); !rep.Ok {
		t.Fatal(rep.Error)
	}
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestOSCProcessExitAndStartupLive(t *testing.T) {
	for _, mode := range []string{"normal", "forced"} {
		t.Run(mode, func(t *testing.T) {
			j, req, dsn := liveJournal(t)
			req.Options += " --max-load=Threads_running=0"
			raw, _ := json.Marshal(req)
			ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOSCWorkerProcess$", "-test.timeout=70s")
			cmd.Env = append(os.Environ(), "PV009_WORKER=1", "PV009_DSN="+dsn, "PV009_REQUEST="+string(raw))
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill() }()
			awaitArtifact(t, j, req.JobID)
			if mode == "normal" {
				_, _ = io.WriteString(stdin, "stop\n")
				if err = cmd.Wait(); err != nil {
					t.Fatal("normal worker shutdown failed")
				}
			} else {
				if err = cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
				_ = cmd.Wait()
			}
			// Lease expiry is injected to keep the process test short; claim timing is
			// separately exercised by the concurrent SQL compare-and-swap test.
			expireTask(t, j, req.JobID)
			restarted, err := OpenManager(context.Background(), dsn, strings.Repeat("ab", 32))
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = restarted.Shutdown(ctx)
			}()
			until := time.Now().Add(12 * time.Second)
			for time.Now().Before(until) {
				row, _ := j.get(context.Background(), req.JobID)
				if row != nil && row.Epoch > 1 {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			assertUnknownOriginal(t, j, req)
			if rep := restarted.Handle(context.Background(), req); rep.Ok {
				t.Fatal("restart redispatched interrupted copy")
			}
		})
	}
}

func TestOSCForcedExitAfterCutoverLive(t *testing.T) {
	j, req, dsn := liveJournal(t)
	if _, err := j.db.Exec(`CREATE TRIGGER lose_result BEFORE INSERT ON osc_task_events FOR EACH ROW BEGIN IF NEW.state='succeeded' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='PV009 result unavailable at exit'; END IF; END`); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(req)
	ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOSCWorkerProcess$", "-test.timeout=60s")
	cmd.Env = append(os.Environ(), "PV009_WORKER=1", "PV009_DSN="+dsn, "PV009_REQUEST="+string(raw))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	committed := "_yosc_" + digest([]byte(req.JobID))[:32] + "_committed"
	until := time.Now().Add(40 * time.Second)
	seen := false
	for time.Now().Before(until) {
		var n int
		if j.db.QueryRow(`SELECT count(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name=?`, committed).Scan(&n) == nil && n == 1 {
			seen = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !seen {
		t.Fatal("atomic cutover did not commit")
	}
	if err = cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if _, err = j.db.Exec("DROP TRIGGER lose_result"); err != nil {
		t.Fatal(err)
	}
	expireTask(t, j, req.JobID)
	restarted, err := OpenManager(context.Background(), dsn, strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = restarted.Shutdown(ctx)
	}()
	until = time.Now().Add(12 * time.Second)
	for time.Now().Before(until) {
		rep := restarted.Handle(context.Background(), &api.OSCRequest{Version: 1, Operation: "status", JobID: req.JobID})
		if rep.Ok && rep.State == "succeeded" && rep.Epoch == 2 && rep.Evidence != "" {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("startup did not recover committed cutover after forced exit")
}
