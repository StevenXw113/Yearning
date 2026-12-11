package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"engine/api"
	"engine/mongoconn"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// This opt-in suite only changes a newly claimed random namespace.
// An optional endpoint repeats the same checks through the deployed engine.
func TestMongoRuntimeLive(t *testing.T) {
	if os.Getenv("YEARNING_MONGO_TEST_ADDRESS") == "" || os.Getenv("YEARNING_MONGO_TEST_WRITES") != "1" {
		t.Skip("explicit real MongoDB write fixture required")
	}
	source := &api.DataSource{Kind: "mongodb", SourceID: "pv011-mongo", Username: os.Getenv("YEARNING_MONGO_TEST_USERNAME"), Password: os.Getenv("YEARNING_MONGO_TEST_PASSWORD"), Connection: &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: os.Getenv("YEARNING_MONGO_TEST_ADDRESS"), AuthDB: os.Getenv("YEARNING_MONGO_TEST_AUTH_DB")}}}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	client, err := connectMongo(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	defer mongoconn.Close(context.Background(), client)
	database := "pv011_" + bson.NewObjectID().Hex()
	db := client.Database(database)
	if err = db.CreateCollection(ctx, "__owner"); err != nil {
		t.Fatal("claim isolated namespace", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		if err := db.Drop(cleanup); err != nil {
			t.Error("fixture cleanup", err)
		}
	}()
	if err = db.CreateCollection(ctx, "items"); err != nil {
		t.Fatal(err)
	}
	docs := make([]any, 1000)
	for i := range docs {
		docs[i] = bson.D{{Key: "_id", Value: i}, {Key: "tenant", Value: i}, {Key: "value", Value: 1000 - i}}
	}
	if _, err = db.Collection("items").InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Collection("items").Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "tenant", Value: 1}}, Options: options.Index().SetName("tenant_1")}); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("YEARNING_PV011_SHARD_ITEMS") == "1" {
		admin := client.Database("admin")
		for _, command := range []bson.D{
			{{Key: "enableSharding", Value: database}},
			{{Key: "shardCollection", Value: database + ".items"}, {Key: "key", Value: bson.D{{Key: "_id", Value: 1}}}},
			{{Key: "split", Value: database + ".items"}, {Key: "middle", Value: bson.D{{Key: "_id", Value: 500}}}},
			{{Key: "moveChunk", Value: database + ".items"}, {Key: "find", Value: bson.D{{Key: "_id", Value: 777}}}, {Key: "to", Value: "pv011s2"}, {Key: "_waitForDelete", Value: true}},
		} {
			if err := admin.RunCommand(ctx, command).Err(); err != nil {
				t.Fatal("isolated shard setup", err)
			}
		}
	}
	e := NewEngine()
	rpc := func(t *testing.T, path string, request, reply any) {
		t.Helper()
		data, _ := json.Marshal(request)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, os.Getenv("YEARNING_PV011_ENGINE_URL")+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+os.Getenv("YEARNING_PV011_ENGINE_TOKEN"))
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal("engine transport", err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatal("engine HTTP", response.StatusCode)
		}
		if json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(reply) != nil {
			t.Fatal("engine reply decode")
		}
	}
	audit := func(t *testing.T, command, mode string, rules api.MongoRules, src *api.DataSource) *api.CheckReply {
		t.Helper()
		req := &api.CheckRequest{Actor: "pv011_verifier", Sql: command, Schema: database, Mode: mode, Source: src, RuleSet: &api.AuditRole{MongoRules: rules}}
		var rep *api.CheckReply
		if os.Getenv("YEARNING_PV011_ENGINE_URL") != "" {
			rep = &api.CheckReply{}
			rpc(t, "/v1/check", req, rep)
		} else {
			var err error
			rep, err = e.Check(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
		}
		if rep == nil || !rep.Ok || len(rep.Records) == 0 {
			t.Fatalf("review failed: %+v", rep)
		}
		return rep
	}
	finding := func(t *testing.T, rep *api.CheckReply, id, status string) {
		t.Helper()
		for _, r := range rep.Records {
			for _, f := range r.Findings {
				if f.RuleID == id {
					if f.Status != status {
						t.Fatalf("%s: want %s got %+v", id, status, f)
					}
					return
				}
			}
		}
		t.Fatalf("missing finding %s", id)
	}
	execute := func(t *testing.T, command string, rules api.MongoRules) *api.ExecReply {
		t.Helper()
		req := &api.ExecRequest{Source: source, RuleSet: &api.AuditRole{MongoRules: rules}, Order: &api.Order{Sql: command, DataBase: database, WorkId: "pv011_" + bson.NewObjectID().Hex()}}
		if os.Getenv("YEARNING_PV011_ENGINE_URL") != "" {
			rep := &api.ExecReply{}
			rpc(t, "/v1/exec", req, rep)
			return rep
		}
		rep, err := e.Exec(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	t.Run("topology_and_winning_plan", func(t *testing.T) {
		rep := audit(t, `{"find":"items","filter":{"tenant":77},"hint":"tenant_1"}`, "query", api.MongoRules{MongoRequireCollection: true, MongoForbidCollectionScan: true}, source)
		finding(t, rep, "mongo.collection.exists", "PASS")
		finding(t, rep, "mongo.plan.collection_scan", "PASS")
		var evidence struct {
			Runtime       struct{ Status, Kind string }
			FinalMetadata []any `json:"final_metadata"`
			Plans         []struct {
				Status  string
				Indexes []string
			}
		}
		if json.Unmarshal(rep.Records[0].Plan, &evidence) != nil || evidence.Runtime.Status != "known" || len(evidence.FinalMetadata) != 1 || len(evidence.Plans) != 1 || len(evidence.Plans[0].Indexes) == 0 {
			t.Fatalf("incomplete evidence: %s", rep.Records[0].Plan)
		}
		if expected := os.Getenv("YEARNING_PV011_TOPOLOGY"); expected != "" && evidence.Runtime.Kind != expected {
			t.Fatalf("expected topology %s got %s", expected, evidence.Runtime.Kind)
		}
		t.Logf("runtime topology=%s plan=%s indexes=%v", evidence.Runtime.Kind, evidence.Plans[0].Status, evidence.Plans[0].Indexes)
		rep = audit(t, `{"find":"items","filter":{"value":77},"sort":{"value":1}}`, "query", api.MongoRules{MongoForbidCollectionScan: true, MongoForbidBlockingSort: true}, source)
		finding(t, rep, "mongo.plan.collection_scan", "HIT")
		finding(t, rep, "mongo.plan.blocking_sort", "HIT")
		rep = audit(t, `{"explain":{"find":"items","filter":{"tenant":77},"hint":"tenant_1"},"verbosity":"executionStats"}`, "query", api.MongoRules{MongoForbidCollectionScan: true}, source)
		finding(t, rep, "mongo.plan.collection_scan", "PASS")
	})
	t.Run("final_metadata_and_real_ddl", func(t *testing.T) {
		command := `{"createIndexes":"items","indexes":[{"key":{"value":1},"name":"value_1"}]}`
		rep := audit(t, command, "write", api.MongoRules{MongoIndexCountLimit: 2}, source)
		finding(t, rep, "mongo.index_count_limit", "HIT")
		before, _ := db.Collection("items").Indexes().ListSpecifications(ctx)
		denied := execute(t, command, api.MongoRules{MongoIndexCountLimit: 2, RuleLevels: map[string]string{"MongoIndexCountLimit": "error"}})
		if denied.Ok || denied.ExecutionState != "not_started" || len(denied.Records) == 0 || len(denied.Records[0].Plan) == 0 {
			t.Fatalf("must block with evidence: %+v", denied)
		}
		after, _ := db.Collection("items").Indexes().ListSpecifications(ctx)
		if len(before) != len(after) {
			t.Fatal("denied DDL changed indexes")
		}
		done := execute(t, command, api.MongoRules{MongoRequireWritable: true, MongoIndexCountLimit: 3})
		if !done.Ok || done.ExecutionState != "succeeded" || len(done.Records[0].Findings) < 2 {
			t.Fatalf("DDL failed: %+v", done)
		}
		rep = audit(t, `{"find":"items","filter":{"value":77},"sort":{"value":1},"hint":"value_1"}`, "query", api.MongoRules{MongoForbidCollectionScan: true, MongoForbidBlockingSort: true}, source)
		finding(t, rep, "mongo.plan.collection_scan", "PASS")
		finding(t, rep, "mongo.plan.blocking_sort", "PASS")
	})
	t.Run("index_removed_after_review", func(t *testing.T) {
		command := `{"update":"items","updates":[{"q":{"tenant":77},"u":{"$inc":{"value":1}}}]}`
		rules := api.MongoRules{MongoRequireWritable: true, MongoRequireCollection: true, MongoForbidCollectionScan: true, RuleLevels: map[string]string{"MongoForbidCollectionScan": "error"}}
		finding(t, audit(t, command, "write", rules, source), "mongo.plan.collection_scan", "PASS")
		if err := db.Collection("items").Indexes().DropOne(ctx, "tenant_1"); err != nil {
			t.Fatal(err)
		}
		var before, after bson.M
		_ = db.Collection("items").FindOne(ctx, bson.M{"_id": 77}).Decode(&before)
		rep := execute(t, command, rules)
		if rep.Ok || rep.ExecutionState != "not_started" {
			t.Fatalf("stale plan must block: %+v", rep)
		}
		_ = db.Collection("items").FindOne(ctx, bson.M{"_id": 77}).Decode(&after)
		if fmt.Sprint(before["value"]) != fmt.Sprint(after["value"]) {
			t.Fatal("blocked write changed data")
		}
	})
	t.Run("validator_capped_absent_and_unknown", func(t *testing.T) {
		finding(t, audit(t, `{"insert":"missing","documents":[{"x":1}]}`, "write", api.MongoRules{MongoRequireCollection: true}, source), "mongo.collection.exists", "HIT")
		create := `{"create":"validated","validator":{"x":{"$type":"int"}}}`
		finding(t, audit(t, create, "write", api.MongoRules{MongoRequireValidator: true}, source), "mongo.collection.validator", "PASS")
		if rep := execute(t, create, api.MongoRules{MongoRequireValidator: true}); !rep.Ok {
			t.Fatalf("create validator: %+v", rep)
		}
		finding(t, audit(t, `{"collMod":"validated","validator":{}}`, "write", api.MongoRules{MongoRequireValidator: true}, source), "mongo.collection.validator", "HIT")
		bypass := execute(t, `{"insert":"validated","documents":[{"x":"invalid"}],"bypassDocumentValidation":true}`, api.MongoRules{MongoRequireValidator: true, RuleLevels: map[string]string{"MongoRequireValidator": "error"}})
		if bypass.Ok || bypass.ExecutionState != "not_started" {
			t.Fatalf("validator bypass must block: %+v", bypass)
		}
		if count, err := db.Collection("validated").CountDocuments(ctx, bson.D{}); err != nil || count != 0 {
			t.Fatal("validator bypass changed data")
		}
		finding(t, audit(t, `{"create":"cap","capped":true,"size":1048576}`, "write", api.MongoRules{MongoForbidCappedCollection: true}, source), "mongo.collection.capped", "HIT")
		finding(t, audit(t, `{"find":"items","filter":{"tenant":1},"hint":"missing"}`, "query", api.MongoRules{MongoForbidCollectionScan: true}, source), "mongo.plan.collection_scan", "UNKNOWN")
	})
	if os.Getenv("YEARNING_MONGO_TEST_USERS") == "1" {
		t.Run("permission_failure_is_unknown", func(t *testing.T) {
			user := "reader_" + bson.NewObjectID().Hex()
			password := bson.NewObjectID().Hex()
			role := "find_only_" + bson.NewObjectID().Hex()
			if err := db.RunCommand(ctx, bson.D{{Key: "createRole", Value: role}, {Key: "privileges", Value: bson.A{bson.D{{Key: "resource", Value: bson.D{{Key: "db", Value: database}, {Key: "collection", Value: "items"}}}, {Key: "actions", Value: bson.A{"find"}}}}}, {Key: "roles", Value: bson.A{}}}).Err(); err != nil {
				t.Fatal(err)
			}
			if err := db.RunCommand(ctx, bson.D{{Key: "createUser", Value: user}, {Key: "pwd", Value: password}, {Key: "roles", Value: bson.A{role}}}).Err(); err != nil {
				t.Fatal(err)
			}
			defer db.RunCommand(ctx, bson.D{{Key: "dropUser", Value: user}})
			defer db.RunCommand(ctx, bson.D{{Key: "dropRole", Value: role}})
			restricted := *source
			restricted.Username, restricted.Password = user, password
			conn := *source.Connection
			mc := *conn.MongoDB
			mc.AuthDB = database
			conn.MongoDB = &mc
			restricted.Connection = &conn
			rep := audit(t, `{"find":"items","filter":{"_id":1}}`, "query", api.MongoRules{MongoRequireCollection: true, RuleLevels: map[string]string{"MongoRequireCollection": "error"}}, &restricted)
			finding(t, rep, "mongo.collection.exists", "UNKNOWN")
			if rep.Records[0].Level != 1 {
				t.Fatal("unknown/error must block")
			}
		})
	}
	t.Log("real runtime, metadata, plans, permission and write recheck verified; isolated fixture removed on return")
}
