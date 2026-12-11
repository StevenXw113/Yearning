package server

import (
	"context"
	"encoding/json"
	"engine/api"
	"engine/mongoconn"
	"fmt"
	"go.mongodb.org/mongo-driver/v2/bson"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestMongoRuntimeReplicaLive(t *testing.T) {
	path := os.Getenv("YEARNING_PV011_TOPOLOGY_TARGET")
	if path == "" {
		t.Skip("disposable replica topology required")
	}
	var target struct {
		Kind        string
		Source      *api.DataSource
		OldSource   *api.DataSource `json:"old_source"`
		ControlPath string          `json:"control_path"`
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &target) != nil || target.Kind != "mongodb" || target.Source == nil || target.OldSource == nil || !strings.HasSuffix(target.ControlPath, "run.py") {
		t.Fatal("invalid isolated topology")
	}
	ctx, stop := context.WithTimeout(context.Background(), 4*time.Minute)
	defer stop()
	client, err := connectMongo(ctx, target.Source)
	if err != nil {
		t.Fatal(err)
	}
	defer mongoconn.Close(context.Background(), client)
	name := fmt.Sprintf("topology_%d", time.Now().UnixNano())
	db := client.Database("topology")
	if err := db.CreateCollection(ctx, name); err != nil {
		t.Fatal(err)
	}
	defer db.Collection(name).Drop(context.Background())
	if _, err := db.Collection(name).InsertMany(ctx, []any{bson.D{{Key: "_id", Value: 1}}, bson.D{{Key: "_id", Value: 2}}}); err != nil {
		t.Fatal(err)
	}
	rules := &api.AuditRole{MongoRules: api.MongoRules{MongoRequireWritable: true, MongoRequireCollection: true, MongoForbidCollectionScan: true}}
	command := fmt.Sprintf(`{"update":%q,"updates":[{"q":{"_id":1},"u":{"$set":{"value":1}}}]}`, name)
	check := func(source *api.DataSource, want string, timeout time.Duration) {
		t.Helper()
		c, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		rep, err := NewEngine().Check(c, &api.CheckRequest{Source: source, Schema: "topology", Sql: command, RuleSet: rules})
		if err != nil || rep == nil || !rep.Ok {
			t.Fatalf("check unavailable: %+v %v", rep, err)
		}
		for _, f := range rep.Records[0].Findings {
			if f.RuleID == "mongo.runtime.writable" {
				if f.Status != want {
					t.Fatalf("writable want %s: %+v", want, f)
				}
				return
			}
		}
		t.Fatal("missing writable finding")
	}
	control := func(action string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "python3", target.ControlPath, "control", action, name)
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("isolated control %s failed: %s", action, strings.ReplaceAll(string(raw), target.Source.Password, "<redacted>"))
		}
	}
	check(target.Source, "PASS", 20*time.Second)
	control("sync")
	control("failover")
	check(target.Source, "PASS", 20*time.Second)
	check(target.OldSource, "UNKNOWN", 2*time.Second)
	if _, err := db.Collection(name).InsertOne(ctx, bson.D{{Key: "_id", Value: 3}}); err != nil {
		t.Fatal(err)
	}
	control("restore")
	check(target.OldSource, "HIT", 20*time.Second)
	rep, err := NewEngine().Exec(ctx, &api.ExecRequest{Source: target.OldSource, Order: &api.Order{Sql: command, DataBase: "topology"}, RuleSet: rules})
	if err != nil || rep.Ok || rep.ExecutionState != "not_started" {
		t.Fatalf("secondary write must block: %+v %v", rep, err)
	}
	check(target.Source, "PASS", 20*time.Second)
	t.Log("replica primary, real election, unavailable old node, secondary rejection and new primary verified")
}
