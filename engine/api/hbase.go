package api

import (
	"errors"
	"net"
	"regexp"
	"strings"
)

const DBTypeHBase = 5
const HBaseReadOnly = "HBase 仅支持隔离环境只读查询，禁止变更"

type HBaseConnectionConfig struct {
	Address    string `json:"address"`
	Port       int    `json:"port"`
	Namespace  string `json:"namespace"`
	ProbeTable string `json:"probe_table"`
	Transport  string `json:"transport"`
	Protocol   string `json:"protocol"`
	AuthMode   string `json:"auth_mode"`
}

var hbaseNamespace = regexp.MustCompile(`^[A-Za-z0-9_]{1,128}$`)
var hbaseTable = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
var hbaseHost = regexp.MustCompile(`^[a-zA-Z0-9][A-Za-z0-9.-]{0,252}$`)

func ValidHBaseTable(name string) bool { return hbaseTable.MatchString(name) }
func (c *HBaseConnectionConfig) valid() bool {
	return c.Port > 0 && (net.ParseIP(c.Address) != nil || hbaseHost.MatchString(c.Address)) &&
		hbaseNamespace.MatchString(c.Namespace) && !strings.EqualFold(c.Namespace, "hbase") &&
		ValidHBaseTable(c.ProbeTable) && c.Protocol == "binary" && c.Transport == "buffered" && c.AuthMode == "simple"
}

// Simple Thrift sockets do not authenticate the client or negotiate TLS.
func (s *DataSource) ValidateHBase() error {
	if s == nil || s.Production || s.Ip != "" || s.Port != 0 || s.Username != "" || s.Password != "" || s.Ca != "" || s.Cert != "" || s.Key != "" || s.AuthDb != "" {
		return errors.New("HBase 只允许隔离测试网关，不支持生产源、公共地址、凭据或 TLS 参数")
	}
	return s.Connection.Validate("hbase")
}
