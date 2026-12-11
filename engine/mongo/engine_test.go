package mongo

import (
	"testing"

	"engine/api"
)

func TestRuntimeQueryModeNormalization(t *testing.T) {
	for _, mode := range []Mode{ModeQuery, " QUERY "} {
		decision, err := New(nil).Audit(nil, Input{Command: `{"explain":{"find":"items","filter":{"_id":1}}}`, Database: "app", Mode: mode}, &api.AuditRole{MongoRules: api.MongoRules{MongoForbidCollectionScan: true, MongoRequireCollection: true}})
		if err != nil || decision.Error != nil || len(decision.Findings) != 2 {
			t.Fatalf("%+v %v", decision, err)
		}
		for _, f := range decision.Findings {
			if f.Status != "UNKNOWN" {
				t.Fatalf("wrapped query skipped runtime evidence: %+v", f)
			}
		}
	}
}

func TestAuditRejectsWriteCommandInQueryMode(t *testing.T) {
	e := New(nil)
	decision, err := e.Audit(nil, Input{Command: `{"insert":"users","documents":[]}`, Mode: ModeQuery}, &api.AuditRole{})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed || decision.Error == nil {
		t.Fatalf("expected query write rejection: %+v", decision)
	}
}

func TestAuditAppliesRuleLevel(t *testing.T) {
	e := New(nil)
	rules := &api.AuditRole{MongoRules: api.MongoRules{MongoForbidMultiWrite: true}}
	decision, err := e.Audit(nil, Input{Command: `{"update":"users","updates":[{"q":{"_id":1},"u":{"$set":{"a":1}},"multi":true}]}`, Mode: ModeWrite}, rules)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Allowed {
		t.Fatalf("expected multi-write rejection: %+v", decision)
	}
}
