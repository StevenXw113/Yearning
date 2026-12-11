package mongocheck

import (
	"context"
	"encoding/json"
	"go.mongodb.org/mongo-driver/v2/bson"
	"strings"
	"testing"
)

func TestRuntimeWinningPlanBranches(t *testing.T) {
	for _, tc := range []struct {
		name       string
		raw        bson.M
		status     string
		scan, sort bool
	}{
		{"rejected_and_literal_ignored", bson.M{"queryPlanner": bson.D{{Key: "winningPlan", Value: bson.D{{Key: "stage", Value: "FETCH"}, {Key: "filter", Value: bson.M{"stage": "COLLSCAN"}}, {Key: "inputStage", Value: bson.M{"stage": "IXSCAN", "indexName": "tenant_1"}}}}, {Key: "rejectedPlans", Value: bson.A{bson.M{"stage": "COLLSCAN"}, bson.M{"stage": "SORT"}}}}}, "known", false, false},
		{"sbe", bson.M{"queryPlanner": bson.M{"winningPlan": bson.M{"queryPlan": bson.M{"stage": "SORT", "inputStage": bson.M{"stage": "COLLSCAN"}}, "slotBasedPlan": bson.M{"stages": "IXSCAN"}}}}, "known", true, true},
		{"shards", bson.M{"queryPlanner": bson.M{"winningPlan": bson.M{"stage": "SHARD_MERGE", "shards": bson.A{bson.M{"winningPlan": bson.M{"stage": "IXSCAN"}}, bson.M{"winningPlan": bson.M{"stage": "COLLSCAN"}}}}}}, "known", true, false},
		{"sharded_pipeline", bson.M{"shards": bson.M{"s0": bson.M{"stages": bson.A{bson.M{"$cursor": bson.M{"queryPlanner": bson.M{"winningPlan": bson.M{"stage": "IXSCAN"}}}}, bson.M{"$sort": bson.M{"x": 1}}}}}}, "known", false, true},
		{"no_winner", bson.M{"queryPlanner": bson.M{"rejectedPlans": bson.A{bson.M{"stage": "IXSCAN"}}}}, "unknown", false, false},
		{"future_stage", bson.M{"queryPlanner": bson.M{"winningPlan": bson.M{"stage": "FUTURE_SCAN"}}}, "unknown", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := analyzePlan(tc.raw)
			if p.Status != tc.status || p.CollectionScan != tc.scan || p.BlockingSort != tc.sort {
				t.Fatalf("unexpected plan: %+v", p)
			}
		})
	}
}

func TestRuntimeProjectionAndLevels(t *testing.T) {
	current := []Collection{{Database: "app", Name: "items", Status: "known", Type: "collection", IndexStatus: "known", Options: extJSON(bson.D{}), Indexes: []json.RawMessage{extJSON(bson.D{{Key: "name", Value: "_id_"}, {Key: "key", Value: bson.D{{Key: "_id", Value: 1}}}})}}}
	for _, tc := range []struct {
		text   string
		count  int
		status string
	}{
		{`{"createIndexes":"items","indexes":[{"key":{"tenant":1},"name":"tenant_1"}]}`, 2, "known"},
		{`{"createIndexes":"items","indexes":[{"key":{"tenant":1},"name":"_id_"}]}`, 1, "unknown"},
		{`{"dropIndexes":"items","index":"*"}`, 1, "known"},
		{`{"dropIndexes":"items","index":"missing"}`, 1, "unknown"},
		{`{"createIndexes":"items","indexes":[{"key":{"tenant":1},"name":[]},{"key":{"value":1},"name":[]}]}`, 1, "unknown"},
	} {
		cmd, err := Parse(tc.text)
		if err != nil {
			t.Fatal(err)
		}
		final := projectMetadata(cmd, current)
		if len(final[0].Indexes) != tc.count || final[0].IndexStatus != tc.status {
			t.Fatalf("%s: %+v", tc.text, final)
		}
		cfg := Config{IndexCountLimit: 1, Runtime: &Evidence{FinalMetadata: final}}
		_, findings, err := Check(tc.text, cfg)
		if err != nil || len(findings) != 1 {
			t.Fatalf("%v %+v", err, findings)
		}
		want := "PASS"
		if tc.status == "unknown" {
			want = "UNKNOWN"
		} else if tc.count > 1 {
			want = "FAIL"
		}
		if findings[0].Status != want {
			t.Fatalf("%+v", findings)
		}
	}
	if len(current[0].Indexes) != 1 {
		t.Fatal("projection mutated current metadata")
	}
	create, _ := Parse(`{"create":"items","validator":{"a":{"$type":"int"}}}`)
	final := projectMetadata(create, []Collection{{Database: "app", Name: "items", Status: "absent"}})
	cfg := Config{RequireValidator: true, Runtime: &Evidence{FinalMetadata: final}}
	if f := (runtimeRule{name: RuleRequireValidator, level: LevelWarn}).Check(cfg, create); len(f) != 1 || f[0].Status != "PASS" {
		t.Fatalf("validator projection: %+v", f)
	}
	bypass, _ := Parse(`{"insert":"items","documents":[{"a":1}],"bypassDocumentValidation":true}`)
	if f := (runtimeRule{name: RuleRequireValidator, level: LevelWarn}).Check(cfg, bypass); len(f) != 1 || f[0].Status != "FAIL" || f[0].Reason != "DOCUMENT_VALIDATION_BYPASSED" {
		t.Fatalf("validator bypass: %+v", f)
	}
	collmod, _ := Parse(`{"collMod":"items","validator":{}}`)
	final = projectMetadata(collmod, final)
	cfg.Runtime.FinalMetadata = final
	if f := (runtimeRule{name: RuleRequireValidator, level: LevelWarn}).Check(cfg, collmod); len(f) != 1 || f[0].Status != "FAIL" {
		t.Fatalf("validator removal: %+v", f)
	}
}

func TestRuntimeUnknownCannotPass(t *testing.T) {
	cmd, _ := Parse(`{"update":"items","updates":[{"q":{"_id":1},"u":{"$set":{"a":1}}}]}`)
	e := Probe(context.Background(), nil, "app", cmd)
	for _, level := range []Level{LevelError, LevelWarn, LevelObserve} {
		cfg := Config{RequireWritable: true, RequireCollection: true, ForbidCollectionScan: true, Runtime: e, Levels: map[string]string{RuleRequireWritable: string(level), RuleRequireCollection: string(level), RuleForbidCollectionScan: string(level)}}
		_, findings, err := Check(`{"update":"items","updates":[{"q":{"_id":1},"u":{"$set":{"a":1}}}]}`, cfg)
		if err != nil || len(findings) != 3 {
			t.Fatalf("%+v %v", findings, err)
		}
		for _, f := range findings {
			if f.Status != "UNKNOWN" {
				t.Fatalf("unknown became pass: %+v", f)
			}
		}
		if (Blocked(findings) != nil) != (level == LevelError) {
			t.Fatal("unknown must honor level")
		}
		if !strings.Contains(Messages(findings), "未知") {
			t.Fatal("unknown must be visible")
		}
	}
}
