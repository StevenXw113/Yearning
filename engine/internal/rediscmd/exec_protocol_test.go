package rediscmd

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// Exercise go-redis's actual RESP/EXEC decoder over an in-memory connection.
// The peer is a protocol fixture, not a Redis instance; no ports or DB are used.
func TestExecuteWireReplyInterpretation(t *testing.T) {
	for _, tc := range []struct {
		name, line, reply string
		state             ExecutionState
		affected          int64
		known             bool
		preReply          string
		wantWrites        int32
	}{
		{"committed", "SET k new", "*2\r\n+OK\r\n*1\r\n*3\r\n:1\r\n$3\r\nnew\r\n:-1\r\n", StateSucceeded, 1, true, "", 1},
		{"conditional no-op", "SET k new NX", "*2\r\n$-1\r\n*1\r\n*3\r\n:1\r\n$3\r\nold\r\n:-1\r\n", StateSucceeded, 0, true, "", 1},
		{"watch conflict", "SET k new", "*-1\r\n", StateNotStarted, 0, true, "", 1},
		{"queue rejection", "SET k new", "-EXECABORT Transaction discarded\r\n", StateNotStarted, 0, true, "", 1},
		{"write accepted post failed", "SET k new", "*2\r\n+OK\r\n-ERR post-image value byte limit exceeded\r\n", StatePartial, 0, false, "", 1},
		{"write reply received post reply lost", "SET k new", "*2\r\n+OK\r\n", StateUnknown, 0, false, "", 1},
		{"lost acknowledgement", "SET k new", "", StateUnknown, 0, false, "", 1},
		{"pre-image oversized", "SET k new", "", StateNotStarted, 0, true, "-ERR snapshot serialized value byte limit exceeded\r\n", 0},
		{"pre-image metadata error", "SET k new", "", StateNotStarted, 0, true, "-ERR PTTL unavailable\r\n", 0},
		{"pre-image type rejected", "SET k new", "", StateNotStarted, 0, true, "-ERR user_script: unsupported snapshot type\r\n", 0},
		{"pre-image cardinality rejected", "SET k new", "", StateNotStarted, 0, true, "-ERR user_script: snapshot item limit exceeded\r\n", 0},
		{"pre-image raw bytes rejected", "SET k new", "", StateNotStarted, 0, true, "-ERR user_script: snapshot value byte limit exceeded\r\n", 0},
		{"pre-image total bytes rejected", "SET k new", "", StateNotStarted, 0, true, "-ERR user_script: snapshot total byte limit exceeded\r\n", 0},
		{"pre-image expiry changed", "SET k new", "", StateNotStarted, 0, true, "-ERR user_script: snapshot expiry changed\r\n", 0},
		{"post-image cardinality rejected", "SET k new", "*2\r\n+OK\r\n-ERR user_script: snapshot item limit exceeded\r\n", StatePartial, 0, false, "", 1},
		{"post-image total bytes rejected", "SET k new", "*2\r\n+OK\r\n-ERR user_script: snapshot total byte limit exceeded\r\n", StatePartial, 0, false, "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			var dials atomic.Int32
			var peerErr atomic.Pointer[error]
			var peerDone chan struct{}
			c := redis.NewClient(&redis.Options{
				Protocol: 2, DisableIdentity: true, MaxRetries: -1, ReadTimeout: time.Second, WriteTimeout: time.Second,
				Dialer: func(context.Context, string, string) (net.Conn, error) {
					if dials.Add(1) > 1 {
						return nil, fmt.Errorf("fixture allows one connection")
					}
					local, peer := net.Pipe()
					peerDone = make(chan struct{})
					go func() {
						defer close(peerDone)
						defer peer.Close()
						if err := serveExecutionFixture(peer, tc.reply, tc.preReply, &writes); err != nil {
							peerErr.Store(&err)
						}
					}()
					return local, nil
				},
			})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			out, err := Execute(ctx, c, tc.line)
			_ = c.Close()
			if peerDone != nil {
				<-peerDone
			}
			if failure := peerErr.Load(); failure != nil {
				t.Fatal(*failure)
			}
			if out.State != tc.state || out.AffectedKnown != tc.known || out.Affected != tc.affected || writes.Load() != tc.wantWrites {
				t.Fatalf("wire outcome=%+v err=%v queued writes=%d", out, err, writes.Load())
			}
			if tc.state == StateSucceeded && err != nil {
				t.Fatal(err)
			}
			if tc.state != StateSucceeded && err == nil {
				t.Fatal("missing error")
			}
		})
	}
}

func serveExecutionFixture(peer net.Conn, execReply, preReply string, writes *atomic.Int32) error {
	_ = peer.SetDeadline(time.Now().Add(4 * time.Second))
	reader := bufio.NewReader(peer)
	inMulti := false
	watched := false
	for {
		args, err := readRESPCommand(reader)
		if err == io.EOF || err == io.ErrClosedPipe {
			return nil
		}
		if err != nil {
			return err
		}
		var reply string
		switch strings.ToLower(args[0]) {
		case "hello":
			reply = "-ERR unknown command 'hello'\r\n"
		case "watch":
			watched = true
			reply = "+OK\r\n"
		case "unwatch":
			watched = false
			reply = "+OK\r\n"
		case "pexpiretime":
			if !watched {
				return fmt.Errorf("expiry read before WATCH")
			}
			reply = ":-1\r\n"
		case "multi":
			inMulti = true
			reply = "+OK\r\n"
		case "set":
			if !inMulti {
				return fmt.Errorf("write outside MULTI")
			}
			writes.Add(1)
			reply = "+QUEUED\r\n"
		case "eval":
			if !inMulti {
				if !watched || writes.Load() != 0 || len(args) != 8 || args[2] != "1" || args[3] != "k" || args[4] != "10000" || args[5] != "1048576" || args[6] != "16777216" || args[7] != "-1" {
					return fmt.Errorf("missing pre-image budgets or snapshot after write")
				}
				reply = preReply
				if reply == "" {
					reply = "*4\r\n$6\r\nstring\r\n$3\r\nold\r\n$2\r\n-1\r\n:7\r\n"
				}
			} else {
				if writes.Load() != 1 || len(args) != 7 || args[2] != "1" || args[3] != "k" || args[4] != "10000" || args[5] != "1048576" || args[6] != "16777216" {
					return fmt.Errorf("post-image missing budgets or not queued after write")
				}
				reply = "+QUEUED\r\n"
			}
		case "exec":
			if !inMulti {
				return fmt.Errorf("EXEC without MULTI")
			}
			inMulti = false
			if execReply == "" {
				return nil
			}
			_, err = io.WriteString(peer, execReply)
			return err
		default:
			return fmt.Errorf("unexpected wire command %q", args[0])
		}
		if _, err = io.WriteString(peer, reply); err != nil {
			return err
		}
	}
}

func readRESPCommand(reader *bufio.Reader) ([]string, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("expected RESP array")
	}
	n, err := strconv.Atoi(strings.TrimSpace(line[1:]))
	if err != nil || n < 1 {
		return nil, fmt.Errorf("invalid RESP array")
	}
	args := make([]string, n)
	for i := range args {
		length, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(length, "$") {
			return nil, fmt.Errorf("expected bulk argument")
		}
		size, err := strconv.Atoi(strings.TrimSpace(length[1:]))
		if err != nil || size < 0 {
			return nil, fmt.Errorf("invalid bulk length")
		}
		data := make([]byte, size+2)
		if _, err = io.ReadFull(reader, data); err != nil {
			return nil, err
		}
		args[i] = string(data[:size])
	}
	return args, nil
}
