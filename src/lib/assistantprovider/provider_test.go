package assistantprovider

import "testing"

func TestBriefReasoningPreservesExplicitSettingsAndCapsExpensiveAnalysis(t *testing.T) {
	for _, configured := range []string{"", "none", "minimal", "low", "medium", "high", "xhigh"} {
		if got := requestReasoning(configured, false); got != configured {
			t.Errorf("normal request changed %q to %q", configured, got)
		}
		want := configured
		if configured == "medium" || configured == "high" || configured == "xhigh" {
			want = "low"
		}
		if got := requestReasoning(configured, true); got != want {
			t.Errorf("brief request: configured %q, got %q, want %q", configured, got, want)
		}
	}
}
