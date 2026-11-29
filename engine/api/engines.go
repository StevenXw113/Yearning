package api

import "strings"

// EngineDescriptor describes implemented capabilities, not an instance's permissions.
type EngineDescriptor struct {
	ConnectionVersion int     `json:"connection_version"`
	RulesVersion      int     `json:"rules_version"`
	DBType            int     `json:"db_type"`
	Kind              string  `json:"kind"`
	Name              string  `json:"name"`
	Language          string  `json:"language"`
	Resource          string  `json:"resource"`
	ChangeTypes       []int32 `json:"change_types"`
	Query             bool    `json:"query"`
	Check             bool    `json:"check"`
	Execute           bool    `json:"execute"`
	Indexes           bool    `json:"indexes"`
	Recovery          string  `json:"recovery"`
	AffectUnit        string  `json:"affect_unit"`
}

var engineDescriptors = []EngineDescriptor{
	{0, 0, 0, "mysql", "MySQL", "sql", "table", []int32{0, 1}, true, true, true, true, "binlog", "row"},
	{0, 0, 1, "postgres", "PostgreSQL", "sql", "table", []int32{0, 1}, true, true, true, true, "none", "row"},
	{1, 1, 2, "mongodb", "MongoDB", "json", "collection", []int32{0, 1}, true, true, true, true, "manual_review", "document"},
	{1, 1, 3, "redis", "Redis", "redis", "key", []int32{1}, true, true, true, false, "manual_review", "key"},
	{0, 0, 4, "doris", "Doris", "sql", "table", []int32{0, 1}, true, true, true, true, "none", "row"},
}

func cloneDescriptor(d EngineDescriptor) EngineDescriptor {
	d.ChangeTypes = append([]int32(nil), d.ChangeTypes...)
	return d
}

func EngineByKind(kind string) (EngineDescriptor, bool) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	for _, d := range engineDescriptors {
		if d.Kind == kind {
			return cloneDescriptor(d), true
		}
	}
	return EngineDescriptor{}, false
}

func EngineByDBType(dbType int) (EngineDescriptor, bool) {
	for _, d := range engineDescriptors {
		if d.DBType == dbType {
			return cloneDescriptor(d), true
		}
	}
	return EngineDescriptor{}, false
}

func Engines() []EngineDescriptor {
	out := make([]EngineDescriptor, 0, len(engineDescriptors))
	for _, d := range engineDescriptors {
		out = append(out, cloneDescriptor(d))
	}
	return out
}
