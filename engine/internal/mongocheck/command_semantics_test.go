package mongocheck

import (
	"testing"

	"engine/mongodb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestSharedQuerySafetyBoundary(t *testing.T) {
	for _, text := range []string{
		`{"unknownCommand":1}`,
		`{"find":"users","filter":{"$where":"true"}}`,
		`{"aggregate":"users","pipeline":[{"$project":{"x":{"$function":{"body":"f"}}}}]}`,
		`{"aggregate":"users","pipeline":[{"$group":{"_id":null,"x":{"$accumulator":{"init":"f"}}}}]}`,
		`{"aggregate":"users","pipeline":[{"$facet":{"nested":[{"$merge":"backup"}]}}]}`,
		`{"aggregate":"users","pipeline":[{"$unionWith":{"coll":"x","pipeline":[{"$out":"backup"}]}}]}`,
		`{"explain":{"delete":"users","deletes":[{"q":{"a":1},"limit":1}]}}`,
		`{"explain":{"find":"users","filter":{"$where":"true"}}}`,
		`{"explain":{"aggregate":"users","pipeline":[{"$out":"backup"}]}}`,
		`{"explain":{}}`,
		`{"explain":"users"}`,
		`{"getMore":123,"collection":"users"}`,
		`{"killCursors":"users","cursors":[123]}`,
		`{"Find":"users"}`,
		`{"listcollections":1}`,
		`{"listDatabases":1}`,
	} {
		t.Run(text, func(t *testing.T) {
			var doc bson.D
			if err := bson.UnmarshalExtJSON([]byte(text), false, &doc); err != nil {
				t.Fatal(err)
			}
			wantErr := mongodb.ValidateQuery(doc)
			for _, cfg := range []Config{{Version: RulesVersion, Mode: ModeQuery}, {Version: RulesVersion, Mode: ModeQuery, ForbidWhere: true, Levels: map[string]string{RuleWhere: "observe"}}} {
				_, _, gotErr := Check(text, cfg)
				if wantErr == nil || gotErr == nil || gotErr.Error() != wantErr.Error() {
					t.Fatalf("check error = %v; shared validation error = %v", gotErr, wantErr)
				}
			}
		})
	}
}

func TestParseRejectsAmbiguousDocuments(t *testing.T) {
	for _, text := range []string{
		`{"find":"users"} {"drop":"users"}`,
		`{"find":"users"} trailing`,
		`{"find":"users","filter":{"a":1,"a":2}}`,
		`{"find":"users","filter":{"a":1,"A":2}}`,
		`{"find":"users","filter":{"\u0061":1,"a":2}}`,
		`{"update":"users","updates":[{"q":{"a":1},"Q":{},"u":{"$set":{"a":2}}}]}`,
		`{"update":"users","update":"other"}`,
		`{"insert":"users","documents":[{"n":{"$numberInt":"1","$numberInt":"2"}}]}`,
		`[]`, `null`, `{}`, ``,
	} {
		t.Run(text, func(t *testing.T) {
			if _, err := Parse(text); err == nil {
				t.Fatal("ambiguous or incomplete command accepted")
			}
		})
	}
}

func TestWriteReviewKeepsConfigurableRules(t *testing.T) {
	cases := []struct {
		text string
		rule string
		cfg  Config
		kind int
	}{
		{`{"update":"users","updates":[{"q":{},"u":{"$set":{"a":1}}}]}`, RuleEmptyFilter, Config{Version: RulesVersion, ForbidEmptyFilter: true}, KindDML},
		{`{"dropDatabase":1}`, RuleDangerous, Config{Version: RulesVersion, ForbidDangerous: true}, KindDDL},
		{`{"mapReduce":"users","out":"result"}`, RuleDangerous, Config{Version: RulesVersion, ForbidDangerous: true}, KindDDL},
		{`{"delete":"users","deletes":[{"q":{"$where":"true"},"limit":1}]}`, RuleWhere, Config{Version: RulesVersion, ForbidWhere: true}, KindDML},
		{`{"createUser":"u","pwd":"p"}`, RuleAdminCommand, Config{Version: RulesVersion, ForbidAdminCommand: true}, KindDDL},
		{`{"drop":"users"}`, RuleDropCollection, Config{Version: RulesVersion, ForbidDropCollection: true}, KindDDL},
	}
	for _, tc := range cases {
		t.Run(tc.rule+tc.text, func(t *testing.T) {
			// DBA 硬底线不可关闭，和这里验证的可配置开关分开统计。
			if kind, findings, err := Check(tc.text, Config{Version: RulesVersion}); err != nil || len(nonDBAFindings(findings)) != 0 || kind != tc.kind {
				t.Fatalf("disabled rule: kind=%d, findings=%+v, error=%v", kind, findings, err)
			}
			for _, level := range []Level{LevelError, LevelWarn, LevelObserve} {
				cfg := tc.cfg
				cfg.Levels = map[string]string{tc.rule: string(level)}
				kind, all, err := Check(tc.text, cfg)
				if err != nil || kind != tc.kind {
					t.Fatalf("level=%s: kind=%d, findings=%+v, error=%v", level, kind, all, err)
				}
				// DBA 硬底线替代普通规则开关：始终 error 级、不可降级。
				if tc.rule == RuleAdminCommand || tc.rule == RuleDropCollection {
					if len(all) != 1 || !all[0].RequiresDBAApproval || all[0].Level != LevelError {
						t.Fatalf("level=%s: DBA baseline missing: %+v", level, all)
					}
					continue
				}
				findings := nonDBAFindings(all)
				if len(findings) != 1 || findings[0].Rule != tc.rule || findings[0].Level != level {
					t.Fatalf("level=%s: kind=%d, findings=%+v, error=%v", level, kind, findings, err)
				}
				if (Blocked(findings) != nil) != (level == LevelError) {
					t.Fatalf("wrong blocking behavior for %s", level)
				}
			}
		})
	}
}

func TestReviewUsesBSONValuesAndExactFields(t *testing.T) {
	if _, findings, err := Check(`{"find":"users","sort":{"a":1},"limit":{"$numberInt":"5"}}`, Config{Version: RulesVersion, Mode: ModeQuery, QueryForbidNoLimit: true}); err != nil || len(findings) != 0 {
		t.Fatalf("BSON integer limit ignored: findings=%+v, error=%v", findings, err)
	}
	parsed, err := Parse(`{"findAndModify":"users","query":{"a":1},"update":{"$set":{"a":2}}}`)
	if err != nil || parsed.Coll != "users" || parsed.Name != "findandmodify" || parsed.Kind != KindDML {
		t.Fatalf("command metadata inconsistent: %+v, %v", parsed, err)
	}
	if _, ok := parsed.Lookup("QUERY"); ok || parsed.Has("Query") {
		t.Fatal("field lookup must respect exact server spelling")
	}
}

func TestSharedReadOnlyAllowlist(t *testing.T) {
	for _, text := range []string{
		`{"find":"users","filter":{"a":1},"limit":5}`,
		`{"aggregate":"users","pipeline":[{"$lookup":{"from":"x","pipeline":[{"$match":{"a":1}}],"as":"x"}},{"$facet":{"rows":[{"$limit":5}]}}]}`,
		`{"count":"users"}`, `{"distinct":"users","key":"a"}`,
		`{"explain":{"find":"users","filter":{"a":1}}}`,
		`{"listCollections":1}`, `{"listIndexes":"users"}`,
		`{"collStats":"users"}`, `{"collstats":"users"}`, `{"dbStats":1}`, `{"dbstats":1}`,
		`{"ping":1}`, `{"hello":1}`, `{"isMaster":1}`, `{"ismaster":1}`,
		`{"buildInfo":1}`, `{"buildinfo":1}`, `{"serverStatus":1}`, `{"hostInfo":1}`,
		`{"connectionStatus":1}`, `{"whatsmyuri":1}`, `{"getParameter":"*"}`,
	} {
		t.Run(text, func(t *testing.T) {
			var doc bson.D
			if err := bson.UnmarshalExtJSON([]byte(text), false, &doc); err != nil {
				t.Fatal(err)
			}
			if err := mongodb.ValidateQuery(doc); err != nil {
				t.Fatalf("public query: %v", err)
			}
			if _, findings, err := Check(text, Config{Version: RulesVersion, Mode: ModeQuery}); err != nil || len(findings) != 0 {
				t.Fatalf("check query: findings=%+v, error=%v", findings, err)
			}
		})
	}
}

func nonDBAFindings(in []Finding) []Finding {
	out := make([]Finding, 0, len(in))
	for _, finding := range in {
		if !finding.RequiresDBAApproval {
			out = append(out, finding)
		}
	}
	return out
}
