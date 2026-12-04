package rediscmd

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// Execute a real transaction, consume its actual acknowledgement at the proxy,
// and disconnect the application before it receives that acknowledgement.
func TestRedisLostAcknowledgementLive(t *testing.T) {
	addr := os.Getenv("YEARNING_REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("set YEARNING_REDIS_TEST_ADDR for real lost-acknowledgement verification")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || (host != "127.0.0.1" && host != "::1") {
		t.Fatal("fault test requires literal loopback Redis endpoint")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	password := os.Getenv("YEARNING_REDIS_TEST_PASSWORD")
	admin := redis.NewClient(&redis.Options{Addr: addr, Password: password, MaxRetries: -1})
	t.Cleanup(func() { _ = admin.Close() })
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	key := "yearning:redis-lost-ack-test:" + hex.EncodeToString(nonce[:])
	if err := admin.Set(ctx, key, 0, 0).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			t.Logf("retained lost-ack fixture key=%s", key)
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := admin.Del(cleanup, key).Err(); err != nil {
			t.Error(err)
		}
	})
	var writes, commits atomic.Int32
	client := redis.NewClient(&redis.Options{Addr: addr, Password: password, Protocol: 2,
		DisableIdentity: true, MaxRetries: -1, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second,
		Dialer: func(ctx context.Context, network, address string) (net.Conn, error) {
			backend, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			_ = backend.SetDeadline(time.Now().Add(10 * time.Second))
			local, peer := net.Pipe()
			go func() {
				defer peer.Close()
				defer backend.Close()
				requests, replies := bufio.NewReader(peer), bufio.NewReader(backend)
				for {
					args, err := readRESPCommand(requests)
					if err != nil {
						return
					}
					var command bytes.Buffer
					fmt.Fprintf(&command, "*%d\r\n", len(args))
					for _, arg := range args {
						fmt.Fprintf(&command, "$%d\r\n%s\r\n", len(arg), arg)
					}
					if strings.EqualFold(args[0], "INCR") {
						writes.Add(1)
					}
					if _, err := backend.Write(command.Bytes()); err != nil {
						return
					}
					reply, err := readLiveRESP2(replies, 0)
					if err != nil {
						return
					}
					if strings.EqualFold(args[0], "EXEC") {
						if bytes.HasPrefix(reply, []byte("*2\r\n:1\r\n")) {
							commits.Add(1)
						}
						return // Discard the real reply, producing a transport failure.
					}
					if _, err := peer.Write(reply); err != nil {
						return
					}
				}
			}()
			return local, nil
		},
	})
	defer client.Close()
	out, err := Execute(ctx, client, "INCR "+key)
	if err == nil || out.State != StateUnknown || out.AffectedKnown || out.RecoveryPlan == "" || !strings.Contains(out.Warning, "do not retry") {
		t.Fatalf("lost real EXEC acknowledgement must be unknown: state=%s known=%t err=%v", out.State, out.AffectedKnown, err)
	}
	var plan RecoveryPlan
	if err := json.Unmarshal([]byte(out.RecoveryPlan), &plan); err != nil || !plan.RequiresManualApproval || len(plan.Pre) != 1 || len(plan.Post) != 0 {
		t.Fatal("unknown outcome lost the manual pre-image candidate")
	}
	if value, err := admin.Get(ctx, key).Int64(); err != nil || value != 1 || writes.Load() != 1 || commits.Load() != 1 {
		t.Fatalf("real value=%d writes=%d commits=%d err=%v; lost acknowledgement must not replay", value, writes.Load(), commits.Load(), err)
	}
}

func readLiveRESP2(reader *bufio.Reader, depth int) ([]byte, error) {
	if depth > 16 {
		return nil, fmt.Errorf("fault proxy reply nesting exceeded")
	}
	line, err := reader.ReadString('\n')
	if err != nil || len(line) < 3 {
		return nil, io.ErrUnexpectedEOF
	}
	result := []byte(line)
	switch line[0] {
	case '+', '-', ':':
		return result, nil
	case '$', '*':
		n, err := strconv.Atoi(strings.TrimSpace(line[1:]))
		if err != nil || n < -1 || n > 1<<20 {
			return nil, fmt.Errorf("fault proxy invalid reply size")
		}
		if n == -1 {
			return result, nil
		}
		if line[0] == '$' {
			data := make([]byte, n+2)
			_, err := io.ReadFull(reader, data)
			return append(result, data...), err
		}
		for range n {
			child, err := readLiveRESP2(reader, depth+1)
			if err != nil {
				return nil, err
			}
			result = append(result, child...)
			if len(result) > 4<<20 {
				return nil, fmt.Errorf("fault proxy reply byte budget exceeded")
			}
		}
		return result, nil
	default:
		return nil, fmt.Errorf("fault proxy requires RESP2")
	}
}
