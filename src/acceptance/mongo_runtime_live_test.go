package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"engine/api"
	"engine/ruleset"
)

func TestMongoRuntimeDeployedLive(t *testing.T) {
	config, base := os.Getenv("YEARNING_ACCEPTANCE_CONFIG"), os.Getenv("YEARNING_ACCEPTANCE_URL")
	if config == "" {
		t.Skip("dedicated deployed application required")
	}
	if !strings.HasPrefix(base, "http://127.0.0.1:") {
		t.Fatal("loopback test deployment required")
	}
	model.DBNew(config)
	nonce := fmt.Sprintf("%x", time.Now().UnixNano())
	actor := "pv011_" + nonce
	if err := model.CreateAccount(&model.CoreAccount{Username: actor, RealName: actor, Password: factory.DjangoEncrypt(nonce, string(factory.GetRandom()))}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		model.DB().Where("username = ?", actor).Delete(&model.CoreGrained{})
		model.DB().Where("username = ?", actor).Delete(&model.CoreAccount{})
	}()
	tpl := model.CoreWorkflowTpl{Source: actor, Steps: factory.JsonStringify([]flow.Tpl{{Desc: "submit", Type: 0, Auditor: []string{actor}}, {Desc: "approve", Type: 1, Auditor: []string{"admin"}}})}
	if err := model.DB().Create(&tpl).Error; err != nil {
		t.Fatal(err)
	}
	defer model.DB().Delete(&tpl)
	var source model.CoreDataSource
	if err := model.DB().Where("db_type = 2 AND is_query IN (0,2)").First(&source).Error; err != nil {
		t.Fatal(err)
	}
	var targets []liveTarget
	b, err := os.ReadFile(os.Getenv("YEARNING_ACCEPTANCE_TARGETS"))
	if err != nil || json.Unmarshal(b, &targets) != nil {
		t.Fatal("dedicated targets required")
	}
	database := ""
	for _, target := range targets {
		if target.SourceID == source.SourceId {
			database = target.Database
		}
	}
	if database == "" {
		t.Fatal("MongoDB source is not an explicit acceptance target")
	}
	role := &api.AuditRole{MongoRules: api.MongoRules{MongoRequireWritable: true, MongoRequireCollection: true, MongoRequireValidator: true, MongoForbidCappedCollection: true, MongoIndexCountLimit: 4, MongoForbidCollectionScan: true, MongoForbidBlockingSort: true, RuleLevels: map[string]string{"MongoForbidCollectionScan": "error", "MongoRequireCollection": "error", "MongoRequireValidator": "error"}}}
	def := ruleset.MongoDefinitionFromAPI(role)
	ruleset.EnforceMongoDBAApprovalRules(&def)
	encoded, _ := json.Marshal(def)
	rule := model.CoreRules{Desc: actor, Dialect: "mongodb", Scope: string(ruleset.ScopeDataSource), Definition: encoded}
	if err := model.DB().Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	defer model.DB().Delete(&rule)
	source.ID, source.SourceId, source.Source, source.FlowID, source.RuleId = 0, actor, actor, int(tpl.ID), int(rule.ID)
	if err := model.DB().Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	defer model.DB().Delete(&source)
	group := model.CoreRoleGroup{GroupId: actor, Name: actor, Permissions: factory.JsonStringify(model.PermissionList{DDLSource: []string{actor}, DMLSource: []string{actor}, QuerySource: []string{actor}})}
	if err := model.DB().Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	defer model.DB().Delete(&group)
	if err := model.DB().Model(&model.CoreGrained{}).Where("username = ?", actor).Update("group", factory.JsonStringify([]string{actor})).Error; err != nil {
		t.Fatal(err)
	}
	token, err := factory.JwtAuth(factory.Token{Username: actor, RealName: actor})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := factory.JwtAuth(factory.Token{Username: "admin", RealName: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	r := &liveRun{t: t, url: base, actor: actor, token: token, admin: admin, nonce: nonce, http: &http.Client{Timeout: 75 * time.Second}, evidence: &liveEvidence{}}
	target := liveTarget{SourceID: actor, QueryID: actor, Database: database}
	name := "pv011_" + nonce
	created := false
	defer func() {
		if created {
			r.order(target, fmt.Sprintf(`{"drop":%q}`, name), 0, "native")
		}
	}()
	create := r.order(target, fmt.Sprintf(`{"create":%q,"validator":{"tenant":{"$type":"number"}}}`, name), 0, "native")
	created = true
	insert := r.order(target, fmt.Sprintf(`{"insert":%q,"documents":[{"_id":1,"tenant":1,"value":0}]}`, name), 1, "native")
	index := r.order(target, fmt.Sprintf(`{"createIndexes":%q,"indexes":[{"key":{"tenant":1},"name":"tenant_1"}]}`, name), 0, "native")
	update := r.order(target, fmt.Sprintf(`{"update":%q,"updates":[{"q":{"_id":1},"u":{"$inc":{"value":1}}}]}`, name), 1, "native")
	for _, order := range []model.CoreSqlOrder{create, insert, index, update} {
		var records []model.CoreSqlRecord
		if model.DB().Where("work_id = ?", order.WorkId).Find(&records).Error != nil || len(records) == 0 {
			t.Fatal("durable records missing")
		}
		evidence := false
		for _, record := range records {
			if len(record.Plan) == 0 {
				continue
			}
			var plan struct {
				Version       string
				Runtime       struct{ Status string }
				FinalMetadata []any `json:"final_metadata"`
			}
			var findings []api.Finding
			if json.Unmarshal(record.Plan, &plan) != nil || plan.Version != "mongo.runtime.v1" || plan.Runtime.Status != "known" || len(plan.FinalMetadata) != 1 || json.Unmarshal(record.Findings, &findings) != nil || len(findings) != 7 || len(record.RulesSnapshot) == 0 {
				t.Fatalf("audit contract incomplete for %s", order.WorkId)
			}
			for _, f := range findings {
				if f.Status == "UNKNOWN" || f.Status == "HIT" {
					t.Fatalf("unexpected evidence %s %+v", order.WorkId, f)
				}
			}
			evidence = true
		}
		if !evidence {
			t.Fatal("runtime evidence not persisted")
		}
	}
	client, err := calls.Client()
	if err != nil {
		t.Fatal(err)
	}
	wire, err := calls.DataSourceToAPI(&source)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := client.Read(context.Background(), &api.ReadRequest{Version: 1, Actor: actor, Source: wire, Schema: database, SQL: fmt.Sprintf(`{"find":%q,"filter":{"_id":1},"limit":1}`, name), RuleSet: role, Limit: 1})
	if err != nil || rep == nil || !rep.Ok || len(rep.Results) != 1 || len(rep.Results[0].Data) != 1 || fmt.Sprint(rep.Results[0].Data[0]["value"]) != "1" {
		t.Fatal("real write count differs from audit")
	}
	// A full scan must fail at submission without creating an order or changing data.
	label := actor + "_blocked"
	body, _ := json.Marshal(map[string]any{"source_id": actor, "data_base": database, "sql": fmt.Sprintf(`{"update":%q,"updates":[{"q":{"value":1},"u":{"$inc":{"value":1}}}]}`, name), "type": 1, "delay": "manual", "text": label, "ddl_method": "native"})
	req, _ := http.NewRequest(http.MethodPost, base+"/api/v2/common/post", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	response, err := r.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var reply struct{ Code int }
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&reply) != nil || reply.Code == 1200 {
		t.Fatal("full-scan submission was accepted")
	}
	var count int64
	if model.DB().Model(&model.CoreSqlOrder{}).Where("text = ?", label).Count(&count).Error != nil || count != 0 {
		t.Fatal("blocked submission persisted an order")
	}
	t.Logf("PV-011 deployed orders %s/%s/%s/%s: target value=1, seven rule findings and runtime/final metadata/rules snapshot persisted; blocked submission created no order", create.WorkId, insert.WorkId, index.WorkId, update.WorkId)
}
