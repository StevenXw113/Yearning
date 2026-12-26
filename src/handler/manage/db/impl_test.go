package db

import (
	"net/http"
	"testing"

	"Yearning-go/src/model"
)

func TestValidateRuleSetBinding(t *testing.T) {
	mysql := "mysql"
	valid := model.CoreRules{ID: 7, Dialect: mysql, Scope: "data_source", Definition: model.JSON(`{"dialect":"mysql","scope":"data_source","rules":[]}`)}
	def := valid
	def.DefaultKey = &mysql
	mongo := model.CoreRules{ID: 7, Dialect: "mongodb", Scope: "data_source", Definition: model.JSON(`{"dialect":"mongodb","scope":"data_source","rules":[{"id":"mongo.collection.drop","enabled":true,"level":"error"}]}`)}
	for _, action := range []string{"create", "edit"} {
		for _, tc := range []struct {
			name     string
			kind, id int
			row      *model.CoreRules
			ok       bool
		}{
			{"SQL default", 0, 0, &def, true},
			{"custom SQL", 0, 7, &valid, true},
			{"custom MongoDB", model.DBTypeMongoDB, 7, &mongo, true},
			{"default by id", 0, 7, &def, false},
			{"custom as default", 0, 0, &valid, false},
			{"invalid default", 0, 0, &model.CoreRules{ID: 7, Dialect: mysql, Scope: "data_source", DefaultKey: &mysql, Definition: model.JSON(`null`)}, false},
			{"missing", 0, 7, nil, false},
			{"negative", 0, -1, &valid, false},
			{"no dialect", 0, 7, &model.CoreRules{ID: 7, Scope: "data_source"}, false},
			{"wrong scope", 0, 7, &model.CoreRules{ID: 7, Dialect: mysql, Scope: "global"}, false},
			{"wrong dialect", 0, 7, &mongo, false},
			{"bad SQL definition", 0, 7, &model.CoreRules{ID: 7, Dialect: mysql, Scope: "data_source", Definition: model.JSON(`{}`)}, false},
			{"missing MongoDB definition", model.DBTypeMongoDB, 7, &model.CoreRules{ID: 7, Dialect: "mongodb", Scope: "data_source"}, false},
			{"bad MongoDB definition", model.DBTypeMongoDB, 7, &model.CoreRules{ID: 7, Dialect: "mongodb", Scope: "data_source", Definition: model.JSON(`{}`)}, false},
		} {
			t.Run(action+"/"+tc.name, func(t *testing.T) {
				src := model.CoreDataSource{SourceId: "demo", DBType: tc.kind, RuleId: tc.id}
				if tc.kind == model.DBTypeMongoDB {
					src.Connection = mongoConfig("admin")
				}
				store := sourceHarness(t, model.CoreDataSource{SourceId: "demo", DBType: tc.kind})
				store.rule = tc.row
				resp := sourceRequest(t, http.MethodPost, sourceBody(t, action, src))
				if (responseCode(t, resp) == 1200) != tc.ok || (store.writes != 0) != tc.ok {
					t.Fatalf("writes=%d response=%s", store.writes, resp.Body)
				}
			})
		}
	}
}
