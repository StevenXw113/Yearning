package ruleset

import "encoding/json"

type Dialect string

const (
	DialectMySQL    Dialect = "mysql"
	DialectPostgres Dialect = "postgres"
	DialectMongoDB  Dialect = "mongodb"
	DialectRedis    Dialect = "redis"
	DialectHBase    Dialect = "hbase"
	DialectDoris    Dialect = "doris"
)

type Scope string

const ScopeDataSource Scope = "data_source"

type Level string

const (
	LevelError   Level = "error"
	LevelWarn    Level = "warn"
	LevelObserve Level = "observe"
)

type Settings struct {
	MaxAffectRows int `json:"max_affect_rows,omitzero"`
}

type Rule struct {
	ID      string          `json:"id"`
	Enabled bool            `json:"enabled"`
	Level   Level           `json:"level"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type Definition struct {
	Dialect  Dialect  `json:"dialect"`
	Scope    Scope    `json:"scope"`
	Settings Settings `json:"settings"`
	Rules    []Rule   `json:"rules"`
}

func (d Definition) Rule(id string) (Rule, bool) {
	for _, rule := range d.Rules {
		if rule.ID == id {
			return rule, true
		}
	}
	return Rule{}, false
}

func (d Definition) Enabled(id string) bool {
	rule, ok := d.Rule(id)
	return ok && rule.Enabled
}

func (d Definition) LevelOf(id string, fallback Level) Level {
	if rule, ok := d.Rule(id); ok && rule.Level != "" {
		return rule.Level
	}
	return fallback
}
