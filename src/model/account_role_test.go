package model

import "testing"

func TestSourceRevisionTracksTestRuleBinding(t *testing.T) {
	s := CoreDataSource{SourceId: "test", EnvironmentTag: "test"}
	initial := SourceRevision(&s)
	s.RuleId = 7
	custom := SourceRevision(&s)
	s.RuleId = 8
	if initial == custom || custom == SourceRevision(&s) {
		t.Fatal("queued test work can silently switch bindings")
	}
}
