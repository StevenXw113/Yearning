package api

import "strings"

// EngineDescriptor describes implemented capabilities, not an instance's permissions.
type EngineDescriptor struct {
	DefaultPort           int      `json:"default_port"`
	CustomRulesForChanges bool     `json:"custom_rules_for_changes"`
	DBType                int      `json:"db_type"`
	Kind                  string   `json:"kind"`
	Name                  string   `json:"name"`
	Language              string   `json:"language"`
	Resource              string   `json:"resource"`
	ChangeTypes           []int32  `json:"change_types"`
	Query                 bool     `json:"query"`
	Check                 bool     `json:"check"`
	Execute               bool     `json:"execute"`
	Indexes               bool     `json:"indexes"`
	Recovery              string   `json:"recovery"`
	AffectUnit            string   `json:"affect_unit"`
	OnlineSchemaChange    bool     `json:"online_schema_change"`
	ObjectTabs            []string `json:"object_tabs"`
	Explain               bool     `json:"explain"`
}

var engineDescriptors = []EngineDescriptor{
	{DBType: 0, Kind: "mysql", DefaultPort: 3306, Name: "MySQL", Language: "sql", Resource: "table", ChangeTypes: []int32{0, 1}, Query: true, Check: true, Execute: true, Indexes: true, Recovery: "binlog", AffectUnit: "row", ObjectTabs: []string{"fields", "indexes", "definition", "constraints", "overview"}, Explain: true, OnlineSchemaChange: true},
	{DBType: 1, Kind: "postgres", DefaultPort: 5432, Name: "PostgreSQL", Language: "sql", Resource: "table", ChangeTypes: []int32{0, 1}, Query: true, Check: true, Execute: true, Indexes: true, Recovery: "none", AffectUnit: "row", ObjectTabs: []string{"fields", "indexes", "definition", "constraints", "overview"}, Explain: true},
	{DBType: 2, Kind: "mongodb", DefaultPort: 27017, Name: "MongoDB", Language: "json", Resource: "collection", ChangeTypes: []int32{0, 1}, Query: true, Check: true, Execute: true, Indexes: true, Recovery: "manual_review", AffectUnit: "document", ObjectTabs: []string{"fields", "indexes", "options", "overview"}},
	{DBType: 3, Kind: "redis", DefaultPort: 6379, Name: "Redis", Language: "redis", Resource: "key", ChangeTypes: []int32{1}, Query: true, Check: true, Execute: true, Indexes: false, Recovery: "manual_review", AffectUnit: "key", ObjectTabs: []string{"key", "preview"}},
	{DBType: 4, Kind: "doris", DefaultPort: 9030, Name: "Doris", Language: "sql", Resource: "table", ChangeTypes: []int32{0, 1}, Query: true, Check: true, Execute: true, Indexes: true, Recovery: "none", AffectUnit: "row", ObjectTabs: []string{"fields", "indexes", "definition", "partitions", "properties"}, Explain: true},
	{DBType: DBTypeHBase, Kind: "hbase", DefaultPort: 9090, CustomRulesForChanges: true, Name: "HBase", Language: "json", Resource: "table", ChangeTypes: []int32{0, 1}, Query: true, Check: true, Execute: true, Recovery: "none", AffectUnit: "row", ObjectTabs: []string{"fields"}},
}

func cloneDescriptor(d EngineDescriptor) EngineDescriptor {
	d.ObjectTabs = append([]string(nil), d.ObjectTabs...)
	d.ChangeTypes = append([]int32{}, d.ChangeTypes...)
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
