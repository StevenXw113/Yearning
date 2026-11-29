package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExecutionResultContract(t *testing.T) {
	r := ExecReply{ExecutionState: "unknown", Affected: 1 << 40, AffectedKnown: false, AffectUnit: "document", RecoveryPlan: "{}"}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`"execution_state":"unknown"`, `"affected":1099511627776`, `"affected_known":false`, `"affect_unit":"document"`, `"recovery_plan":"{}"`} {
		if !strings.Contains(string(b), part) {
			t.Fatalf("missing %s: %s", part, b)
		}
	}
}
