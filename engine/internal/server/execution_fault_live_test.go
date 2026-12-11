package server

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"engine/api"
	"engine/mongoconn"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Only explicit, isolated plaintext endpoints are eligible for fault injection.
type executionFaultTarget struct {
	Source   *api.DataSource
	Database string
}

// Read complete protocol messages so a lost acknowledgement is injected only
// after the real server replied, rather than guessing whether the write ran.
func faultFrame(conn net.Conn, mongo bool) ([]byte, error) {
	size := 4
	if mongo {
		size = 16
	}
	header := make([]byte, size)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil, err
	}
	n := int(header[0]) | int(header[1])<<8 | int(header[2])<<16
	if mongo {
		n = int(binary.LittleEndian.Uint32(header)) - 16
	}
	if n < 0 || n > 16<<20 {
		return nil, fmt.Errorf("fault frame exceeds budget")
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(conn, body); err != nil {
		return nil, err
	}
	return append(header, body...), nil
}

func executionLossProxy(t *testing.T, target, command, collection string, transactional, stall bool) (string, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	host, _, err := net.SplitHostPort(target)
	if err != nil || (host != "127.0.0.1" && host != "::1") {
		t.Fatal("fault proxy requires a literal loopback test endpoint")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mongo := collection != ""
	writes, acks := new(atomic.Int32), new(atomic.Int32)
	var active sync.Map
	var workers sync.WaitGroup
	t.Cleanup(func() {
		listener.Close()
		active.Range(func(key, value any) bool { key.(net.Conn).Close(); return true })
		workers.Wait()
	})
	workers.Add(1)
	go func() {
		defer workers.Done()
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			active.Store(client, true)
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer active.Delete(client)
				defer client.Close()
				server, err := net.DialTimeout("tcp", target, 3*time.Second)
				if err != nil {
					return
				}
				defer server.Close()
				_ = server.SetDeadline(time.Now().Add(30 * time.Second))
				var pending atomic.Int32
				var sent atomic.Bool
				done := make(chan struct{})
				go func() {
					defer close(done)
					defer server.Close()
					for {
						frame, err := faultFrame(client, mongo)
						if err != nil {
							return
						}
						if mongo && len(frame) > 21 && binary.LittleEndian.Uint32(frame[12:16]) == 2013 && frame[20] == 0 {
							doc := bson.Raw(frame[21:])
							if value, ok := doc.Lookup("update").StringValueOK(); ok && value == collection {
								writes.Add(1)
								pending.Store(int32(binary.LittleEndian.Uint32(frame[4:8])))
							}
						} else if !mongo && len(frame) > 5 && frame[4] == 3 {
							query := strings.TrimSpace(string(frame[5:]))
							if query == command {
								writes.Add(1)
								sent.Store(true)
								if !transactional {
									pending.Store(1)
								}
							}
							if transactional && sent.Load() && strings.EqualFold(query, "COMMIT") {
								pending.Store(1)
							}
						}
						if _, err := server.Write(frame); err != nil {
							return
						}
					}
				}()
				defer func() { client.Close(); server.Close(); <-done }()
				for {
					frame, err := faultFrame(server, mongo)
					if err != nil {
						return
					}
					match := pending.Load() != 0
					if mongo {
						match = match && pending.Load() == int32(binary.LittleEndian.Uint32(frame[8:12]))
					}
					if match {
						if !mongo && (len(frame) < 5 || frame[4] != 0) {
							return
						}
						acks.Add(1)
						if stall {
							_, _ = io.Copy(io.Discard, client)
						}
						return
					}
					if _, err := client.Write(frame); err != nil {
						return
					}
				}
			}()
		}
	}()
	return listener.Addr().String(), writes, acks
}

func TestExecutionAcknowledgementFaultsLive(t *testing.T) {
	path := os.Getenv("YEARNING_EXECUTION_FAULT_TARGETS")
	if path == "" {
		t.Skip("set YEARNING_EXECUTION_FAULT_TARGETS to protected isolated source configuration")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("read protected fault configuration")
	}
	var targets []executionFaultTarget
	if json.Unmarshal(raw, &targets) != nil || len(targets) == 0 {
		t.Fatal("invalid fault targets")
	}
	for _, target := range targets {
		t.Run(target.Source.Kind, func(t *testing.T) {
			if target.Source.Ca != "" || target.Source.Cert != "" || target.Source.Key != "" {
				t.Fatal("fault test requires isolated plaintext endpoint")
			}
			name := fmt.Sprintf("fault_%d", time.Now().UnixNano())
			req := &api.ExecRequest{Source: target.Source, RuleSet: &api.AuditRole{}, DBAApproval: &api.DBAApproval{Approved: true, Approver: "fault_test_dba", Reason: "isolated fault verification"}, Order: &api.Order{WorkId: name, SourceId: target.Source.SourceID, DataBase: target.Database, Type: 1}}
			var backend string
			var read func() int
			switch target.Source.Kind {
			case "mysql", "doris":
				cfg, err := mysqlConfig(target.Source, target.Database)
				if err != nil {
					t.Fatal("invalid SQL source")
				}
				db, err := sql.Open("mysql", cfg.FormatDSN())
				if err != nil {
					t.Fatal("open fixture SQL")
				}
				t.Cleanup(func() { db.Close() })
				create := "CREATE TABLE " + name + "(id INT PRIMARY KEY,v INT NOT NULL)"
				if target.Source.Kind == "doris" {
					create = "CREATE TABLE " + name + "(id INT,v INT) DUPLICATE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 1 PROPERTIES(\"replication_num\"=\"1\")"
				}
				if _, err := db.Exec(create); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if _, err := db.Exec("DROP TABLE " + name); err != nil {
						t.Error(err)
					}
				})
				req.Order.Sql = "INSERT INTO " + name + " (id,v) VALUES(1,1)"
				backend = cfg.Addr
				read = func() int {
					var n int
					if err := db.QueryRow("SELECT count(*) FROM " + name).Scan(&n); err != nil {
						t.Fatal(err)
					}
					return n
				}
			case "mongodb":
				client, err := connectMongo(t.Context(), target.Source)
				if err != nil {
					t.Fatal("connect fixture MongoDB")
				}
				t.Cleanup(func() { _ = mongoconn.Close(context.Background(), client) })
				coll := client.Database(target.Database).Collection(name)
				if _, err := coll.InsertOne(t.Context(), bson.D{{Key: "_id", Value: 1}, {Key: "v", Value: 0}}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := coll.Drop(context.Background()); err != nil {
						t.Error(err)
					}
				})
				req.Order.Sql = fmt.Sprintf(`{"update":%q,"updates":[{"q":{"_id":1},"u":{"$inc":{"v":1}},"multi":false}]}`, name)
				mongoConfig := target.Source.Connection.MongoDB
				uri, err := mongoconn.URI(mongoconn.Config{Address: mongoConfig.Address, Port: mongoConfig.Port})
				if err != nil {
					t.Fatal("invalid MongoDB fixture address")
				}
				endpoint, err := url.Parse(uri)
				if err != nil {
					t.Fatal("invalid MongoDB fixture endpoint")
				}
				backend = endpoint.Host
				read = func() int {
					var row struct {
						V int `bson:"v"`
					}
					if err := coll.FindOne(t.Context(), bson.D{{Key: "_id", Value: 1}}).Decode(&row); err != nil {
						t.Fatal(err)
					}
					return row.V
				}
			default:
				t.Fatal("unsupported fault target")
			}
			baseline := read()
			for _, stall := range []bool{false, true} {
				label := "lost_ack"
				if stall {
					label = "partition_after_commit"
				}
				t.Run(label, func(t *testing.T) {
					request := *req
					source := *req.Source
					request.Source = &source
					mongoCollection := ""
					if source.Kind == "mongodb" {
						mongoCollection = name
					}
					transactional := source.Kind == "mysql"
					request.RuleSet = &api.AuditRole{DmlTransaction: transactional}
					address, writes, acks := executionLossProxy(t, backend, req.Order.Sql, mongoCollection, transactional, stall)
					host, port, _ := net.SplitHostPort(address)
					n, _ := strconv.Atoi(port)
					if source.Kind == "mongodb" {
						connection := *source.Connection
						config := *connection.MongoDB
						config.Address = address
						connection.MongoDB = &config
						source.Connection = &connection
					} else {
						source.Ip = host
						source.Port = int32(n)
					}
					// A different row per SQL operation proves no duplicate dispatch or replay.
					if source.Kind != "mongodb" {
						// Each subtest owns its row; reset only this isolated fixture.
						cfg, _ := mysqlConfig(req.Source, target.Database)
						db, _ := sql.Open("mysql", cfg.FormatDSN())
						defer db.Close()
						if _, err := db.Exec("DELETE FROM " + name + " WHERE id=1"); err != nil {
							t.Fatal(err)
						}
						baseline = 0
					}
					ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
					defer cancel()
					reply, err := NewEngine().Exec(ctx, &request)
					if err != nil || reply == nil || reply.Ok || reply.ExecutionState != "unknown" || reply.AffectedKnown {
						if reply == nil {
							t.Fatalf("missing execution outcome: %v", err)
						}
						t.Fatalf("lost acknowledgement state=%s ok=%t known=%t err=%v message=%s", reply.ExecutionState, reply.Ok, reply.AffectedKnown, err, reply.Error)
					}
					value := read()
					if value != baseline+1 || writes.Load() != 1 || acks.Load() != 1 {
						t.Fatalf("value=%d expected=%d dispatches=%d real_acks=%d", value, baseline+1, writes.Load(), acks.Load())
					}
					baseline = value
				})
			}
		})
	}
}
