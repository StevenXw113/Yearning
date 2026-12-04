package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"engine/api"
	"engine/mongoconn"
	"engine/mongodb"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// TestMongoLiveIntegration is opt-in. Credentials stay in process environment;
// writes require a separate flag and only touch a fresh random test database.
func TestMongoLiveIntegration(t *testing.T) {
	address := os.Getenv("YEARNING_MONGO_TEST_ADDRESS")
	if address == "" {
		t.Skip("set YEARNING_MONGO_TEST_ADDRESS to run against a real MongoDB")
	}
	authDB := os.Getenv("YEARNING_MONGO_TEST_AUTH_DB")
	if authDB == "" {
		authDB = "admin"
	}
	source := &api.DataSource{
		SourceID: "mongo-live-test", Kind: "mongodb",
		Username:   os.Getenv("YEARNING_MONGO_TEST_USERNAME"),
		Password:   os.Getenv("YEARNING_MONGO_TEST_PASSWORD"),
		Connection: &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: address, AuthDB: authDB}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	client, err := connectMongo(ctx, source)
	if err != nil {
		t.Fatalf("real MongoDB connection failed before any fixture or write: %v", err)
	}
	t.Cleanup(func() { _ = mongoconn.Close(context.Background(), client) })
	var build struct {
		Version string `bson:"version"`
	}
	if err := client.Database("admin").RunCommand(ctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&build); err != nil {
		t.Fatalf("read server version: %v", err)
	}
	t.Logf("real MongoDB connected; server version=%s", build.Version)
	if os.Getenv("YEARNING_MONGO_TEST_WRITES") != "1" {
		t.Log("connection-only run; set YEARNING_MONGO_TEST_WRITES=1 for isolated writes")
		return
	}

	database := "yearning_it_" + bson.NewObjectID().Hex()
	db := client.Database(database)
	// Claim a new namespace without ever dropping a pre-existing collection.
	names, err := db.ListCollectionNames(ctx, bson.D{})
	if err != nil || len(names) != 0 {
		t.Fatalf("cannot establish empty isolated test database: %v", err)
	}
	if err := db.CreateCollection(ctx, "__yearning_test_owner"); err != nil {
		t.Fatalf("claim isolated database: %v", err)
	}
	t.Logf("isolated fixture database=%s", database)
	t.Cleanup(func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			t.Log("retained isolated test fixture")
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if !strings.HasPrefix(database, "yearning_it_") || len(database) != len("yearning_it_")+24 {
			t.Error("refused cleanup: invalid isolated database identity")
			return
		}
		if err := db.Drop(cleanup); err != nil {
			t.Errorf("cleanup failed for isolated database %s: %v", database, err)
			return
		}
		t.Logf("cleaned isolated database=%s", database)
	})
	e := NewEngine()
	rules := func(limit int32) *api.AuditRole {
		return &api.AuditRole{MongoRules: api.MongoRules{MongoMaxAffectRows: limit}}
	}
	executeWithApproval := func(t *testing.T, command bson.D, policy *api.AuditRole, approval *api.DBAApproval) *api.ExecReply {
		t.Helper()
		encoded, err := bson.MarshalExtJSON(command, true, false)
		if err != nil {
			t.Fatal(err)
		}
		reply, err := e.Exec(ctx, &api.ExecRequest{Source: source, RuleSet: policy, DBAApproval: approval, Order: &api.Order{Sql: string(encoded), DataBase: database, SourceId: source.SourceID, WorkId: "mongo-live-test"}})
		if err != nil || reply == nil {
			t.Fatalf("engine transport error: %v", err)
		}
		return reply
	}
	execute := func(t *testing.T, command bson.D, policy *api.AuditRole) *api.ExecReply {
		t.Helper()
		return executeWithApproval(t, command, policy, nil)
	}
	fixtureApproval := &api.DBAApproval{Approved: true, Approver: "integration-test", Reason: "isolated disposable fixture only"}
	confirmed := func(t *testing.T, reply *api.ExecReply, affected uint64) {
		t.Helper()
		if !reply.Ok || reply.ExecutionState != "succeeded" || !reply.AffectedKnown || reply.Affected != affected || reply.AffectUnit != "document" {
			t.Fatalf("unexpected result: ok=%t state=%s known=%t affected=%d error=%s", reply.Ok, reply.ExecutionState, reply.AffectedKnown, reply.Affected, reply.Error)
		}
	}
	recover := func(t *testing.T, reply *api.ExecReply) {
		t.Helper()
		var plan struct {
			Mode     string   `json:"mode"`
			Database string   `json:"database"`
			Commands []string `json:"commands"`
		}
		if json.Unmarshal([]byte(reply.RecoveryPlan), &plan) != nil || plan.Mode != "manual_review" || plan.Database != database || len(plan.Commands) == 0 {
			t.Fatal("missing or invalid manual recovery candidate")
		}
		// Explicit fixture verification only: each candidate re-enters Engine.Exec.
		for _, text := range plan.Commands {
			command, err := mongodb.ParseCommand(text)
			if err != nil {
				t.Fatal(err)
			}
			policy := rules(0)
			policy.MongoForbidImmutableId = true
			restored := execute(t, command, policy)
			if !restored.Ok {
				t.Fatalf("isolated fixture recovery failed: %s", restored.Error)
			}
		}
	}
	update := func(collection string, filter bson.D, value bson.D, multi bool) bson.D {
		return bson.D{{Key: "update", Value: collection}, {Key: "updates", Value: bson.A{bson.D{{Key: "q", Value: filter}, {Key: "u", Value: bson.D{{Key: "$set", Value: value}}}, {Key: "multi", Value: multi}}}}}
	}
	count := func(t *testing.T, collection string, filter bson.D, want int64) {
		t.Helper()
		got, err := db.Collection(collection).CountDocuments(ctx, filter)
		if err != nil || got != want {
			t.Fatalf("%s count=%d want=%d: %v", collection, got, want, err)
		}
	}

	t.Run("HTTPAuthenticationAndRuleLevels", func(t *testing.T) {
		if _, err := db.Collection("http_policy").InsertMany(ctx, []any{bson.D{{Key: "_id", Value: 1}, {Key: "fixture", Value: true}, {Key: "v", Value: 0}}, bson.D{{Key: "_id", Value: 2}, {Key: "fixture", Value: true}, {Key: "v", Value: 0}}}); err != nil {
			t.Fatal(err)
		}
		token := bson.NewObjectID().Hex()
		base, stop := startHTTPTest(t, token)
		defer stop()
		cli := &http.Client{Timeout: 30 * time.Second}
		command := `{"update":"http_policy","updates":[{"q":{"fixture":true},"u":{"$set":{"v":9}},"multi":true}]}`
		request := &api.ExecRequest{Source: source, RuleSet: rules(0), Order: &api.Order{Sql: command, DataBase: database, SourceId: source.SourceID}}
		response, _ := postJSON(t, cli, base+"/v1/exec", "", request)
		if response.StatusCode != http.StatusUnauthorized {
			t.Fatal("HTTP engine accepted missing token")
		}
		count(t, "http_policy", bson.D{{Key: "v", Value: 0}}, 2)
		for _, tc := range []struct {
			level    string
			severity uint32
			value    int
		}{{"error", 1, 1}, {"warn", 2, 2}, {"observe", 3, 3}} {
			t.Run(tc.level, func(t *testing.T) {
				policy := rules(0)
				policy.MongoForbidMultiWrite = true
				policy.MongoRules.RuleLevels = map[string]string{"MongoForbidMultiWrite": tc.level}
				encoded, err := bson.MarshalExtJSON(update("http_policy", bson.D{{Key: "fixture", Value: true}}, bson.D{{Key: "v", Value: tc.value}}, true), true, false)
				if err != nil {
					t.Fatal(err)
				}
				response, body := postJSON(t, cli, base+"/v1/check", token, &api.CheckRequest{Source: source, Schema: database, Sql: string(encoded), RuleSet: policy, Mode: "write"})
				var checked api.CheckReply
				if json.Unmarshal(body, &checked) != nil || response.StatusCode != http.StatusOK || !checked.Ok || len(checked.Records) != 1 || checked.Records[0].Level != tc.severity || checked.Records[0].RuleID != "mongo.multi_write" {
					t.Fatalf("HTTP policy check failed for %s", tc.level)
				}
				request.Order.Sql = string(encoded)
				request.RuleSet = policy
				response, body = postJSON(t, cli, base+"/v1/exec", token, request)
				var reply api.ExecReply
				if json.Unmarshal(body, &reply) != nil || response.StatusCode != http.StatusOK {
					t.Fatal("invalid HTTP execution response")
				}
				if tc.level == "error" {
					if reply.Ok {
						t.Fatal("error-level rule allowed a write")
					}
					count(t, "http_policy", bson.D{{Key: "v", Value: 0}}, 2)
					return
				}
				confirmed(t, &reply, 2)
				count(t, "http_policy", bson.D{{Key: "v", Value: tc.value}}, 2)
				if len(reply.Records) != 1 || !strings.Contains(reply.Records[0].Error, "multi") {
					t.Fatal("nonblocking policy finding was not retained")
				}
			})
		}
	})

	t.Run("CRUDCountsAndReviewedRecovery", func(t *testing.T) {
		insert := bson.D{{Key: "insert", Value: "crud"}, {Key: "documents", Value: bson.A{bson.D{{Key: "_id", Value: 1}, {Key: "v", Value: 1}}, bson.D{{Key: "_id", Value: 2}, {Key: "v", Value: 1}}}}}
		reply := execute(t, insert, rules(0))
		confirmed(t, reply, 2)
		recover(t, reply)
		count(t, "crud", bson.D{}, 0)
		reply = execute(t, insert, rules(0))
		confirmed(t, reply, 2)
		reply = execute(t, update("crud", bson.D{{Key: "_id", Value: 1}}, bson.D{{Key: "v", Value: 9}}, false), rules(0))
		confirmed(t, reply, 1)
		count(t, "crud", bson.D{{Key: "v", Value: 9}}, 1)
		recover(t, reply)
		count(t, "crud", bson.D{{Key: "v", Value: 1}}, 2)
		reply = execute(t, update("crud", bson.D{{Key: "v", Value: 1}}, bson.D{{Key: "v", Value: 1}}, true), rules(0))
		confirmed(t, reply, 2)
		if reply.RecoveryPlan != "" {
			t.Fatal("no-op update must not offer recovery")
		}
		reply = execute(t, update("crud", bson.D{{Key: "_id", Value: 999}}, bson.D{{Key: "v", Value: 2}}, false), rules(0))
		confirmed(t, reply, 0)
		deleted := bson.D{{Key: "delete", Value: "crud"}, {Key: "deletes", Value: bson.A{bson.D{{Key: "q", Value: bson.D{{Key: "_id", Value: 2}}}, {Key: "limit", Value: 1}}}}}
		reply = execute(t, deleted, rules(0))
		confirmed(t, reply, 1)
		count(t, "crud", bson.D{}, 1)
		recover(t, reply)
		count(t, "crud", bson.D{}, 2)
	})

	t.Run("OrderedDuplicatePartialWrite", func(t *testing.T) {
		reply := execute(t, bson.D{{Key: "insert", Value: "partial"}, {Key: "documents", Value: bson.A{bson.D{{Key: "_id", Value: 1}}, bson.D{{Key: "_id", Value: 1}}, bson.D{{Key: "_id", Value: 2}}}}}, rules(0))
		if reply.Ok || reply.ExecutionState != "partial" || !reply.AffectedKnown || reply.Affected != 1 || reply.RecoveryPlan != "" {
			t.Fatalf("duplicate outcome: state=%s affected=%d known=%t error=%s", reply.ExecutionState, reply.Affected, reply.AffectedKnown, reply.Error)
		}
		count(t, "partial", bson.D{}, 1)
	})

	t.Run("RecoveryPreservesBSONInt64", func(t *testing.T) {
		// Seed through the driver so the fixture definitely contains BSON int64,
		// rather than passing through the command JSON serializer under review.
		if _, err := db.Collection("types").InsertOne(ctx, bson.D{{Key: "_id", Value: 1}, {Key: "long", Value: int64(42)}, {Key: "v", Value: 1}}); err != nil {
			t.Fatal(err)
		}
		before, err := db.Collection("types").FindOne(ctx, bson.D{{Key: "_id", Value: 1}}).Raw()
		if err != nil || before.Lookup("long").Type != bson.TypeInt64 {
			t.Fatalf("invalid int64 fixture: %v", err)
		}
		reply := execute(t, update("types", bson.D{{Key: "_id", Value: 1}}, bson.D{{Key: "v", Value: 2}}, false), rules(0))
		confirmed(t, reply, 1)
		recover(t, reply)
		after, err := db.Collection("types").FindOne(ctx, bson.D{{Key: "_id", Value: 1}}).Raw()
		if err != nil {
			t.Fatal(err)
		}
		if got := after.Lookup("long").Type; got != bson.TypeInt64 {
			t.Errorf("recovery changed BSON type of unchanged field long: got=%s want=%s", got, bson.TypeInt64)
		}
	})

	t.Run("RecoveryPreservesBSONTypes", func(t *testing.T) {
		decimal, err := bson.ParseDecimal128("1234.567890123456789")
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []any{bson.NewObjectID(), int64(7)} {
			filter := bson.D{{Key: "_id", Value: id}}
			fixture := bson.D{{Key: "_id", Value: id}, {Key: "v", Value: int32(1)}, {Key: "long", Value: int64(42)}, {Key: "date", Value: bson.NewDateTimeFromTime(time.UnixMilli(1700000000123))}, {Key: "decimal", Value: decimal}, {Key: "binary", Value: bson.Binary{Subtype: 0, Data: []byte{0, 1, 255}}}, {Key: "nested", Value: bson.D{{Key: "values", Value: bson.A{int64(9), bson.NewObjectID(), nil}}}}}
			if _, err := db.Collection("typed_recovery").InsertOne(ctx, fixture); err != nil {
				t.Fatal(err)
			}
			before, err := db.Collection("typed_recovery").FindOne(ctx, filter).Raw()
			if err != nil {
				t.Fatal(err)
			}
			for _, command := range []bson.D{
				update("typed_recovery", filter, bson.D{{Key: "v", Value: int32(2)}}, false),
				{{Key: "delete", Value: "typed_recovery"}, {Key: "deletes", Value: bson.A{bson.D{{Key: "q", Value: filter}, {Key: "limit", Value: 1}}}}},
			} {
				reply := execute(t, command, rules(0))
				confirmed(t, reply, 1)
				recover(t, reply)
				after, err := db.Collection("typed_recovery").FindOne(ctx, filter).Raw()
				if err != nil {
					t.Fatal(err)
				}
				for _, field := range []string{"_id", "v", "long", "date", "decimal", "binary", "nested"} {
					if !before.Lookup(field).Equal(after.Lookup(field)) {
						t.Fatalf("%s recovery changed BSON field %s", command[0].Key, field)
					}
				}
			}
		}
	})

	t.Run("SnapshotCountAndRuleLimits", func(t *testing.T) {
		fixtures := make([]any, 1001)
		for i := range fixtures {
			fixtures[i] = bson.D{{Key: "_id", Value: i}, {Key: "fixture", Value: true}, {Key: "v", Value: 0}}
		}
		if _, err := db.Collection("counts").InsertMany(ctx, fixtures); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name   string
			filter bson.D
			limit  int32
		}{
			{"snapshot1001", bson.D{{Key: "fixture", Value: true}}, 0},
			{"rule3over2", bson.D{{Key: "_id", Value: bson.D{{Key: "$lt", Value: 3}}}}, 2},
		} {
			t.Run(tc.name, func(t *testing.T) {
				reply := execute(t, update("counts", tc.filter, bson.D{{Key: "v", Value: 1}}, true), rules(tc.limit))
				if reply.Ok || reply.ExecutionState != "not_started" || !reply.AffectedKnown || reply.Affected != 0 {
					t.Fatalf("limit outcome: state=%s count=%d error=%s", reply.ExecutionState, reply.Affected, reply.Error)
				}
				count(t, "counts", bson.D{{Key: "v", Value: 1}}, 0)
			})
		}
		reply := execute(t, update("counts", bson.D{{Key: "_id", Value: bson.D{{Key: "$lt", Value: 2}}}}, bson.D{{Key: "v", Value: 3}}, true), rules(2))
		confirmed(t, reply, 2)
		count(t, "counts", bson.D{{Key: "v", Value: 3}}, 2)
		recover(t, reply)
		reply = execute(t, update("counts", bson.D{{Key: "_id", Value: bson.D{{Key: "$lt", Value: 1000}}}}, bson.D{{Key: "v", Value: 2}}, true), rules(0))
		confirmed(t, reply, 1000)
		count(t, "counts", bson.D{{Key: "v", Value: 2}}, 1000)
		if reply.RecoveryPlan == "" {
			t.Fatal("exact snapshot boundary lost candidate")
		}
	})

	t.Run("SnapshotBytesRejectBeforeWrite", func(t *testing.T) {
		payload := strings.Repeat("x", 9<<20)
		for i := 0; i < 2; i++ {
			if _, err := db.Collection("bytes").InsertOne(ctx, bson.D{{Key: "_id", Value: i}, {Key: "fixture", Value: true}, {Key: "blob", Value: payload}}); err != nil {
				t.Fatal(err)
			}
		}
		reply := execute(t, update("bytes", bson.D{{Key: "fixture", Value: true}}, bson.D{{Key: "changed", Value: true}}, true), rules(0))
		if reply.Ok || reply.ExecutionState != "not_started" || !strings.Contains(reply.Error, "byte limit") {
			t.Fatalf("byte outcome: state=%s error=%s", reply.ExecutionState, reply.Error)
		}
		count(t, "bytes", bson.D{{Key: "changed", Value: true}}, 0)
	})

	t.Run("IndexDDLAndPolicyRecheck", func(t *testing.T) {
		if err := db.CreateCollection(ctx, "ddl"); err != nil {
			t.Fatal(err)
		}
		for _, command := range []bson.D{
			{{Key: "createIndexes", Value: "ddl"}, {Key: "indexes", Value: bson.A{bson.D{{Key: "key", Value: bson.D{{Key: "v", Value: 1}}}, {Key: "name", Value: "v_1"}}}}},
			{{Key: "dropIndexes", Value: "ddl"}, {Key: "index", Value: "v_1"}},
		} {
			reply := execute(t, command, rules(0))
			if !reply.Ok || reply.ExecutionState != "succeeded" || reply.RecoveryPlan != "" {
				t.Fatalf("DDL outcome: state=%s error=%s", reply.ExecutionState, reply.Error)
			}
		}
		policy := rules(0)
		policy.MongoForbidDropCollection = true
		reply := execute(t, bson.D{{Key: "drop", Value: "ddl"}}, policy)
		if reply.Ok || !strings.Contains(reply.Error, "DBA") {
			t.Fatal("drop rule did not stop execution")
		}
		names, err := db.ListCollectionNames(ctx, bson.D{{Key: "name", Value: "ddl"}})
		if err != nil || len(names) != 1 {
			t.Fatalf("blocked DDL changed collection: %v", err)
		}
		reply = executeWithApproval(t, bson.D{{Key: "drop", Value: "ddl"}}, rules(0), &api.DBAApproval{Approved: true})
		if reply.Ok {
			t.Fatal("incomplete DBA approval allowed drop")
		}
		count(t, "ddl", bson.D{}, 0)
		reply = executeWithApproval(t, bson.D{{Key: "drop", Value: "ddl"}}, rules(0), fixtureApproval)
		if !reply.Ok {
			t.Fatalf("isolated drop failed: %s", reply.Error)
		}
	})

	t.Run("DatabaseLocalPermissions", func(t *testing.T) {
		if os.Getenv("YEARNING_MONGO_TEST_USERS") != "1" {
			t.Skip("set YEARNING_MONGO_TEST_USERS=1 for disposable database-local user changes")
		}
		username := "yearning_it_" + bson.NewObjectID().Hex()
		password := bson.NewObjectID().Hex() + bson.NewObjectID().Hex()
		// Cleanup is registered before creation because a lost reply may hide success.
		t.Cleanup(func() {
			cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
			defer stop()
			err := db.RunCommand(cleanup, bson.D{{Key: "dropUser", Value: username}}).Err()
			var ce mongo.CommandError
			if err != nil && (!errors.As(err, &ce) || ce.Code != 11) {
				t.Errorf("temporary user cleanup failed: %v", err)
			}
		})
		for _, command := range []bson.D{
			{{Key: "createUser", Value: username}, {Key: "pwd", Value: password}, {Key: "roles", Value: bson.A{bson.D{{Key: "role", Value: "read"}, {Key: "db", Value: database}}}}},
			{{Key: "grantRolesToUser", Value: username}, {Key: "roles", Value: bson.A{bson.D{{Key: "role", Value: "readWrite"}, {Key: "db", Value: database}}}}},
			{{Key: "revokeRolesFromUser", Value: username}, {Key: "roles", Value: bson.A{bson.D{{Key: "role", Value: "readWrite"}, {Key: "db", Value: database}}}}},
			{{Key: "dropUser", Value: username}},
		} {
			reply := executeWithApproval(t, command, rules(0), fixtureApproval)
			if !reply.Ok || reply.RecoveryPlan != "" {
				t.Fatalf("database-local %s failed: %s", command[0].Key, strings.ReplaceAll(reply.Error, password, "[redacted]"))
			}
		}
	})
}
