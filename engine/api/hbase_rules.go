package api

import (
	"fmt"
	"reflect"
	"slices"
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
	MaxScanCells         int    `json:"HBaseMaxScanCells,omitempty"`
	MaxPutValueBytes     int    `json:"HBaseMaxPutValueBytes,omitempty"`
	MaxFamilyVersions    int    `json:"HBaseMaxFamilyVersions,omitempty"`
	MaxFamilyTTLSeconds  int    `json:"HBaseMaxFamilyTTLSeconds,omitempty"`
	AllowedTables        string `json:"HBaseAllowedTables"`
	AllowedFamilies      string `json:"HBaseAllowedFamilies"`
	ForceMask            bool   `json:"HBaseForceMask"`
}

const (
	HBaseMaxRows       = 100
	HBaseMaxCells      = 1000
	HBaseMaxValueBytes = 64 << 10
	HBaseMaxColumns    = 16
	HBaseMaxKeyBytes   = 4096
)

// HBaseRuleLevels returns the allowed levels, default first. Only query
// checks can appear in the runtime RuleLevel override map.
func HBaseRuleLevels(id string) []string {
	switch id {
	case "HBaseForbidScan", "HBaseRequireLimit", "HBaseMaxScanRows", "HBaseMinPrefixBytes", "HBaseMaxColumns", "HBaseMaxScanCells":
		return []string{"error", "warn", "observe"}
	default:
		return []string{"error"}
	}
}

// HBaseRuleRange returns inclusive bounds for an enabled numeric rule.
// Zero in HBaseRules disables the limit; nonnumeric IDs have no range.
func HBaseRuleRange(id string) (int, int) {
	switch id {
	case "HBaseMaxScanRows":
		return 1, HBaseMaxRows
	case "HBaseMinPrefixBytes":
		return 1, HBaseMaxKeyBytes
	case "HBaseMaxColumns":
		return 1, HBaseMaxColumns
	case "HBaseMaxScanCells":
		return 1, HBaseMaxCells
	case "HBaseMaxPutValueBytes":
		return 1, HBaseMaxValueBytes
	case "HBaseMaxFamilyVersions":
		return 1, 10
	case "HBaseMaxFamilyTTLSeconds":
		return 60, 31536000
	default:
		return 0, 0
	}
}

type hbaseGrant struct {
	op, id   string
	enabled  bool
	requires []string
}

func (r HBaseRules) grants() []hbaseGrant {
	table := []string{"HBaseAllowedTables", "HBaseAllowedFamilies"}
	acl := []string{"HBaseAllowedTables", "HBaseAllowedFamilies", "HBaseAllowedPrincipals"}
	namespace := []string{"HBaseAllowedNamespaces"}
	cluster := []string{"HBaseAllowedClusters"}
	return []hbaseGrant{
		{"put", "HBaseAllowPut", r.AllowPut, table},
		{"delete_version", "HBaseAllowDeleteVersion", r.AllowDeleteVersion, table},
		{"create_table", "HBaseAllowCreateTable", r.AllowCreateTable, table},
		{"add_family", "HBaseAllowAddFamily", r.AllowAddFamily, table},
		{"drop_table", "HBaseAllowDropTable", r.AllowDropTable, table},
		{"truncate_table", "HBaseAllowTruncateTable", r.AllowTruncateTable, table},
		{"drop_family", "HBaseAllowDropFamily", r.AllowDropFamily, table},
		{"modify_family", "HBaseAllowModifyFamily", r.AllowModifyFamily, table},
		{"grant", "HBaseAllowGrant", r.AllowGrant, acl},
		{"revoke", "HBaseAllowRevoke", r.AllowRevoke, acl},
		{"create_namespace", "HBaseAllowCreateNamespace", r.AllowCreateNamespace, namespace},
		{"modify_namespace", "HBaseAllowModifyNamespace", r.AllowModifyNamespace, namespace},
		{"drop_namespace", "HBaseAllowDropNamespace", r.AllowDropNamespace, namespace},
		{"set_balancer", "HBaseAllowSetBalancer", r.AllowSetBalancer, cluster},
		{"set_normalizer", "HBaseAllowSetNormalizer", r.AllowSetNormalizer, cluster},
	}
}

// GrantFor returns the operation's rule ID and explicit grant, not a scope decision.
func (r HBaseRules) GrantFor(op string) (string, bool) {
	for _, g := range r.grants() {
		if g.op == op {
			return g.id, g.enabled
		}
	}
	return "", false
}

// HBaseRuleRequires lists the allowlist IDs required to enable the grant.
func HBaseRuleRequires(id string) []string {
	for _, g := range (HBaseRules{}).grants() {
		if g.id == id {
			return g.requires
		}
	}
	return nil
}

// ValidateHBaseAllowlist validates a supplied nonempty parameter independently
// of whether the corresponding rule is enabled. Never echo list contents.
func ValidateHBaseAllowlist(id, value string) error {
	var maxLen int
	switch id {
	case "HBaseAllowedPrincipals":
		maxLen = 64
	case "HBaseAllowedNamespaces":
		maxLen = 50
	case "HBaseAllowedClusters", "HBaseAllowedTables":
		maxLen = 128
	case "HBaseAllowedFamilies":
		maxLen = 127
	default:
		return fmt.Errorf("未知的 HBase 白名单规则 %q", id)
	}
	if value == "" {
		return fmt.Errorf("%s 白名单不能为空", id)
	}
	seen := map[string]bool{}
	for name := range strings.SplitSeq(value, ",") {
		if id == "HBaseAllowedNamespaces" && (!hbaseNamespace.MatchString(name) || strings.EqualFold(name, "hbase") || name == "default") {
			return fmt.Errorf("%s 含无效的 HBase 管理命名空间", id)
		}
		if len(seen) >= 100 || seen[name] || len(name) > maxLen || !ValidHBaseTable(name) {
			return fmt.Errorf("%s 仅接受最多 100 个逗号分隔、不重复的合法名称，不含空格或通配符，每个名称最多 %d 字节", id, maxLen)
		}
		seen[name] = true
	}
	return nil
}

// HasPolicy excludes severity overrides, which do not enable a check on their own.
func (r HBaseRules) HasPolicy() bool {
	r.RuleLevels = nil
	return !reflect.ValueOf(r).IsZero()
}

func (r HBaseRules) Validate() error {
	for id, level := range r.RuleLevels {
		levels := HBaseRuleLevels(id)
		if len(levels) == 1 {
			return fmt.Errorf("unknown rule level key %q", id)
		}
		if !slices.Contains(levels, level) {
			return fmt.Errorf("invalid rule level %q for %s", level, id)
		}
	}
	for _, limit := range []struct {
		id    string
		value int
	}{
		{"HBaseMaxScanRows", r.MaxScanRows},
		{"HBaseMinPrefixBytes", r.MinPrefixBytes},
		{"HBaseMaxColumns", r.MaxColumns},
		{"HBaseMaxScanCells", r.MaxScanCells},
		{"HBaseMaxPutValueBytes", r.MaxPutValueBytes},
		{"HBaseMaxFamilyVersions", r.MaxFamilyVersions},
		{"HBaseMaxFamilyTTLSeconds", r.MaxFamilyTTLSeconds},
	} {
		if limit.value == 0 {
			continue
		}
		lo, hi := HBaseRuleRange(limit.id)
		if limit.value < lo || limit.value > hi {
			return fmt.Errorf("%s 超出范围：仅允许 0 或 %d–%d", limit.id, lo, hi)
		}
	}
	configured := map[string]bool{}
	for _, list := range []struct{ key, value string }{
		{"HBaseAllowedPrincipals", r.AllowedPrincipals},
		{"HBaseAllowedNamespaces", r.AllowedNamespaces},
		{"HBaseAllowedClusters", r.AllowedClusters},
		{"HBaseAllowedTables", r.AllowedTables},
		{"HBaseAllowedFamilies", r.AllowedFamilies},
	} {
		if list.value == "" {
			continue
		}
		if err := ValidateHBaseAllowlist(list.key, list.value); err != nil {
			return err
		}
		configured[list.key] = true
	}
	for _, g := range r.grants() {
		if !g.enabled {
			continue
		}
		for _, id := range g.requires {
			if !configured[id] {
				return fmt.Errorf("%s 必须配置白名单 %s", g.id, id)
			}
		}
	}
	return nil
}
