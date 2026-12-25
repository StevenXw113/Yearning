package mongocheck

// RuleDropCollection 禁止 drop / renameCollection 集合
const RuleDropCollection = "MongoForbidDropCollection"

var dropCollectionRule = forbidDropCollection{}

func init() { Register(dropCollectionRule) }

type forbidDropCollection struct{}

func (forbidDropCollection) Name() string        { return RuleDropCollection }
func (forbidDropCollection) Desc() string        { return "禁止 drop / renameCollection 集合" }
func (forbidDropCollection) Category() Category  { return CategorySecurity }
func (forbidDropCollection) Modes() []Mode       { return []Mode{ModeWrite} }
func (forbidDropCollection) DefaultLevel() Level { return LevelError }

func (r forbidDropCollection) Check(cfg Config, cmd *Command) []Finding {
	if !cfg.ForbidDropCollection {
		return nil
	}
	switch cmd.Name {
	case "drop", "renamecollection":
		id := "mongo.collection.drop"
		if cmd.Name == "renamecollection" {
			id = "mongo.collection.rename"
		}
		return []Finding{{
			Rule:    RuleDropCollection,
			RuleID:  id,
			Level:   cfg.Level(r),
			Message: "检测到 drop / renameCollection 集合操作",
		}}
	}
	return nil
}
