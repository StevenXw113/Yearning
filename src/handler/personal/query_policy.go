package personal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"Yearning-go/src/engine"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"

	"engine/api"
)

const querySideCheckTimeout = 30 * time.Second

func checkQuerySide(parent context.Context, source *model.CoreDataSource, schema, command string) (string, error) {
	if err := parent.Err(); err != nil {
		return "", err
	}
	if source == nil {
		return "", errors.New("数据源为空")
	}
	required := model.ProductionAuditRequired(source)
	_, rule, rerr := factory.CheckDataSourceRuleSet(source)
	if rerr != nil {
		return queryAuditUnavailable(required, "规则集加载失败", rerr)
	}
	ctx, cancel := context.WithTimeout(parent, querySideCheckTimeout)
	defer cancel()
	return checkQueryPolicy(ctx, source, schema, command,
		func(int) (*engine.AuditRole, error) { return rule, nil },
		func(ctx context.Context, req *api.CheckRequest) (*api.CheckReply, error) {
			client, err := calls.Client()
			if err != nil {
				return nil, err
			}
			return client.Check(ctx, req)
		})
}
func checkQueryPolicy(ctx context.Context, source *model.CoreDataSource, schema, command string,
	load func(int) (*engine.AuditRole, error), check func(context.Context, *api.CheckRequest) (*api.CheckReply, error)) (string, error) {
	if source == nil {
		return "", errors.New("数据源为空")
	}
	rule, err := load(source.RuleId)
	if err != nil {
		return "", fmt.Errorf("查询规则加载失败: %w", err)
	}
	if rule == nil {
		return "", errors.New("查询规则为空")
	}
	wire, err := calls.DataSourceToAPI(source)
	if err != nil {
		return "", err
	}
	rep, err := check(ctx, &api.CheckRequest{
		Sql: command, Schema: schema, Source: wire,
		Lang: model.C.General.Lang, RuleSet: engine.AuditRoleToAPI(rule), Mode: engine.CheckModeQuery,
	})
	if err != nil {
		return "", fmt.Errorf("查询规则审核不可用: %w", err)
	}
	if rep == nil || !rep.Ok {
		msg := "查询侧审核不通过"
		if rep != nil && rep.GetError() != "" {
			msg = rep.GetError()
		}
		return "", errors.New(msg)
	}
	var notes []string
	for _, r := range rep.Records {
		if r.GetLevel() == 1 {
			return "", errors.New("查询侧规则拦截：" + r.GetError())
		}
		if r.GetError() != "" {
			notes = append(notes, r.GetError())
		}
	}
	return strings.Join(notes, "；"), nil
}
func queryAuditUnavailable(required bool, stage string, err error) (string, error) {
	if err == nil {
		return "", nil
	}
	if required {
		return "", fmt.Errorf("生产数据源%s，已阻断查询：%w", stage, err)
	}
	return stage + "，未做查询侧规则审核：" + err.Error(), nil
}
