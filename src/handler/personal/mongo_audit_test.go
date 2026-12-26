package personal

import (
	"testing"

	"Yearning-go/src/model"
	"engine/api"
	"gorm.io/gorm"
)

func TestQueryPlanMissingPolicyBlocksEveryEnvironment(t *testing.T) {
	querySecurityDB(t, func(tx *gorm.DB) { tx.AddError(gorm.ErrRecordNotFound) })
	for _, env := range []string{"test", "production", "staging"} {
		src := &model.CoreDataSource{EnvironmentTag: env, DBType: model.DBTypeMongoDB}
		if note, err := checkQuerySide(t.Context(), src, "db", "explain"); err == nil || note != "" {
			t.Errorf("%s query allowed without policy: %q", env, note)
		}
	}
}

func TestReadDispatchReloadsMongoPolicyAndKeepsPlatformLimit(t *testing.T) {
	oldGeneral := model.C.General
	oldOther := model.GloOther.Swap(&model.Other{Limit: 7})
	t.Cleanup(func() { model.C.General = oldGeneral; model.GloOther.Store(oldOther) })
	model.C.General.RpcAddr = autoTaskEngineURL
	model.C.General.RpcTLSCA, model.C.General.RpcTLSCert, model.C.General.RpcTLSKey = "", "", ""
	src := &model.CoreDataSource{DBType: model.DBTypeMongoDB, SourceId: "read", IsQuery: 1, Connection: &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: "fixture.invalid", Port: 27017, AuthDB: "admin"}}}
	row := submissionPolicy(t, "mongodb", &api.AuditRole{MongoRules: api.MongoRules{MongoQueryForbidNoFilter: true}})
	querySecurityDB(t, func(tx *gorm.DB) { *tx.Statement.Dest.(*model.CoreRules) = row; tx.RowsAffected = 1 })
	read := func() error {
		_, err := readThroughEngine(t.Context(), src, "reader", "app", `{"find":"products"}`)
		return err
	}
	for _, custom := range []bool{false, true} {
		if custom {
			row = submissionPolicy(t, "mongodb", &api.AuditRole{MongoRules: api.MongoRules{MongoQueryForbidNoLimit: true}})
			src.RuleId, row.ID, row.DefaultKey = 9, 9, nil
		}
		if err := read(); err != nil {
			t.Fatal(err)
		}
		select {
		case req := <-queryDispatches:
			if req.Limit != 7 || req.RuleSet == nil || req.RuleSet.MongoQueryForbidNoFilter == custom || req.RuleSet.MongoQueryForbidNoLimit != custom {
				t.Fatal("read policy or platform limit changed")
			}
		default:
			t.Fatal("no engine read")
		}
	}
	row.Definition = nil
	if err := read(); err == nil || len(queryDispatches) != 0 {
		t.Fatal("invalid custom policy reached engine")
	}
}
