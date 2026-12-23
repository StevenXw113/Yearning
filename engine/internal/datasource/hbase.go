package datasource

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"engine/api"
	"engine/internal/hbase"
	model "engine/internal/sourceconn"
	"engine/ruleset"
)

// Unsupported capabilities (SQL sessions, ruleset definitions, AI, indexes)
// inherit the fail-closed implementation, never a SQL fallback.
type hbaseEngine struct{ rejected }

func init()                                      { register(api.DBTypeHBase, hbaseEngine{}) }
func (hbaseEngine) Kind() string                 { return "hbase" }
func (hbaseEngine) DBType() int                  { return api.DBTypeHBase }
func (hbaseEngine) RuleDialect() ruleset.Dialect { return ruleset.DialectHBase }
func (hbaseEngine) Policy() Policy {
	return Policy{Query: FlavorHBase, Retry: RetryByEvidence, ApprovalBinding: true, SupportsDDL: true}
}
func (hbaseEngine) ValidateChange(s *model.CoreDataSource, _ string) error {
	if err := (hbaseEngine{}).ValidateConnection(s); err != nil {
		return err
	}
	if s.Connection.HBase.Access == "" {
		return errors.New(api.HBaseReadOnly)
	}
	return nil
}
func (hbaseEngine) RequiresDBAApproval(string) (bool, error) {
	return true, nil
}
func (hbaseEngine) ValidateConnection(s *model.CoreDataSource) error {
	if s == nil {
		return errors.New("HBase 数据源为空")
	}
	return (&api.DataSource{Connection: s.Connection, Production: s.Production, Ip: s.IP, Port: int32(s.Port), Username: s.Username, Password: s.Password, Ca: s.CAFile, Cert: s.Cert, Key: s.KeyFile, AuthDb: s.AuthDatabase}).ValidateHBase()
}
func (e hbaseEngine) TestConnection(ctx context.Context, s *model.CoreDataSource, _ string) error {
	if err := e.ValidateConnection(s); err != nil {
		return err
	}
	cfg := s.Connection.HBase
	if cfg.Access == "admin" {
		return hbase.ProbeAdmin(ctx, cfg)
	}
	// Listing is ACL-filtered and needs no administrative descriptor access.
	names, err := hbase.Tables(ctx, cfg, cfg.Namespace)
	if err != nil {
		return err
	}
	if !slices.Contains(names, cfg.ProbeTable) {
		return errors.New("HBase 探测表不可见，请核对命名空间、表名和读取权限")
	}
	return nil
}
func (hbaseEngine) ListDatabases(_ context.Context, s *model.CoreDataSource, hide bool) ([]string, error) {
	ns := s.Connection.HBase.Namespace
	if hide && slices.Contains(excludeDbList(s), ns) {
		return []string{}, nil
	}
	return []string{ns}, nil
}
func (hbaseEngine) ListCollections(ctx context.Context, s *model.CoreDataSource, ns string) ([]string, error) {
	cfg := s.Connection.HBase
	if cfg.Access == "admin" && ns == cfg.Namespace {
		return []string{}, nil
	}
	return hbase.Tables(ctx, cfg, ns)
}
func (e hbaseEngine) QueryTreeDatabases(ctx context.Context, s *model.CoreDataSource) ([]map[string]any, error) {
	names, err := e.ListDatabases(ctx, s, true)
	return treeNodes(names, "Schema", false, e.DBType()), err
}
func (e hbaseEngine) QueryTreeCollections(ctx context.Context, s *model.CoreDataSource, ns string) ([]map[string]any, error) {
	names, err := e.ListCollections(ctx, s, ns)
	return treeNodes(names, "Table", true, e.DBType()), err
}
func (hbaseEngine) TableFields(ctx context.Context, s *model.CoreDataSource, ns, table string) ([]FieldInfo, error) {
	families, err := hbase.Families(ctx, s.Connection.HBase, ns, table)
	if err != nil {
		return nil, err
	}
	fields := []FieldInfo{{Field: "RowKey", Type: "binary", Key: "ROW"}}
	for _, f := range families {
		info := FieldInfo{Field: string(f.Name), Type: "column family"}
		if f.MaxVersions != nil {
			info.Comment = fmt.Sprintf("maxVersions=%d", *f.MaxVersions)
		}
		if f.TimeToLive != nil {
			info.Extra = fmt.Sprintf("TTL=%d", *f.TimeToLive)
		}
		fields = append(fields, info)
	}
	return fields, nil
}
func (e hbaseEngine) ObjectTabs() []string {
	d, _ := api.EngineByDBType(e.DBType())
	return d.ObjectTabs
}
func (e hbaseEngine) InspectObject(ctx context.Context, s *model.CoreDataSource, r ObjectRequest) (*ObjectDetail, error) {
	if err := objectSupported(e, r); err != nil {
		return nil, err
	}
	return objectStructure(ctx, e, s, r)
}
func (hbaseEngine) Read(ctx context.Context, _ *model.CoreDataSource, r *api.ReadRequest) (*api.QueryResult, error) {
	return hbase.Read(ctx, r)
}
