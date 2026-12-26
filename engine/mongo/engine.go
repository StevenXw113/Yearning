package mongo

import (
	"context"
	"errors"
	"strings"

	"engine/api"
	"engine/internal/mongocheck"
	"engine/mongodb"
	"engine/mongoguard"

	"go.mongodb.org/mongo-driver/v2/bson"
	driver "go.mongodb.org/mongo-driver/v2/mongo"
)

type Mode = mongocheck.Mode

const (
	ModeWrite = mongocheck.ModeWrite
	ModeQuery = mongocheck.ModeQuery
)

type Finding = mongocheck.Finding

type Level = mongocheck.Level

const (
	LevelError   = mongocheck.LevelError
	LevelWarn    = mongocheck.LevelWarn
	LevelObserve = mongocheck.LevelObserve
)

type Input struct {
	Command  string
	Database string
	Mode     Mode
}

type Order struct {
	Command  string
	Database string
}

type Decision struct {
	Evidence *mongocheck.Evidence
	Allowed  bool
	Findings []Finding
	Error    error
}

type Result struct {
	Ok       bool
	Affected int64
	Rollback []string
	Warning  string
	Status   string
	Error    error
}

type Engine struct {
	client *driver.Client
}

func New(client *driver.Client) *Engine {
	return &Engine{client: client}
}

// Execute rechecks the compiled policy immediately before the write.
func (e *Engine) Execute(ctx context.Context, order Order, rules *api.AuditRole) (Result, error) {
	decision, err := e.Audit(ctx, Input{Command: order.Command, Database: order.Database, Mode: ModeWrite}, rules)
	if err != nil {
		return Result{Status: "failed", Error: err}, nil
	}
	if decision.Error != nil {
		return Result{Status: "failed", Error: decision.Error}, nil
	}
	if !decision.Allowed {
		var msgs []string
		for _, finding := range decision.Findings {
			msgs = append(msgs, finding.Message)
		}
		return Result{Status: "blocked", Error: errors.New(strings.Join(nonEmptyStrings(msgs), "；"))}, nil
	}

	cmd, err := mongoguard.Parse(order.Command)
	if err != nil {
		return Result{Status: "failed", Error: err}, nil
	}
	if _, err := mongodb.Validate(cmd); err != nil {
		return Result{Status: "failed", Error: err}, nil
	}
	out, err := mongodb.Execute(ctx, e.client, order.Database, cmd, int(rules.MongoMaxAffectRows))
	if err != nil {
		return Result{Status: "failed", Error: err}, nil
	}
	return Result{Ok: true, Affected: out.Affected, Rollback: out.Rollback, Warning: out.Warning, Status: "executed"}, nil
}

func (e *Engine) Query(ctx context.Context, input Input) (bson.M, error) {
	cmd, err := mongoguard.Parse(input.Command)
	if err != nil {
		return nil, err
	}
	if _, err := mongoguard.ValidateQuery(cmd); err != nil {
		return nil, err
	}
	var raw bson.M
	if err := e.client.Database(input.Database).RunCommand(ctx, cmd).Decode(&raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (e *Engine) Audit(ctx context.Context, input Input, rules *api.AuditRole) (Decision, error) {
	if err := api.ValidateRules("mongodb", rules); err != nil {
		return Decision{Error: err}, err
	}
	mode := ModeWrite
	if strings.EqualFold(strings.TrimSpace(string(input.Mode)), string(ModeQuery)) {
		mode = ModeQuery
	}
	cfg := mongocheck.ConfigFromAPI(rules, mode)
	_, findings, err := mongocheck.Check(input.Command, cfg)
	if err != nil {
		return Decision{Allowed: false, Error: err}, nil
	}
	cmd, _ := mongocheck.Parse(input.Command)
	if mode == ModeQuery {
		query, err := mongodb.QueryDocument(mustDocument(input.Command))
		if err != nil {
			return Decision{Error: err}, nil
		}
		cmd = mongocheck.FromDocument(query)
	}
	cfg.Runtime = mongocheck.Probe(ctx, e.client, input.Database, cmd)
	_, findings, err = mongocheck.Check(input.Command, cfg)
	if err != nil {
		return Decision{Error: err}, nil
	}
	decision := Decision{Findings: findings}
	decision.Evidence = cfg.Runtime
	decision.Allowed = mongocheck.Blocked(findings) == nil
	return decision, nil
}

func mustDocument(text string) bson.D { d, _ := mongoguard.Parse(text); return d }

func nonEmptyStrings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, value := range in {
		if strings.TrimSpace(value) != "" {
			out = append(out, value)
		}
	}
	return out
}

func Messages(findings []Finding) string { return mongocheck.Messages(findings) }

func Severity(findings []Finding) int {
	return mongocheck.Severity(findings)
}

func Blocked(findings []Finding) *Finding { return mongocheck.Blocked(findings) }
