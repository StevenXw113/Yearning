// Package sourceconn contains engine-owned business datasource connections.
// Passwords are plaintext transport values; platform encryption stays in the host.
package sourceconn

import (
	"context"
	"engine/api"
)

// Data source IDs match the public engine catalog in engine/api/engines.go.
const (
	DBTypePostgreSQL = 1
	DBTypeMongoDB    = 2
	DBTypeRedis      = 3
	DBTypeDoris      = 4
)

type CoreDataSource struct {
	Production                                                            bool
	Context                                                               context.Context
	DBType                                                                int
	SourceId, IP, Username, Password, CAFile, Cert, KeyFile, AuthDatabase string
	ExcludeDbList, InsulateWordList                                       string
	Port                                                                  int
	Connection                                                            *api.ConnectionConfig
}

func FromAPI(s *api.DataSource) *CoreDataSource {
	d, _ := api.EngineByKind(s.Kind)
	return &CoreDataSource{Production: s.Production, DBType: d.DBType, SourceId: s.SourceID, IP: s.Ip, Port: int(s.Port), Username: s.Username, Password: s.Password, CAFile: s.Ca, Cert: s.Cert, KeyFile: s.Key, AuthDatabase: s.AuthDb, Connection: s.Connection, ExcludeDbList: s.ExcludeDbList, InsulateWordList: s.InsulateWordList}
}

// RequestContext carries the RPC deadline into native metadata helpers.
func (s *CoreDataSource) RequestContext() context.Context {
	if s != nil && s.Context != nil {
		return s.Context
	}
	return context.Background()
}
