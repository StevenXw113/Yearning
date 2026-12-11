package mongocheck

import "encoding/json"

const (
	RuleRequireWritable        = "MongoRequireWritable"
	RuleRequireCollection      = "MongoRequireCollection"
	RuleRequireValidator       = "MongoRequireValidator"
	RuleForbidCappedCollection = "MongoForbidCappedCollection"
	RuleIndexCountLimit        = "MongoIndexCountLimit"
	RuleForbidCollectionScan   = "MongoForbidCollectionScan"
	RuleForbidBlockingSort     = "MongoForbidBlockingSort"
)

type runtimeRule struct {
	name, desc string
	category   Category
	modes      []Mode
	level      Level
}

func (r runtimeRule) Name() string        { return r.name }
func (r runtimeRule) Desc() string        { return r.desc }
func (r runtimeRule) Category() Category  { return r.category }
func (r runtimeRule) Modes() []Mode       { return r.modes }
func (r runtimeRule) DefaultLevel() Level { return r.level }

func init() {
	both := []Mode{ModeWrite, ModeQuery}
	write := []Mode{ModeWrite}
	for _, r := range []runtimeRule{
		{RuleRequireWritable, "运行时节点必须可写；拓扑未知时保留 UNKNOWN", CategorySecurity, write, LevelError},
		{RuleRequireCollection, "目标集合必须存在；权限不足不视为不存在", CategoryStructure, both, LevelWarn},
		{RuleRequireValidator, "预计最终集合必须启用严格且拒绝非法文档的验证器", CategoryStructure, write, LevelWarn},
		{RuleForbidCappedCollection, "禁止写入或变更为固定大小集合", CategoryStructure, write, LevelWarn},
		{RuleIndexCountLimit, "预计最终集合索引数量上限（0 = 不限制）", CategoryStructure, write, LevelWarn},
		{RuleForbidCollectionScan, "真实 queryPlanner 的获胜计划禁止 COLLSCAN", CategoryPerformance, both, LevelWarn},
		{RuleForbidBlockingSort, "真实 queryPlanner 的获胜计划禁止阻塞 SORT", CategoryPerformance, both, LevelWarn},
	} {
		Register(r)
	}
}

func (r runtimeRule) Check(cfg Config, cmd *Command) []Finding {
	enabled := false
	switch r.name {
	case RuleRequireWritable:
		enabled = cfg.RequireWritable
	case RuleRequireCollection:
		enabled = cfg.RequireCollection
	case RuleRequireValidator:
		enabled = cfg.RequireValidator
	case RuleForbidCappedCollection:
		enabled = cfg.ForbidCappedCollection
	case RuleIndexCountLimit:
		enabled = cfg.IndexCountLimit > 0
	case RuleForbidCollectionScan:
		enabled = cfg.ForbidCollectionScan
	case RuleForbidBlockingSort:
		enabled = cfg.ForbidBlockingSort
	}
	if !enabled {
		return nil
	}
	f := Finding{Rule: r.name, Level: cfg.Level(r), Status: "PASS", Message: r.desc}
	finish := func(status, reason string, evidence any) []Finding {
		f.Status, f.Reason = status, reason
		f.Evidence, _ = json.Marshal(evidence)
		if status == "UNKNOWN" {
			f.Message += "；事实未知：" + reason
		}
		if status == "FAIL" {
			f.Message += "；检查未通过：" + reason
		}
		return []Finding{f}
	}
	if cfg.Runtime == nil {
		return finish("UNKNOWN", "RUNTIME_NOT_PROBED", nil)
	}
	e := cfg.Runtime
	if r.name == RuleRequireValidator {
		if bypass, _ := cmd.Lookup("bypassDocumentValidation"); bypass == true {
			return finish("FAIL", "DOCUMENT_VALIDATION_BYPASSED", e.FinalMetadata)
		}
	}
	switch r.name {
	case RuleRequireWritable:
		if e.Runtime.Status != "known" || e.Runtime.Writable == nil {
			return finish("UNKNOWN", e.Runtime.Reason, e.Runtime)
		}
		if !*e.Runtime.Writable {
			return finish("FAIL", "NODE_NOT_WRITABLE", e.Runtime)
		}
		return finish("PASS", "", e.Runtime)
	case RuleRequireCollection:
		if cmd.Coll == "" || cmd.Name == "create" {
			return finish("NOT_APPLICABLE", "NO_EXISTING_COLLECTION_REQUIRED", nil)
		}
		if len(e.CurrentMetadata) == 0 || e.CurrentMetadata[0].Status == "unknown" {
			return finish("UNKNOWN", "COLLECTION_METADATA_UNAVAILABLE", e.CurrentMetadata)
		}
		if e.CurrentMetadata[0].Status == "absent" {
			return finish("FAIL", "COLLECTION_ABSENT", e.CurrentMetadata)
		}
		return finish("PASS", "", e.CurrentMetadata)
	case RuleRequireValidator, RuleForbidCappedCollection, RuleIndexCountLimit:
		if len(e.FinalMetadata) == 0 {
			return finish("NOT_APPLICABLE", "NO_COLLECTION_TARGET", nil)
		}
		for _, c := range e.FinalMetadata {
			if c.Status == "unknown" {
				return finish("UNKNOWN", c.Reason, e.FinalMetadata)
			}
			if c.Status == "absent" || c.Type == "view" {
				continue
			}
			opts := document(c.Options)
			switch r.name {
			case RuleRequireValidator:
				validator := field(opts, "validator")
				valid := validator != nil
				// ExtJSON is decoded into BSON, preserving whether the validator is empty.
				v := extJSON(validator)
				if len(v) == 0 || string(v) == "{}" {
					valid = false
				}
				action, level := field(opts, "validationAction"), field(opts, "validationLevel")
				if action != nil && action != "error" || level != nil && level != "strict" {
					valid = false
				}
				if !valid {
					return finish("FAIL", "STRICT_VALIDATOR_REQUIRED", e.FinalMetadata)
				}
			case RuleForbidCappedCollection:
				if field(opts, "capped") == true {
					return finish("FAIL", "CAPPED_COLLECTION", e.FinalMetadata)
				}
			case RuleIndexCountLimit:
				if c.IndexStatus != "known" {
					return finish("UNKNOWN", c.Reason, e.FinalMetadata)
				}
				if len(c.Indexes) > cfg.IndexCountLimit {
					return finish("FAIL", "FINAL_INDEX_COUNT_EXCEEDED", e.FinalMetadata)
				}
			}
		}
		return finish("PASS", "", e.FinalMetadata)
	case RuleForbidCollectionScan, RuleForbidBlockingSort:
		applicable := false
		for _, p := range e.Plans {
			if p.Status == "not_applicable" {
				continue
			}
			applicable = true
			if p.Status != "known" {
				return finish("UNKNOWN", p.Reason, e.Plans)
			}
			if r.name == RuleForbidCollectionScan && p.CollectionScan {
				return finish("FAIL", "WINNING_PLAN_COLLSCAN", e.Plans)
			}
			if r.name == RuleForbidBlockingSort && p.BlockingSort {
				return finish("FAIL", "WINNING_PLAN_BLOCKING_SORT", e.Plans)
			}
		}
		if !applicable {
			if len(e.Plans) == 0 {
				return finish("UNKNOWN", "PLAN_NOT_PROBED", e.Plans)
			}
			return finish("NOT_APPLICABLE", "COMMAND_HAS_NO_SELECTION_PLAN", e.Plans)
		}
		return finish("PASS", "", e.Plans)
	}
	return nil
}
