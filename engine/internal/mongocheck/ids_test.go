package mongocheck

import "testing"

func TestRuleIDsUseMongoNamespace(t *testing.T) {
	want := map[string]string{
		RuleEmptyFilter:          "mongo.empty_filter",
		RuleDangerous:            "mongo.dangerous_command",
		RuleWhere:                "mongo.where",
		RuleDropCollection:       "mongo.collection.drop",
		RuleRenameCollection:     "mongo.collection.rename",
		RuleSystemCollection:     "mongo.system_collection",
		RuleAdminCommand:         "mongo.account.privilege",
		RuleImmutableID:          "mongo.immutable_id",
		RuleForbidUpsert:         "mongo.upsert",
		RuleForbidMultiWrite:     "mongo.multi_write",
		RuleCappedConvert:        "mongo.capped_convert",
		RuleCollMod:              "mongo.coll_mod",
		RuleIndexKeyLimit:        "mongo.index_key_limit",
		RuleIndexNameSpec:        "mongo.index_name_spec",
		RuleCollectionPrefix:     "mongo.collection_prefix",
		RuleMaxCollectionNameLen: "mongo.max_collection_name_len",
		RuleRegexUnanchored:      "mongo.regex_unanchored",
		RuleNegationOperator:     "mongo.negation_operator",
		RuleOrClause:             "mongo.or_clause",
		RuleLargeInList:          "mongo.large_in_list",
		RuleQueryNoFilter:        "mongo.query.no_filter",
		RuleQueryForbidLookup:    "mongo.query.no_lookup",
		RuleQueryNoLimit:         "mongo.query.no_limit",
	}
	for name, id := range want {
		if got := RuleID(name); got != id {
			t.Fatalf("%s: got %s, want %s", name, got, id)
		}
	}
	if RuleID("MongoUnknown") != "" {
		t.Fatal("expected unknown rule to have no ID")
	}
}

func TestIndependentCollectionOperations(t *testing.T) {
	cfg := Config{ForbidRenameCollection: true, Levels: map[string]string{RuleRenameCollection: "warn"}}
	for _, r := range All() {
		if r.Name() != RuleDropCollection && r.Name() != RuleRenameCollection {
			continue
		}
		if len(r.Check(cfg, &Command{Name: "drop"})) != 0 {
			t.Fatal("rename setting activated drop")
		}
		hits := r.Check(cfg, &Command{Name: "renamecollection"})
		if r.Name() == RuleRenameCollection && (len(hits) != 1 || hits[0].Level != LevelWarn || hits[0].RuleID != "mongo.collection.rename") {
			t.Fatalf("rename mismatch: %v", hits)
		}
	}
}
