package personal

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/customrule"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"context"
	"engine/api"
	"strings"
	"time"
)

func readThroughEngine(ctx context.Context, source *model.CoreDataSource, actor, schema, command string) (*api.ReadReply, error) {
	wire, err := calls.DataSourceToAPI(source)
	if err != nil {
		return nil, err
	}
	_, rule, err := factory.CheckDataSourceRuleSet(source)
	if err != nil {
		return nil, err
	}
	client, err := calls.Client()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	rep, err := client.Read(ctx, &api.ReadRequest{Version: api.DataSourceContractVersion, Actor: actor, SQL: command, Schema: schema, Source: wire, RuleSet: engine.AuditRoleToAPI(rule), Limit: model.GloOther.Load().Limit, Lang: model.C.General.Lang})
	if err != nil {
		return rep, err
	}
	if rep == nil || !rep.Ok {
		return rep, calls.CombineReplyErr(rep, nil)
	}
	if model.TestChangeExempt(source) {
		notes := []string{}
		if rep.Audit != "" {
			notes = append(notes, rep.Audit)
		}
		for _, hit := range customrule.Review(command, customrule.Enabled(), source) {
			notes = append(notes, hit.Error)
		}
		rep.Audit = strings.Join(notes, "；")
	}
	return rep, nil
}
