package mongocheck

const (
	RuleDropCollection   = "MongoForbidDropCollection"
	RuleRenameCollection = "MongoForbidRenameCollection"
)

func init() {
	Register(collectionOperation{RuleDropCollection, "drop", func(c Config) bool { return c.ForbidDropCollection }})
	Register(collectionOperation{RuleRenameCollection, "renamecollection", func(c Config) bool { return c.ForbidRenameCollection }})
}

type collectionOperation struct {
	name, command string
	enabled       func(Config) bool
}

func (r collectionOperation) Name() string      { return r.name }
func (r collectionOperation) Desc() string      { return "禁止集合操作 " + r.command }
func (collectionOperation) Category() Category  { return CategorySecurity }
func (collectionOperation) Modes() []Mode       { return []Mode{ModeWrite} }
func (collectionOperation) DefaultLevel() Level { return LevelError }
func (r collectionOperation) Check(cfg Config, cmd *Command) []Finding {
	if cmd.Name != r.command || !r.enabled(cfg) {
		return nil
	}
	return []Finding{{Rule: r.name, RuleID: RuleID(r.name), Level: cfg.Level(r), Message: "检测到集合操作 " + r.command}}
}
