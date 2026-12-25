package dbengine

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"Yearning-go/src/model"
	"engine/api"
	"engine/dba"
	"engine/mongodb"
)

var ErrTestApprovalOnly = errors.New("此操作受引擎强制保护，测试数据源不支持直接执行，未发起审批")

const (
	riskLow = 1 + iota
	riskMedium
	riskHigh
	riskCritical
)

// Only bounded display metadata is public; SQL, plans, Redis keys, connection
// details and custom expressions are never copied into the order summary.
type riskSnapshot struct {
	Version     int              `json:"version"`
	Policy      model.RiskPolicy `json:"policy"`
	RuleID      int              `json:"rule_id"`
	RulesDigest string           `json:"rules_digest"`
	Hits        []string         `json:"hits,omitempty"`
	Objects     []string         `json:"objects,omitempty"`
	Reasons     []string         `json:"reasons,omitempty"`
	Impact      *uint64          `json:"impact,string"`
	Unit        string           `json:"unit"`
	Production  bool             `json:"production"`
	RequiresDBA bool             `json:"requires_dba"`
}

func addHint(list *[]string, value string, limit int) {
	if value != "" && utf8.RuneCountInString(value) <= 128 && len(*list) < limit && !slices.Contains(*list, value) {
		*list = append(*list, value)
	}
}

// The check protocol has both modern estimates and legacy AffectRows. Zero
// without an explicit known flag is not evidence that no data will change.
func estimate(r *api.Record) (uint64, bool) {
	if r.AffectedKnown {
		return r.Affected, true
	}
	if r.AffectRows > 0 && r.AffectUnit == "" {
		return uint64(r.AffectRows), true
	}
	for _, f := range r.Findings {
		if f.RuleID == "PostgresWriteEstimate" && (f.Status == "PASS" || f.Status == "HIT") && f.Estimated && f.Actual != nil && *f.Actual >= 0 && *f.Actual < math.MaxUint64 {
			return uint64(math.Ceil(*f.Actual)), true
		}
	}
	return 0, false
}

// AssessChange is shared by preview, submission and SQL revision. The caller
// provides the exact rule set and records of the server-side review.
func AssessChange(order *model.CoreSqlOrder, src *model.CoreDataSource, rules *api.AuditRole, custom []model.CoreCustomRule, records, hits []*api.Record) error {
	p := model.GloOther.Load().RiskPolicy.Defaults()
	if !p.Valid() || rules == nil || len(records) == 0 {
		return errors.New("缺少有效的风险策略、审核规则或审核结果")
	}
	engine := For(src.DBType)
	required, err := engine.RequiresDBAApproval(order.SQL)
	if err != nil {
		return err
	}
	exempt := model.TestChangeExempt(src) && !order.NeedsDBAInput
	s := riskSnapshot{Version: 1, Policy: p, RuleID: src.RuleId, Production: model.ProtectedSource(src), RequiresDBA: required, Unit: "row"}
	level := riskLow
	raise := func(l int, reason string) { level = max(level, l); addHint(&s.Reasons, reason, 16) }
	if s.Production {
		raise(riskMedium, "production")
	}
	switch order.ChangeCategory {
	case "ADMIN":
		raise(riskHigh, "admin")
	case "SCHEMA":
		raise(riskMedium, "schema")
	}
	for _, op := range strings.Split(strings.ToUpper(order.ChangeOperation), " / ") {
		switch {
		case strings.HasPrefix(op, "DROP"), strings.HasPrefix(op, "TRUNCATE"), op == "FLUSHALL", op == "FLUSHDB":
			raise(riskCritical, "destructive")
		case op == "DELETE", op == "DEL", op == "UNLINK", op == "REPLACE":
			raise(riskMedium, "delete")
		}
	}
	switch engine.Kind() {
	case "mongodb":
		s.Unit = "document"
		if cmd, e := mongodb.ParseCommand(order.SQL); e == nil && !mongodb.IsAdmin(cmd) {
			addHint(&s.Objects, mongodb.CommandCollection(cmd), 8)
		}
	case "redis":
		s.Unit = "key"
	case "mysql", "postgres", "doris":
		for _, obj := range dba.SQLChangeObjects(engine.Kind(), order.SQL) {
			addHint(&s.Objects, obj, 8)
		}
	}
	if order.ChangeCategory != "DATA" {
		s.Unit = "object"
	}
	var total uint64
	known, hasEstimate := true, false
	finding := func(id, status, risk, action string) {
		if status == "PASS" || status == "NOT_APPLICABLE" {
			return
		}
		addHint(&s.Hits, id, 24)
		switch strings.ToUpper(risk) {
		case "CRITICAL":
			raise(riskCritical, "finding")
		case "HIGH":
			raise(riskHigh, "finding")
		}
		if status == "UNKNOWN" {
			raise(riskMedium, "uncertain")
		}
		if action == "REQUIRE_APPROVAL" {
			raise(riskHigh, "finding")
			s.RequiresDBA = true
		}
	}
	for _, r := range records {
		if r == nil {
			return errors.New("缺少审核记录")
		}
		if engine.Kind() != "redis" {
			addHint(&s.Objects, r.Table, 8)
		}
		addHint(&s.Hits, r.RuleID, 24)
		for _, id := range r.RuleIDs {
			addHint(&s.Hits, id, 24)
		}
		for _, f := range r.Findings {
			finding(f.RuleID, f.Status, f.Risk, f.Action)
		}
		for _, f := range r.DorisFindings {
			finding(f.RuleID, f.Status, f.Risk, f.Action)
		}
		if r.Level == 2 {
			raise(riskMedium, "warning")
		}
		if r.RequiresDBAApproval {
			s.RequiresDBA = true
			if !r.AffectedKnown && r.AffectRows == 0 && len(r.Findings) == 0 {
				continue
			}
		}
		if r.Level == 1 && !r.RequiresDBAApproval || r.Level == 0 && r.Error != "" {
			raise(riskHigh, "blocked")
		}
		n, ok := estimate(r)
		if !ok || r.AffectUnit != "" && r.AffectUnit != s.Unit {
			known = false
			continue
		}
		hasEstimate = true
		if n > math.MaxUint64-total {
			known = false
			total = math.MaxUint64
		} else {
			total += n
		}
	}
	for _, h := range hits {
		addHint(&s.Hits, h.RuleID, 24)
		raise(riskMedium, "warning")
	}
	if known && hasEstimate {
		s.Impact = &total
	} else {
		raise(riskMedium, "unknown")
	}
	if total >= p.Critical {
		raise(riskCritical, "criticalVolume")
	} else if total >= p.High {
		raise(riskHigh, "highVolume")
	}
	if s.RequiresDBA {
		raise(riskHigh, "baseline")
	}
	if !exempt && (!model.ProtectedSource(src) || model.ConflictingTestSource(src)) && level >= p.DBAFrom {
		s.RequiresDBA = true
		raise(level, "policy")
	}
	// Keep the effective engine rules private. Store identifiers, severity and
	// fingerprints rather than duplicating admin-provided regexes in each order.
	type customRule struct {
		ID            uint
		Level, Digest string
	}
	var enabled []customRule
	for _, r := range custom {
		enabled = append(enabled, customRule{r.ID, r.Level, fmt.Sprintf("%x", sha256.Sum256([]byte(r.Pattern)))})
	}
	evidence, err := json.Marshal(struct {
		Engine *api.AuditRole
		Custom []customRule
	}{rules, enabled})
	if err != nil {
		return err
	}
	s.RulesDigest = fmt.Sprintf("%x", sha256.Sum256(evidence))
	snapshot, err := json.Marshal(s)
	if err != nil {
		return err
	}
	order.ChangeReview = model.ChangeReview{RiskLevel: level, RiskSnapshot: snapshot, ReviewRules: evidence, TestExempt: exempt}
	order.RequiresDBAApproval = s.RequiresDBA
	return nil
}
