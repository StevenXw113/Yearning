// Package governance owns v4 flow authorization. It never consults legacy source grants.
package governance

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Error struct {
	Status int
	Text   string
}

func (e *Error) Error() string { return e.Text }

func invalid(format string, args ...any) error {
	return &Error{Status: http.StatusUnprocessableEntity, Text: fmt.Sprintf(format, args...)}
}

var (
	ErrForbidden = &Error{Status: http.StatusForbidden, Text: "没有此操作的授权"}
	ErrNotFound  = &Error{Status: http.StatusNotFound, Text: "记录不存在或未授权访问"}
	ErrConflict  = &Error{Status: http.StatusConflict, Text: "记录已改变，请刷新后重试"}
)

func Models() []any {
	return []any{&model.V4Flow{}, &model.V4FlowMember{}, &model.V4FlowSnapshot{}, &model.V4FlowRun{}, &model.V4RunParticipant{}, &model.V4FlowEvent{}, &model.V4QueryGrant{}, &model.V4GovernanceEvent{}}
}

type User struct {
	Username   string `json:"username"`
	RealName   string `json:"real_name"`
	Role       string `json:"role"`
	Email      string `json:"email"`
	Department string `json:"department"`
}

// CurrentUser resolves a live account and role for every request, including old JWTs.
func CurrentUser(db *gorm.DB, username string) (User, error) {
	if username == "" {
		return User{}, ErrForbidden
	}
	var user User
	err := db.Model(&model.CoreAccount{}).Select("username, real_name, role, email, department").Where("username = ?", username).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return User{}, ErrForbidden
	}
	if err != nil {
		return User{}, err
	}
	if user.Username != username || (user.Role != model.RoleAdmin && user.Role != model.RoleMember) {
		return User{}, ErrForbidden
	}
	return user, nil
}

func requireAdmin(db *gorm.DB, actor string) error {
	u, err := CurrentUser(db, actor)
	if err != nil {
		return err
	}
	if u.Role != model.RoleAdmin {
		return ErrForbidden
	}
	return nil
}

type Flow struct {
	ID      uint `json:"id"`
	Version uint `json:"version"`
	model.FlowDefinition
}

func decodeFlow(row *model.V4Flow) (Flow, error) {
	var flow Flow
	if err := json.Unmarshal(row.Definition, &flow.FlowDefinition); err != nil {
		return flow, fmt.Errorf("decode flow definition: %w", err)
	}
	flow.ID, flow.Version = row.ID, row.Version
	if flow.Kind != row.Kind || flow.Enabled != row.Enabled {
		return Flow{}, errors.New("inconsistent flow definition")
	}
	return flow, nil
}

func ListFlows(db *gorm.DB, actor string) ([]Flow, error) {
	u, err := CurrentUser(db, actor)
	if err != nil {
		return nil, err
	}
	query := db.Where("archived = ?", false)
	if u.Role != model.RoleAdmin {
		query = query.Where("id IN (?)", db.Model(&model.V4FlowMember{}).Select("flow_id").Where("username = ?", actor))
	}
	var rows []model.V4Flow
	if err := query.Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]Flow, 0, len(rows))
	for i := range rows {
		flow, err := decodeFlow(&rows[i])
		if err != nil {
			return nil, err
		}
		if u.Role == model.RoleAdmin || definitionParticipant(&flow.FlowDefinition, actor) {
			result = append(result, flow)
		}
	}
	return result, nil
}

func GetFlow(db *gorm.DB, actor string, id uint) (Flow, error) {
	u, err := CurrentUser(db, actor)
	if err != nil {
		return Flow{}, err
	}
	if u.Role != model.RoleAdmin {
		var member model.V4FlowMember
		if err := db.Where("flow_id = ? AND username = ?", id, actor).First(&member).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return Flow{}, ErrNotFound
			}
			return Flow{}, err
		}
		if member.Username != actor {
			return Flow{}, ErrNotFound
		}
	}
	var row model.V4Flow
	if err := db.Where("id = ? AND archived = ?", id, false).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Flow{}, ErrNotFound
		}
		return Flow{}, err
	}
	return decodeFlow(&row)
}

func SaveFlow(db *gorm.DB, actor string, id uint, input Flow) (Flow, error) {
	var saved Flow
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		var row model.V4Flow
		var before model.JSON
		if id != 0 {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND archived = ?", id, false).First(&row).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrNotFound
				}
				return err
			}
			if input.Version == 0 || input.Version != row.Version {
				return ErrConflict
			}
			before = append(model.JSON{}, row.Definition...)
		}
		definition := input.FlowDefinition
		if err := validateDefinition(tx, &definition); err != nil {
			return err
		}
		encoded, err := json.Marshal(definition)
		if err != nil {
			return err
		}
		if id == 0 {
			row = model.V4Flow{Version: 1, Kind: definition.Kind, Enabled: definition.Enabled, Definition: encoded, CreatedBy: actor, UpdatedBy: actor}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&row).Where("version = ?", input.Version).Updates(map[string]any{
				"version": row.Version + 1, "kind": definition.Kind, "enabled": definition.Enabled, "definition": model.JSON(encoded), "updated_by": actor,
			})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrConflict
			}
			row.Version = input.Version + 1
		}
		if err := replaceMembers(tx, row.ID, &definition); err != nil {
			return err
		}
		saved = Flow{ID: row.ID, Version: row.Version, FlowDefinition: definition}
		action := "flow_updated"
		if id == 0 {
			action = "flow_created"
		}
		return tx.Create(&model.V4GovernanceEvent{Actor: actor, Action: action, Target: fmt.Sprintf("flow:%d", row.ID), Before: before, After: encoded}).Error
	})
	return saved, err
}

func ArchiveFlow(db *gorm.DB, actor string, id, version uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		if version == 0 {
			return invalid("归档需要当前 version")
		}
		var row model.V4Flow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND archived = ?", id, false).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if row.Version != version {
			return ErrConflict
		}
		if err := tx.Model(&row).Updates(map[string]any{"archived": true, "enabled": false, "version": version + 1, "updated_by": actor}).Error; err != nil {
			return err
		}
		// Frozen participants retain historical identity; archived templates no longer grant membership.
		if err := tx.Where("flow_id = ?", id).Delete(&model.V4FlowMember{}).Error; err != nil {
			return err
		}
		return tx.Create(&model.V4GovernanceEvent{Actor: actor, Action: "flow_archived", Target: fmt.Sprintf("flow:%d", id), Before: row.Definition}).Error
	})
}

func replaceMembers(tx *gorm.DB, flowID uint, definition *model.FlowDefinition) error {
	if err := tx.Where("flow_id = ?", flowID).Delete(&model.V4FlowMember{}).Error; err != nil {
		return err
	}
	users := map[string]bool{}
	for _, member := range definition.Members {
		users[member] = true
	}
	for _, stage := range definition.Stages {
		for _, step := range stage.ApprovalSteps {
			for _, user := range step.Approvers {
				if _, exists := users[user]; !exists {
					users[user] = false
				}
			}
		}
		for _, user := range stage.Executors {
			if _, exists := users[user]; !exists {
				users[user] = false
			}
		}
	}
	names := make([]string, 0, len(users))
	for name := range users {
		names = append(names, name)
	}
	slices.Sort(names)
	rows := make([]model.V4FlowMember, 0, len(names))
	for _, name := range names {
		rows = append(rows, model.V4FlowMember{FlowID: flowID, Username: name, CanSubmit: users[name]})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.CreateInBatches(rows, 200).Error
}

func definitionParticipant(definition *model.FlowDefinition, actor string) bool {
	if slices.Contains(definition.Members, actor) {
		return true
	}
	for _, stage := range definition.Stages {
		if slices.Contains(stage.Executors, actor) {
			return true
		}
		for _, step := range stage.ApprovalSteps {
			if slices.Contains(step.Approvers, actor) {
				return true
			}
		}
	}
	return false
}

func textField(value, field string, max int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > max || strings.ContainsRune(value, 0) {
		return "", invalid("%s不能为空且最多 %d 字符", field, max)
	}
	return value, nil
}

func normalizedUsers(users []string) ([]string, error) {
	result := make([]string, 0, len(users))
	seen := map[string]bool{}
	for _, value := range users {
		user, err := textField(value, "用户名", 50)
		if err != nil {
			return nil, err
		}
		if !seen[user] {
			seen[user] = true
			result = append(result, user)
		}
	}
	return result, nil
}

func validateDefinition(db *gorm.DB, definition *model.FlowDefinition) error {
	var err error
	definition.Name, err = textField(definition.Name, "流程名称", 100)
	if err != nil {
		return err
	}
	definition.Description = strings.TrimSpace(definition.Description)
	if utf8.RuneCountInString(definition.Description) > 2000 {
		return invalid("流程说明最多 2000 字符")
	}
	if definition.Kind != model.FlowChangeReview && definition.Kind != model.FlowQueryAccess {
		return invalid("流程类型必须是 change_review 或 query_access")
	}
	if len(definition.Stages) == 0 {
		return invalid("流程至少需要一个阶段")
	}
	if definition.Kind == model.FlowQueryAccess && len(definition.Stages) != 1 {
		return invalid("查询授权流程必须且只能有一个数据源阶段")
	}
	definition.Members, err = normalizedUsers(definition.Members)
	if err != nil {
		return err
	}
	users := append([]string{}, definition.Members...)
	for i := range definition.Stages {
		stage := &definition.Stages[i]
		stage.Name, err = textField(stage.Name, fmt.Sprintf("阶段 %d 名称", i+1), 100)
		if err != nil {
			return err
		}
		stage.SourceID, err = textField(stage.SourceID, "数据源", 200)
		if err != nil {
			return err
		}
		stage.Database, err = textField(stage.Database, "数据库 / Schema", 200)
		if err != nil {
			return err
		}
		var source model.CoreDataSource
		if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("source_id = ?", stage.SourceID).First(&source).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid("阶段 %d 的数据源不存在", i+1)
			}
			return err
		}
		if err := validateSourceAndRule(db, definition.Kind, stage, &source); err != nil {
			return err
		}
		if len(stage.ApprovalSteps) < 1 || len(stage.ApprovalSteps) > 10 {
			return invalid("阶段 %d 必须有 1–10 个串行审批步", i+1)
		}
		for j := range stage.ApprovalSteps {
			step := &stage.ApprovalSteps[j]
			step.Name, err = textField(step.Name, fmt.Sprintf("阶段 %d 审批步 %d 名称", i+1, j+1), 100)
			if err != nil {
				return err
			}
			step.Approvers, err = normalizedUsers(step.Approvers)
			if err != nil {
				return err
			}
			if len(step.Approvers) == 0 {
				return invalid("阶段 %d 审批步 %d 至少需要一名审批人", i+1, j+1)
			}
			users = append(users, step.Approvers...)
		}
		stage.Executors, err = normalizedUsers(stage.Executors)
		if err != nil {
			return err
		}
		if definition.Kind == model.FlowChangeReview && len(stage.Executors) == 0 {
			return invalid("阶段 %d 至少需要一名独立执行人", i+1)
		}
		if definition.Kind == model.FlowQueryAccess && len(stage.Executors) != 0 {
			return invalid("查询授权流程不包含执行步")
		}
		users = append(users, stage.Executors...)
	}
	users, err = normalizedUsers(users)
	if err != nil {
		return err
	}
	if len(users) > 0 {
		var found []string
		if err := db.Model(&model.CoreAccount{}).Clauses(clause.Locking{Strength: "UPDATE"}).Where("username IN ?", users).Order("username").Pluck("username", &found).Error; err != nil {
			return err
		}
		for _, user := range users {
			if !slices.Contains(found, user) {
				return invalid("用户 %s 不存在", user)
			}
		}
	}
	return nil
}

func validateSourceAndRule(db *gorm.DB, kind model.FlowKind, stage *model.FlowStage, source *model.CoreDataSource) error {
	if source.SourceId != stage.SourceID {
		return invalid("数据源标识大小写不匹配")
	}
	engine := dbengine.For(source.DBType)
	if engine.Kind() == "" {
		return invalid("数据源 %s 的引擎类型不受支持", source.Source)
	}
	if kind == model.FlowChangeReview && source.IsQuery != 0 && source.IsQuery != 2 {
		return invalid("变更阶段必须选择可写数据源")
	}
	if kind == model.FlowQueryAccess && source.IsQuery != 1 && source.IsQuery != 2 {
		return invalid("查询授权必须选择可查询数据源")
	}
	if stage.RuleID == 0 {
		return nil
	}
	var rule model.CoreRules
	if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&rule, stage.RuleID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return invalid("规则集 %d 不存在", stage.RuleID)
		}
		return err
	}
	if rule.Dialect != "" && rule.Dialect != string(engine.RuleDialect()) {
		return invalid("规则集 %d 不适用于数据源 %s", stage.RuleID, source.Source)
	}
	return nil
}

type SourceOption struct {
	SourceID string `json:"source_id"`
	Source   string `json:"source"`
	DBType   int    `json:"db_type"`
	IsQuery  int    `json:"is_query"`
}

type RuleOption struct {
	ID      uint   `json:"id"`
	Name    string `json:"name"`
	Dialect string `json:"dialect"`
}

type Options struct {
	Users   []User         `json:"users"`
	Sources []SourceOption `json:"sources"`
	Rules   []RuleOption   `json:"rules"`
}

func ListUsers(db *gorm.DB, actor string) ([]User, error) {
	if err := requireAdmin(db, actor); err != nil {
		return nil, err
	}
	users := []User{}
	err := db.Model(&model.CoreAccount{}).Select("username, real_name, role, email, department").Order("username").Find(&users).Error
	return users, err
}

func GetOptions(db *gorm.DB, actor string) (Options, error) {
	options := Options{Sources: []SourceOption{}, Rules: []RuleOption{{ID: 0, Name: "全局规则", Dialect: ""}}}
	users, err := ListUsers(db, actor)
	if err != nil {
		return options, err
	}
	options.Users = users
	if err := db.Model(&model.CoreDataSource{}).Select("source_id, source, db_type, is_query").Order("id").Find(&options.Sources).Error; err != nil {
		return options, err
	}
	var rules []model.CoreRules
	if err := db.Select("id, `desc`, dialect").Order("id").Find(&rules).Error; err != nil {
		return options, err
	}
	for _, rule := range rules {
		options.Rules = append(options.Rules, RuleOption{ID: rule.ID, Name: rule.Desc, Dialect: rule.Dialect})
	}
	return options, nil
}

func SetRole(db *gorm.DB, actor, username, role string) error {
	if role != model.RoleAdmin && role != model.RoleMember {
		return invalid("角色必须是 admin 或 member")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		// Lock accounts in a common order so concurrent demotions cannot remove the last administrator.
		var accounts []model.CoreAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id, username, role").Order("id").Find(&accounts).Error; err != nil {
			return err
		}
		actorAdmin, targetFound, adminCount := false, false, 0
		var target model.CoreAccount
		for _, account := range accounts {
			if account.Role == model.RoleAdmin {
				adminCount++
				actorAdmin = actorAdmin || account.Username == actor
			}
			if account.Username == username {
				target, targetFound = account, true
			}
		}
		if !actorAdmin {
			return ErrForbidden
		}
		if !targetFound {
			return ErrNotFound
		}
		if target.Role == model.RoleAdmin && role != model.RoleAdmin && adminCount <= 1 {
			return invalid("不能移除最后一名管理员")
		}
		if err := tx.Model(&model.CoreAccount{}).Where("id = ?", target.ID).Update("role", role).Error; err != nil {
			return err
		}
		before, err := json.Marshal(map[string]string{"role": target.Role})
		if err != nil {
			return err
		}
		after, err := json.Marshal(map[string]string{"role": role})
		if err != nil {
			return err
		}
		return tx.Create(&model.V4GovernanceEvent{Actor: actor, Action: "role_assigned", Target: username, Before: before, After: after}).Error
	})
}

// CanSubmit checks current membership; being an administrator grants no exception.
func CanSubmit(db *gorm.DB, actor string, flowID uint) (bool, error) {
	if _, err := CurrentUser(db, actor); err != nil {
		return false, err
	}
	var member model.V4FlowMember
	err := db.Where("flow_id = ? AND username = ? AND can_submit = ?", flowID, actor, true).First(&member).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil && member.Username == actor, err
}

// ActiveGrant returns an access approval for a future v4 query session. Legacy query grants are unrelated.
func ActiveGrant(db *gorm.DB, actor, sourceID, database string, now time.Time) (*model.V4QueryGrant, error) {
	if _, err := CurrentUser(db, actor); err != nil {
		return nil, err
	}
	var grants []model.V4QueryGrant
	if err := db.Where("username = ? AND source_id = ? AND `database` = ? AND expires_at > ? AND revoked_at IS NULL", actor, sourceID, database, now).
		Order("expires_at DESC").Find(&grants).Error; err != nil {
		return nil, err
	}
	var source model.CoreDataSource
	if err := db.Where("source_id = ?", sourceID).First(&source).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrForbidden
		}
		return nil, err
	}
	if source.SourceId != sourceID {
		return nil, ErrForbidden
	}
	identity, err := FingerprintSource(&source)
	if err != nil {
		return nil, err
	}
	for i := range grants {
		grant := &grants[i]
		if grant.Username == actor && grant.SourceID == sourceID && grant.Database == database && grant.SourceIdentity != "" && grant.SourceIdentity == identity {
			return grant, nil
		}
	}
	return nil, ErrForbidden
}
