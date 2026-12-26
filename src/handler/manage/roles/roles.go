package roles

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"engine/api"
	"engine/ruleset"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func SuperRolesList(c yee.Context) (err error) {
	var rules []model.CoreRules
	if err := model.DB().Order("id").Find(&rules).Error; err != nil {
		return ruleError(c, err)
	}
	var rows []ruleSetRefRow
	if err := model.DB().Model(model.CoreDataSource{}).Select("rule_id, source, db_type").Order("source").Scan(&rows).Error; err != nil {
		return ruleError(c, err)
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(mergeRuleSetRefs(rules, rows)))
}

// ruleSetRefRow 是 core_data_sources 里一条「数据源 → 规则集」引用的扫描载体。
type ruleSetRefRow struct {
	DBType int
	RuleID uint
	Source string
}

// ruleSetWithRefs 在规则集上追加引用面:管理员修改/删除规则集前,先看到影响哪些数据源。
type ruleSetWithRefs struct {
	model.CoreRules
	RefCount   int      `json:"ref_count"`
	RefSources []string `json:"ref_sources"`
}

// mergeRuleSetRefs 把引用行聚合进规则集列表:保持输入顺序,悬空引用(指向已删
// 规则集)忽略,无引用的 RefSources 输出空数组而非 null(与前端契约一致)。
func mergeRuleSetRefs(rules []model.CoreRules, rows []ruleSetRefRow) []ruleSetWithRefs {
	refs := make(map[uint][]string, len(rules))
	defaults := make(map[string]uint)
	for _, r := range rules {
		if r.DefaultKey != nil {
			defaults[*r.DefaultKey] = r.ID
		}
	}
	for _, r := range rows {
		id := r.RuleID
		if id == 0 {
			e, ok := api.EngineByDBType(r.DBType)
			if !ok {
				continue
			}
			id = defaults[e.Kind]
		}
		if id > 0 {
			refs[id] = append(refs[id], r.Source)
		}
	}
	out := make([]ruleSetWithRefs, 0, len(rules))
	for _, r := range rules {
		item := ruleSetWithRefs{CoreRules: r, RefSources: []string{}}
		if len(refs[r.ID]) > 0 {
			item.RefSources = refs[r.ID]
			item.RefCount = len(refs[r.ID])
		}
		out = append(out, item)
	}
	return out
}

func ruleError(c yee.Context, err error) error {
	return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(err.Error()))
}

func readStrict(c yee.Context, dst any) error {
	raw, err := readRuleJSON(c)
	if err != nil {
		return err
	}
	return jsonv2.Unmarshal(raw, dst, jsonv2.RejectUnknownMembers(true))
}

// Decode the original document before trusting any client-supplied metadata.
func readRuleSet(c yee.Context) (*model.CoreRules, error) {
	// A write DTO intentionally omits the managed ownership key and references.
	var input struct {
		ID         uint       `json:"id"`
		Version    uint       `json:"version"`
		Desc       string     `json:"desc"`
		Dialect    string     `json:"dialect"`
		Scope      string     `json:"scope"`
		Definition model.JSON `json:"definition"`
	}
	if err := readStrict(c, &input); err != nil {
		return nil, err
	}
	row := model.CoreRules{ID: input.ID, Version: input.Version, Desc: input.Desc, Dialect: input.Dialect, Scope: input.Scope, Definition: input.Definition}
	if err := normalizeDataSourceRuleSet(&row); err != nil {
		return nil, err
	}
	return &row, nil
}

func createCustomPolicy(c yee.Context, row *model.CoreRules, note string) error {
	row.Desc = strings.TrimSpace(row.Desc)
	if row.ID != 0 || row.DefaultKey != nil || row.Version != 0 || row.Desc == "" {
		return ruleError(c, errors.New("新建规则集需要名称，且不能指定 ID、版本或默认标识"))
	}
	row.Version = 1
	err := model.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(row).Error; err != nil {
			return err
		}
		return writeRuleSetHistory(tx, row.ID, nil, row, operatorName(c), note)
	})
	if err != nil {
		return ruleError(c, err)
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(row))
}

func SuperRolesAdd(c yee.Context) error {
	row, err := readRuleSet(c)
	if err != nil {
		return ruleError(c, err)
	}
	return createCustomPolicy(c, row, "新增规则集")
}

var errVersion = errors.New("规则集已变更，请刷新后重试")

func SuperRoleDelete(c yee.Context) error {
	var input struct {
		ID      uint `json:"id"`
		Version uint `json:"version"`
	}
	if err := readStrict(c, &input); err != nil || input.ID == 0 || input.Version == 0 {
		return ruleError(c, errors.New("缺少有效的规则集 ID 或版本"))
	}
	err := model.DB().Transaction(func(tx *gorm.DB) error {
		var before model.CoreRules
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&before, input.ID).Error; err != nil {
			return err
		}
		if before.DefaultKey != nil {
			return errors.New("系统默认规则集不可删除")
		}
		if before.Version != input.Version {
			return errVersion
		}
		var used []string
		if err := tx.Model(model.CoreDataSource{}).Where("rule_id = ?", input.ID).Pluck("source", &used).Error; err != nil {
			return err
		}
		if len(used) > 0 {
			return fmt.Errorf(i18n.DefaultLang.Load(i18n.ERR_RULE_SET_IN_USE), strings.Join(used, "、"))
		}
		result := tx.Where("id = ? AND version = ? AND default_key IS NULL", before.ID, before.Version).Delete(&model.CoreRules{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errVersion
		}
		return writeRuleSetHistory(tx, input.ID, &before, nil, operatorName(c), "删除规则集")
	})
	if err != nil {
		return ruleError(c, err)
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_RULE_SET_DELETE)))
}

// Trust only the stored row for ownership. Version checks are repeated in SQL
// to avoid losing an intervening update between this read and the write.
func prepareRuleUpdate(before, next *model.CoreRules) error {
	if before.ID != next.ID || before.Dialect != next.Dialect || before.Scope != next.Scope || next.DefaultKey != nil {
		return errors.New("不能修改规则集所属类型或作用域")
	}
	if before.Version != next.Version || before.Version == 0 {
		return errVersion
	}
	next.Desc = strings.TrimSpace(next.Desc)
	if next.Desc == "" || before.DefaultKey != nil && next.Desc != before.Desc {
		return errors.New("规则集名称不能为空，系统默认规则集不可改名")
	}
	next.DefaultKey = before.DefaultKey
	next.Version++
	return nil
}

func SuperRoleUpdate(c yee.Context) error {
	next, err := readRuleSet(c)
	if err != nil {
		return ruleError(c, err)
	}
	before, err := loadRuleSetRecord(next.ID)
	if err != nil {
		return ruleError(c, err)
	}
	if err := prepareRuleUpdate(before, next); err != nil {
		return ruleError(c, err)
	}
	def, err := ruleSetExportFromRule(next)
	if err != nil {
		return ruleError(c, err)
	}
	// An empty editor state must not erase a populated policy. Explicitly
	// disabled rules are valid, as is rolling back to an empty initial policy.
	if len(def.Rules) == 0 {
		old, err := ruleset.DecodeStrict(before.Definition)
		if err != nil || len(old.Rules) > 0 {
			return ruleError(c, errors.New("不能用空列表覆盖已有规则，请逐项停用"))
		}
	}
	if err := replacePolicy(before, next, operatorName(c), "更新规则集"); err != nil {
		return ruleError(c, err)
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_RULE_IS_UPDATED)))
}

func SuperRoleHistory(c yee.Context) error {
	id, err := requestedRuleID(c)
	if err != nil {
		return ruleError(c, err)
	}
	var list []struct {
		ID          uint   `json:"id"`
		RuleID      uint   `json:"rule_id"`
		Operator    string `json:"operator"`
		Note        string `json:"note"`
		CreatedAt   string `json:"created_at"`
		CanRollback bool   `json:"can_rollback"`
	}
	if err := model.DB().Model(model.CoreRuleSetHistory{}).Select("id, rule_id, operator, note, created_at, COALESCE(JSON_TYPE(`before`) = 'OBJECT', FALSE) AS can_rollback").Where("rule_id = ?", id).Order("id desc").Limit(50).Find(&list).Error; err != nil {
		return ruleError(c, err)
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(list))
}

// SuperRoleRollback 把规则集恢复到某条历史记录的变更前状态（回滚返回恢复后的规则集，
// 便于前端直接刷新），并再记一条历史 —— 回滚本身同样可追溯、可再回滚。
func SuperRoleRollback(c yee.Context) error {
	var input struct {
		ID      uint `json:"id"`
		Version uint `json:"version"`
	}
	if err := readStrict(c, &input); err != nil || input.ID == 0 || input.Version == 0 {
		return ruleError(c, errors.New("缺少有效的历史记录 ID 或规则集版本"))
	}
	var h model.CoreRuleSetHistory
	if err := model.DB().First(&h, input.ID).Error; err != nil || h.RuleId == 0 {
		return ruleError(c, errors.New(i18n.DefaultLang.Load(i18n.ER_RULE_HISTORY_NOT_FOUND)))
	}
	next, err := restoreRuleSetFromHistory(h.Before)
	if err != nil {
		return ruleError(c, err)
	}
	if next.ID != h.RuleId {
		return ruleError(c, errors.New("历史快照与规则集不匹配"))
	}
	before, err := loadRuleSetRecord(h.RuleId)
	note := fmt.Sprintf("回滚到历史 #%d", h.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) && next.DefaultKey == nil && input.Version == next.Version && string(h.After) == "null" {
		// Only a deletion snapshot may bring back a removed custom policy.
		next.Version++
		err = model.DB().Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(next).Error; err != nil {
				return err
			}
			return writeRuleSetHistory(tx, next.ID, nil, next, operatorName(c), note)
		})
	} else if err == nil {
		if (before.DefaultKey == nil) != (next.DefaultKey == nil) {
			return ruleError(c, errors.New("不能改变默认策略归属"))
		}
		next.DefaultKey = nil
		next.Version = input.Version
		if err := prepareRuleUpdate(before, next); err != nil {
			return ruleError(c, err)
		}
		err = replacePolicy(before, next, operatorName(c), note)
	}
	if err != nil {
		return ruleError(c, err)
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(next))
}

// loadRuleSetRecord 读取规则集当前行，供回滚时记录变更前状态。
func loadRuleSetRecord(ruleId uint) (*model.CoreRules, error) {
	if ruleId == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var rule model.CoreRules
	if err := model.DB().Where("id = ?", ruleId).First(&rule).Error; err != nil {
		return nil, err
	}
	return &rule, nil
}

func restoreRuleSetFromHistory(raw model.JSON) (*model.CoreRules, error) {
	var row model.CoreRules
	if err := jsonv2.Unmarshal(raw, &row, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	if row.ID == 0 || row.Version == 0 {
		return nil, errors.New("没有可回滚的变更前快照")
	}
	if err := normalizeDataSourceRuleSet(&row); err != nil {
		return nil, err
	}
	return &row, nil
}

func replacePolicy(before, next *model.CoreRules, operator, note string) error {
	return model.DB().Transaction(func(tx *gorm.DB) error {
		result := tx.Model(model.CoreRules{}).Where("id = ? AND version = ?", before.ID, before.Version).Updates(map[string]any{
			"desc": next.Desc, "definition": next.Definition, "version": next.Version,
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errVersion
		}
		return writeRuleSetHistory(tx, next.ID, before, next, operator, note)
	})
}

func writeRuleSetHistory(tx *gorm.DB, ruleId uint, before, after *model.CoreRules, operator, note string) error {
	b, err := json.Marshal(before)
	if err != nil {
		return err
	}
	a, err := json.Marshal(after)
	if err != nil {
		return err
	}
	return tx.Create(&model.CoreRuleSetHistory{
		RuleId: ruleId, Before: b, After: a, Operator: operator, Note: note,
		CreatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}).Error
}

// operatorName 取当前登录用户名；解析失败留痕为 unknown，不阻断变更本身。
func operatorName(c yee.Context) string {
	if u := new(factory.Token).JwtParse(c).Username; u != "" {
		return u
	}
	return "unknown"
}
