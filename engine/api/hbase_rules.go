package api

import (
	"fmt"
	"reflect"
	"strings"
)

// Change operations require an explicit grant, scoped allowlists and a dedicated gateway.
type HBaseRules struct {
	// Only query checks support severity overrides. Grants, allowlists and masking are mandatory.
	RuleLevels map[string]string `json:"RuleLevel,omitempty"`

	AllowDropTable       bool   `json:"HBaseAllowDropTable,omitempty"`
	AllowTruncateTable   bool   `json:"HBaseAllowTruncateTable,omitempty"`
	AllowDropFamily      bool   `json:"HBaseAllowDropFamily,omitempty"`
	AllowModifyFamily    bool   `json:"HBaseAllowModifyFamily,omitempty"`
	AllowCreateNamespace bool   `json:"HBaseAllowCreateNamespace,omitempty"`
	AllowModifyNamespace bool   `json:"HBaseAllowModifyNamespace,omitempty"`
	AllowDropNamespace   bool   `json:"HBaseAllowDropNamespace,omitempty"`
	AllowGrant           bool   `json:"HBaseAllowGrant,omitempty"`
	AllowRevoke          bool   `json:"HBaseAllowRevoke,omitempty"`
	AllowSetBalancer     bool   `json:"HBaseAllowSetBalancer,omitempty"`
	AllowSetNormalizer   bool   `json:"HBaseAllowSetNormalizer,omitempty"`
	AllowedPrincipals    string `json:"HBaseAllowedPrincipals,omitempty"`
	AllowedNamespaces    string `json:"HBaseAllowedNamespaces,omitempty"`
	AllowedClusters      string `json:"HBaseAllowedClusters,omitempty"`
	AllowPut             bool   `json:"HBaseAllowPut,omitempty"`
	AllowDeleteVersion   bool   `json:"HBaseAllowDeleteVersion,omitempty"`
	AllowCreateTable     bool   `json:"HBaseAllowCreateTable,omitempty"`
	AllowAddFamily       bool   `json:"HBaseAllowAddFamily,omitempty"`
	ForbidScan           bool   `json:"HBaseForbidScan"`
	RequireLimit         bool   `json:"HBaseRequireLimit"`
	MaxScanRows          int    `json:"HBaseMaxScanRows"`
	MinPrefixBytes       int    `json:"HBaseMinPrefixBytes"`
	MaxColumns           int    `json:"HBaseMaxColumns"`
	AllowedTables        string `json:"HBaseAllowedTables"`
	AllowedFamilies      string `json:"HBaseAllowedFamilies"`
	ForceMask            bool   `json:"HBaseForceMask"`
}

const (
	HBaseMaxRows     = 100
	HBaseMaxColumns  = 16
	HBaseMaxKeyBytes = 4096
)

// HasPolicy excludes severity overrides, which do not enable a check on their own.
func (r HBaseRules) HasPolicy() bool {
	r.RuleLevels = nil
	return !reflect.ValueOf(r).IsZero()
}

func (r HBaseRules) Validate() error {
	if len(r.RuleLevels) > 0 {
		if err := validateRuleNamespaceValue(reflect.ValueOf(r)); err != nil {
			return err
		}
	}
	if (r.AllowPut || r.AllowDeleteVersion || r.AllowCreateTable || r.AllowAddFamily || r.AllowDropTable || r.AllowTruncateTable || r.AllowDropFamily || r.AllowModifyFamily || r.AllowGrant || r.AllowRevoke) && (r.AllowedTables == "" || r.AllowedFamilies == "") {
		return fmt.Errorf("HBase 变更必须同时配置表和列族白名单")
	}
	if (r.AllowGrant || r.AllowRevoke) && r.AllowedPrincipals == "" {
		return fmt.Errorf("HBase ACL 变更必须配置用户白名单")
	}
	if (r.AllowCreateNamespace || r.AllowModifyNamespace || r.AllowDropNamespace) && r.AllowedNamespaces == "" {
		return fmt.Errorf("HBase namespace 管理必须配置命名空间白名单")
	}
	if (r.AllowSetBalancer || r.AllowSetNormalizer) && r.AllowedClusters == "" {
		return fmt.Errorf("HBase 集群管理必须配置集群 ID 白名单")
	}
	if r.MaxScanRows < 0 || r.MaxScanRows > HBaseMaxRows || r.MaxColumns < 0 || r.MaxColumns > HBaseMaxColumns || r.MinPrefixBytes < 0 || r.MinPrefixBytes > HBaseMaxKeyBytes {
		return fmt.Errorf("HBase 规则超出范围：扫描行数 0–100、投影列数 0–16、前缀字节 0–4096")
	}
	for _, list := range []struct {
		key, value string
		max        int
	}{
		{"HBaseAllowedPrincipals", r.AllowedPrincipals, 64},
		{"HBaseAllowedNamespaces", r.AllowedNamespaces, 50},
		{"HBaseAllowedClusters", r.AllowedClusters, 128},
		{"HBaseAllowedTables", r.AllowedTables, 128},
		{"HBaseAllowedFamilies", r.AllowedFamilies, 127},
	} {
		if list.value == "" {
			continue
		}
		seen := map[string]bool{}
		for name := range strings.SplitSeq(list.value, ",") {
			if list.key == "HBaseAllowedNamespaces" && (!hbaseNamespace.MatchString(name) || strings.EqualFold(name, "hbase") || name == "default") {
				return fmt.Errorf("无效的 HBase 管理命名空间")
			}
			if len(seen) >= 100 || seen[name] || len(name) > list.max || !ValidHBaseTable(name) {
				return fmt.Errorf("%s 仅接受最多 100 个逗号分隔、不重复的合法名称，不含空格或通配符", list.key)
			}
			seen[name] = true
		}
	}
	return nil
}
