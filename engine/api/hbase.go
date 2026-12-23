package api

import (
	"errors"
	"net"
	"regexp"
	"strings"
)

const DBTypeHBase = 5
const HBaseReadOnly = "HBase 只读源禁止变更"

type HBaseConnectionConfig struct {
	ClusterID  string `json:"cluster_id,omitempty"`
	Access     string `json:"access,omitempty"`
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
	if c.Port <= 0 || (net.ParseIP(c.Address) == nil && !hbaseHost.MatchString(c.Address)) || !hbaseNamespace.MatchString(c.Namespace) || strings.EqualFold(c.Namespace, "hbase") {
		return false
	}
	if c.Access == "admin" {
		if c.ProbeTable != "" || c.Protocol != "admin-v1" || c.Transport != "mtls" {
			return false
		}
	} else if (c.Access != "" && c.Access != "ddl" && c.Access != "dml") || !ValidHBaseTable(c.ProbeTable) || c.Protocol != "binary" {
		return false
	}
	if c.Transport == "mtls" {
		return ValidHBaseTable(c.ClusterID) && (c.AuthMode == "simple" || c.AuthMode == "kerberos")
	}
	return c.Transport == "buffered" && c.AuthMode == "simple" && c.ClusterID == ""
}

// Key material is provisioned on the engine and gateway, never in a source.
func (s *DataSource) ValidateHBase() error {
	if s == nil || s.Ip != "" || s.Port != 0 || s.Username != "" || s.Password != "" || s.Ca != "" || s.Cert != "" || s.Key != "" || s.AuthDb != "" {
		return errors.New("HBase 不允许公共地址、凭据或证书字段")
	}
	if err := s.Connection.Validate("hbase"); err != nil {
		return err
	}
	if s.Production != (s.Connection.HBase.AuthMode == "kerberos") {
		return errors.New("HBase 生产源必须且仅可使用 Kerberos + mTLS 专用网关")
	}
	return nil
}

// Accepts never treats an omitted access profile as writable.
func (c *HBaseConnectionConfig) Accepts(orderType int32) bool {
	return c != nil && ((c.Access == "ddl" || c.Access == "admin") && orderType == 0 || c.Access == "dml" && orderType == 1)
}
