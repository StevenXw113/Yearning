package mongocheck

import (
	"engine/api"
	"strings"
	"testing"
)

func TestCheckRulesVersionBoundary(t *testing.T) {
	for _, version := range []int{0, -1, 2, RulesVersion} {
		cfg := Config{Version: version}
		_, _, err := Check(`{"insert":"users","documents":[{"a":1}]}`, cfg)
		if (err == nil) != (version == RulesVersion) {
			t.Fatalf("version %d: %v", version, err)
		}
	}
	for _, role := range []*api.AuditRole{nil, {}, {MongoRules: api.MongoRules{Version: 2}}} {
		_, _, err := Check(`{"insert":"users","documents":[{"a":1}]}`, ConfigFromAPI(role, ModeWrite))
		if err == nil || !strings.Contains(err.Error(), "version") {
			t.Fatalf("invalid version accepted: %v", err)
		}
	}
	role := &api.AuditRole{MongoRules: api.MongoRules{Version: RulesVersion}}
	cfg := ConfigFromAPI(role, ModeWrite)
	if cfg.Version != RulesVersion {
		t.Fatalf("version lost: %+v", cfg)
	}
	cfg.Levels = map[string]string{"MongoMaxAffectRows": "observe"}
	if _, _, err := Check(`{"insert":"users","documents":[{"a":1}]}`, cfg); err == nil {
		t.Fatal("unknown rule level key accepted")
	}
}
