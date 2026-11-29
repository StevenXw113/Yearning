package server

import (
	"context"
	"encoding/json"
	"fmt"

	"engine/api"
	"engine/internal/mongocheck"
	"engine/mongoconn"
	"engine/mongodb"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

// connectMongo uses the same URI, authentication and TLS options as metadata queries.
func connectMongo(ctx context.Context, ds *api.DataSource) (*mongo.Client, error) {
	if ds == nil {
		return nil, fmt.Errorf("数据源为空")
	}
	if err := ds.Connection.Validate("mongodb"); err != nil {
		return nil, err
	}
	c := ds.Connection.MongoDB
	return mongoconn.Open(ctx, mongoconn.Config{Address: c.Address, Port: c.Port, Username: ds.Username, Password: ds.Password, AuthDB: c.AuthDB, CA: ds.Ca, Cert: ds.Cert, Key: ds.Key})
}

// execMongo validates current policy and maps confirmed or uncertain execution outcomes.
// Snapshot compensation is returned only as a candidate requiring independent review.
func (e *Engine) execMongo(ctx context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
	cmd, err := mongodb.ParseCommand(req.Order.Sql)
	if err != nil {
		return &api.ExecReply{Ok: false, Error: "工单内容不是合法的 MongoDB 命令 JSON：" + err.Error()}, nil
	}
	// 执行前再过一遍硬保底（与提交时同一套）：提交到审批之间工单内容可能被改过
	if _, err := mongodb.Validate(cmd); err != nil {
		return &api.ExecReply{Ok: false, Error: err.Error()}, nil
	}
	_, findings, checkErr := mongocheck.Check(req.Order.Sql, mongocheck.ConfigFromAPI(req.Rules, mongocheck.ModeWrite))
	if checkErr != nil {
		return &api.ExecReply{Ok: false, Error: checkErr.Error()}, nil
	}
	if hit := mongocheck.Blocked(findings); hit != nil {
		return &api.ExecReply{Ok: false, Error: mongocheck.Messages(findings)}, nil
	}
	maxAffectRows := 0
	if req.Rules != nil {
		maxAffectRows = int(req.Rules.MongoMaxAffectRows)
	}

	client, err := connectMongo(ctx, req.Source)
	if err != nil {
		return &api.ExecReply{Ok: false, Error: "连接 MongoDB 失败: " + err.Error()}, nil
	}
	defer func() { _ = mongoconn.Close(context.Background(), client) }()

	// 注意（回归点）：createIndexes 的实时构建进度此前由主程序写 osc_info，
	// 引擎没有主程序的元数据库，这里不再挂 WatchIndexBuild 进度回传；
	// 索引构建完成与否仍由执行结果体现。见 design.md 语义核对第 4 条。
	out, err := mongodb.Execute(ctx, client, req.Order.DataBase, cmd, maxAffectRows)
	return mongoExecutionReply(req.Order.Sql, req.Order.DataBase, out, err), nil
}

// mongoExecutionReply retains outcome even when a write returns an error.
func mongoExecutionReply(command, database string, out mongodb.Outcome, err error) *api.ExecReply {
	state := string(out.State)
	switch out.State {
	case mongodb.StateNotExecuted:
		state = "not_started"
	case mongodb.StateUncertain:
		state = "unknown"
	}
	rep := &api.ExecReply{Ok: err == nil && state == "succeeded", ExecutionState: state, AffectedKnown: out.AffectedKnown, AffectUnit: "document"}
	if out.Affected >= 0 {
		rep.Affected = uint64(out.Affected)
	} else {
		rep.AffectedKnown = false
	}
	status := "执行失败"
	if rep.Ok {
		status = "已执行"
	} else if state == "partial" {
		status = "部分执行"
	} else if state == "unknown" {
		status = "结果未知"
	}
	rec := &api.Record{Sql: command, Status: status, ExecutionState: state, Affected: rep.Affected, AffectedKnown: rep.AffectedKnown, AffectUnit: rep.AffectUnit, Error: out.Warning}
	if err != nil {
		rep.Error = err.Error()
		rec.Error = err.Error()
		rec.Level = 1
	}
	if rep.Ok && len(out.Rollback) > 0 {
		// Snapshot compensation has no isolation guarantee and requires independent review.
		plan := struct {
			Version  int      `json:"version"`
			Kind     string   `json:"kind"`
			Database string   `json:"database"`
			Mode     string   `json:"mode"`
			Commands []string `json:"commands"`
			Warning  string   `json:"warning"`
		}{1, "mongodb", database, "manual_review", out.Rollback, "快照与写入非事务；执行前必须核对当前数据并重新审批"}
		encoded, _ := json.Marshal(plan)
		rep.RecoveryPlan = string(encoded)
	}
	rep.Records = []*api.Record{rec}
	return rep
}
