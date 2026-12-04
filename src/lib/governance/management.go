package governance

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"Yearning-go/src/engine"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"engine/api"
	"engine/ruleset"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AccountInput struct {
	Username   string `json:"username,omitempty"`
	RealName   string `json:"real_name"`
	Email      string `json:"email"`
	Department string `json:"department"`
	Password   string `json:"password,omitempty"`
}

func SaveAccount(db *gorm.DB, actor, username string, input AccountInput) (User, error) {
	var saved User
	create := username == ""
	if create {
		username = input.Username
	} else if input.Username != "" && input.Username != username {
		return saved, invalid("不能修改用户名")
	}
	var err error
	username, err = textField(username, "用户名", 50)
	if err != nil {
		return saved, err
	}
	if strings.ContainsAny(username, " /\\?#\t\r\n") {
		return saved, invalid("用户名不能包含空白、斜线或 URL 分隔符")
	}
	input.RealName = strings.TrimSpace(input.RealName)
	input.Email = strings.TrimSpace(input.Email)
	input.Department = strings.TrimSpace(input.Department)
	if utf8.RuneCountInString(input.RealName) > 50 || utf8.RuneCountInString(input.Department) > 50 || len(input.Email) > 50 {
		return saved, invalid("姓名、部门和邮箱最多 50 字符")
	}
	if input.Email != "" {
		address, err := mail.ParseAddress(input.Email)
		if err != nil || address.Address != input.Email {
			return saved, invalid("邮箱地址无效")
		}
	}
	if (create || input.Password != "") && (len(input.Password) < 12 || len(input.Password) > 128) {
		return saved, invalid("密码必须为 12–128 字节")
	}
	password := ""
	if input.Password != "" {
		password = factory.DjangoEncrypt(input.Password, string(factory.GetRandom()))
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		// Serialize account mutations against role assignment and deletion.
		var accounts []model.CoreAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id,username,role").Order("id").Find(&accounts).Error; err != nil {
			return err
		}
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		var target *model.CoreAccount
		for i := range accounts {
			if strings.EqualFold(accounts[i].Username, username) {
				target = &accounts[i]
				break
			}
		}
		if create {
			if target != nil {
				return invalid("用户名已存在")
			}
			row := model.CoreAccount{Username: username, Role: model.RoleMember, RealName: input.RealName, Email: input.Email, Department: input.Department, Password: password, IsRecorder: 2}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			saved = User{Username: row.Username, Role: row.Role, RealName: row.RealName, Email: row.Email, Department: row.Department}
		} else {
			if target == nil || target.Username != username {
				return ErrNotFound
			}
			updates := map[string]any{"real_name": input.RealName, "email": input.Email, "department": input.Department}
			if password != "" {
				updates["password"] = password
			}
			if err := tx.Model(&model.CoreAccount{}).Where("id = ?", target.ID).Updates(updates).Error; err != nil {
				return err
			}
			saved = User{Username: username, Role: target.Role, RealName: input.RealName, Email: input.Email, Department: input.Department}
		}
		action := "account_updated"
		if create {
			action = "account_created"
		}
		return managementEvent(tx, actor, action, username, nil, saved)
	})
	return saved, err
}

func DeleteAccount(db *gorm.DB, actor, username string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var accounts []model.CoreAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id,username,role").Order("id").Find(&accounts).Error; err != nil {
			return err
		}
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		var target *model.CoreAccount
		for i := range accounts {
			if accounts[i].Username == username {
				target = &accounts[i]
			}
		}
		if target == nil {
			return ErrNotFound
		}
		if target.Role == model.RoleAdmin {
			return invalid("请先通过角色管理将管理员降为成员，再删除账号")
		}
		var count int64
		if err := tx.Model(&model.V4FlowMember{}).Where("username = ?", username).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return invalid("账号仍被有效流程引用，请先移除成员和步骤参与人")
		}
		if err := tx.Model(&model.V4RunParticipant{}).Where("username = ?", username).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return invalid("账号有冻结流程参与记录，不能删除其身份")
		}
		if err := tx.Where("id = ?", target.ID).Delete(&model.CoreAccount{}).Error; err != nil {
			return err
		}
		return managementEvent(tx, actor, "account_deleted", username, map[string]string{"role": target.Role}, nil)
	})
}

type SourceInput struct {
	Source         string                `json:"source"`
	IDC            string                `json:"idc"`
	DBType         int                   `json:"db_type"`
	IsQuery        int                   `json:"is_query"`
	IP             string                `json:"ip"`
	Port           int                   `json:"port"`
	Username       string                `json:"username"`
	Password       *string               `json:"password,omitempty"`
	Connection     *api.ConnectionConfig `json:"connection,omitempty"`
	AuthDatabase   string                `json:"auth_database"`
	EnvironmentTag string                `json:"environment_tag"`
	IsProduction   bool                  `json:"is_production"`
	CAFile         *string               `json:"ca_file,omitempty"`
	Cert           *string               `json:"cert,omitempty"`
	KeyFile        *string               `json:"key_file,omitempty"`
}

// SourceView explicitly excludes passwords, certificates and TLS private keys.
type SourceView struct {
	ID             uint                  `json:"id"`
	SourceID       string                `json:"source_id"`
	Source         string                `json:"source"`
	IDC            string                `json:"idc"`
	DBType         int                   `json:"db_type"`
	IsQuery        int                   `json:"is_query"`
	IP             string                `json:"ip"`
	Port           int                   `json:"port"`
	Username       string                `json:"username"`
	Connection     *api.ConnectionConfig `json:"connection"`
	AuthDatabase   string                `json:"auth_database"`
	EnvironmentTag string                `json:"environment_tag"`
	IsProduction   bool                  `json:"is_production"`
	HasPassword    bool                  `json:"has_password"`
	HasTLS         bool                  `json:"has_tls"`
}

func sourceView(row *model.CoreDataSource) SourceView {
	return SourceView{ID: row.ID, SourceID: row.SourceId, Source: row.Source, IDC: row.IDC, DBType: row.DBType, IsQuery: row.IsQuery, IP: row.IP, Port: row.Port, Username: row.Username, Connection: row.Connection, AuthDatabase: row.AuthDatabase, EnvironmentTag: row.EnvironmentTag, IsProduction: row.IsProduction, HasPassword: row.Password != "", HasTLS: row.CAFile != "" || row.Cert != "" || row.KeyFile != ""}
}

func ListSources(db *gorm.DB, actor string) ([]SourceView, error) {
	if err := requireAdmin(db, actor); err != nil {
		return nil, err
	}
	var rows []model.CoreDataSource
	if err := db.Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]SourceView, 0, len(rows))
	for i := range rows {
		result = append(result, sourceView(&rows[i]))
	}
	return result, nil
}

func SaveSource(db *gorm.DB, actor, sourceID string, input SourceInput) (SourceView, error) {
	var result SourceView
	name, err := textField(input.Source, "数据源名称", 50)
	if err != nil {
		return result, err
	}
	if input.IsQuery < 0 || input.IsQuery > 2 {
		return result, invalid("数据源用途必须为 0（变更）、1（查询）或 2（读写）")
	}
	if utf8.RuneCountInString(input.Username) > 50 || utf8.RuneCountInString(input.IDC) > 50 || utf8.RuneCountInString(input.EnvironmentTag) > 32 || utf8.RuneCountInString(input.AuthDatabase) > 64 {
		return result, invalid("数据源用户名、环境或认证库字段过长")
	}
	if input.Password != nil && len(*input.Password) > 512 {
		return result, invalid("数据源口令最多 512 字节")
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		create := sourceID == ""
		var row model.CoreDataSource
		if !create {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("source_id = ?", sourceID).First(&row).Error; err != nil {
				return knownNotFound(err)
			}
			if row.SourceId != sourceID {
				return ErrNotFound
			}
		}
		before := sourceView(&row)
		beforeIdentity, err := FingerprintSource(&row)
		if err != nil {
			return err
		}
		row.Source, row.IDC, row.DBType, row.IsQuery = name, strings.TrimSpace(input.IDC), input.DBType, input.IsQuery
		row.IP, row.Port, row.Username = strings.TrimSpace(input.IP), input.Port, strings.TrimSpace(input.Username)
		row.Connection, row.AuthDatabase = input.Connection, strings.TrimSpace(input.AuthDatabase)
		row.EnvironmentTag, row.IsProduction = strings.TrimSpace(input.EnvironmentTag), input.IsProduction
		row.FlowID, row.RuleId = -1, 0
		if err := validateSourceConnection(&row); err != nil {
			return err
		}
		if input.Password != nil {
			row.Password = ""
			if *input.Password != "" {
				row.Password = enc.Encrypt(model.C.General.SecretKey, *input.Password)
				if row.Password == "" {
					return errors.New("source password encryption failed")
				}
			}
		}
		for _, field := range []struct {
			value  *string
			target *string
		}{{input.CAFile, &row.CAFile}, {input.Cert, &row.Cert}, {input.KeyFile, &row.KeyFile}} {
			if field.value != nil {
				if len(*field.value) > 256*1024 {
					return invalid("TLS 内容超过 256 KiB")
				}
				*field.target = *field.value
			}
		}
		if (row.Cert == "") != (row.KeyFile == "") {
			return invalid("客户端证书和私钥必须成对设置")
		}
		if !create {
			afterIdentity, err := FingerprintSource(&row)
			if err != nil {
				return err
			}
			if beforeIdentity != afterIdentity {
				if err := checkSourceRuntimeReferences(tx, sourceID); err != nil {
					return err
				}
			}
			if err := validateSourceFlowReferences(tx, &row); err != nil {
				return err
			}
		} else {
			row.SourceId = uuid.NewString()
		}
		if create {
			err = tx.Create(&row).Error
		} else {
			err = tx.Model(&model.CoreDataSource{}).Where("id = ?", row.ID).Select("*").Omit("id").Updates(&row).Error
		}
		if err != nil {
			return err
		}
		result = sourceView(&row)
		action := "source_updated"
		if create {
			action = "source_created"
		}
		return managementEvent(tx, actor, action, row.SourceId, before, result)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return result, err
}

func validateSourceConnection(source *model.CoreDataSource) error {
	descriptor, ok := api.EngineByDBType(source.DBType)
	if !ok {
		return invalid("不支持的数据源引擎")
	}
	if source.DBType == 0 || source.DBType == model.DBTypeDoris {
		if source.Connection != nil {
			return invalid("MySQL / Doris 使用 IP 和端口，不接收 connection 命名空间")
		}
		if source.IP == "" || len(source.IP) > 200 || strings.ContainsAny(source.IP, " /\\@?=#\t\r\n") || source.Port < 1 || source.Port > 65535 {
			return invalid("数据源地址或端口无效")
		}
	} else if err := source.Connection.Validate(descriptor.Kind); err != nil {
		return invalid("连接配置无效：%s", err.Error())
	}
	return nil
}

func DeleteSource(db *gorm.DB, actor, sourceID string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		var row model.CoreDataSource
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("source_id = ?", sourceID).First(&row).Error; err != nil {
			return knownNotFound(err)
		}
		if row.SourceId != sourceID {
			return ErrNotFound
		}
		if err := CheckSourceDeletion(tx, sourceID); err != nil {
			return err
		}
		if err := tx.Where("id = ?", row.ID).Delete(&model.CoreDataSource{}).Error; err != nil {
			return err
		}
		return managementEvent(tx, actor, "source_deleted", sourceID, sourceView(&row), nil)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

type RuleInput struct {
	Name       string          `json:"name"`
	Dialect    string          `json:"dialect"`
	AuditRole  json.RawMessage `json:"audit_role"`
	Definition json.RawMessage `json:"definition,omitempty"`
}

type RuleView struct {
	ID uint `json:"id"`
	RuleInput
}

func ListRules(db *gorm.DB, actor string) ([]RuleView, error) {
	if err := requireAdmin(db, actor); err != nil {
		return nil, err
	}
	var rows []model.CoreRules
	if err := db.Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]RuleView, 0, len(rows))
	for _, row := range rows {
		result = append(result, RuleView{ID: row.ID, RuleInput: RuleInput{Name: row.Desc, Dialect: row.Dialect, AuditRole: json.RawMessage(row.AuditRole), Definition: json.RawMessage(row.Definition)}})
	}
	return result, nil
}

func normalizeRule(input RuleInput) (model.CoreRules, error) {
	name, err := textField(input.Name, "规则名称", 100)
	if err != nil {
		return model.CoreRules{}, err
	}
	descriptor, ok := api.EngineByKind(input.Dialect)
	if !ok || descriptor.Kind != input.Dialect {
		return model.CoreRules{}, invalid("规则方言必须为 mysql、postgres、mongodb、redis 或 doris")
	}
	if len(input.AuditRole) == 0 || bytes.Equal(bytes.TrimSpace(input.AuditRole), []byte("null")) || !json.Valid(input.AuditRole) {
		return model.CoreRules{}, invalid("audit_role 必须为有效的 JSON 规则对象")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(input.AuditRole, &fields); err != nil || fields == nil {
		return model.CoreRules{}, invalid("audit_role 必须为 JSON 对象")
	}
	roleType := reflect.TypeOf(engine.AuditRole{})
	allowed := make(map[string]bool, roleType.NumField())
	for i := 0; i < roleType.NumField(); i++ {
		field := roleType.Field(i)
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name == "" {
			name = field.Name
		}
		allowed[name] = true
	}
	for name := range fields {
		if !allowed[name] {
			return model.CoreRules{}, invalid("未知审核规则字段：%s", name)
		}
	}
	var role engine.AuditRole
	if err := json.Unmarshal(input.AuditRole, &role); err != nil {
		return model.CoreRules{}, invalid("规则配置无效：%s", err.Error())
	}
	if err := validateNumericRules(reflect.ValueOf(role)); err != nil {
		return model.CoreRules{}, err
	}
	if err := api.ValidateRules(descriptor.Kind, engine.AuditRoleToAPI(&role)); err != nil {
		return model.CoreRules{}, invalid("规则配置无效：%s", err.Error())
	}
	row := model.CoreRules{Desc: name, Dialect: input.Dialect, Scope: string(ruleset.ScopeDataSource)}
	if input.Dialect == "mongodb" {
		var definition ruleset.Definition
		if len(input.Definition) > 0 && !bytes.Equal(bytes.TrimSpace(input.Definition), []byte("null")) {
			definition, err = ruleset.Decode(input.Definition)
			if err != nil {
				return row, invalid("MongoDB 规则定义无效：%s", err.Error())
			}
		} else {
			definition = ruleset.MongoDefinitionFromAPI(engine.AuditRoleToAPI(&role))
		}
		ruleset.EnforceMongoDBAApprovalRules(&definition)
		if err := ruleset.ValidateMongoDefinition(definition); err != nil {
			return row, invalid("MongoDB 规则定义无效：%s", err.Error())
		}
		row.Definition, err = json.Marshal(definition)
		if err != nil {
			return row, err
		}
		role = *engine.AuditRoleFromAPI(ruleset.MongoDefinitionToAPI(definition))
	} else if len(input.Definition) > 0 && !bytes.Equal(bytes.TrimSpace(input.Definition), []byte("null")) {
		return row, invalid("当前仅 MongoDB 接收 definition；其他引擎使用 audit_role")
	}
	row.AuditRole, err = json.Marshal(role)
	return row, err
}

func validateNumericRules(value reflect.Value) error {
	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		switch field.Kind() {
		case reflect.Int, reflect.Int32, reflect.Int64:
			if field.Int() < 0 {
				return invalid("规则数值不能为负数：%s", value.Type().Field(i).Name)
			}
		case reflect.Struct:
			if err := validateNumericRules(field); err != nil {
				return err
			}
		case reflect.Map:
			levels := field.MapRange()
			for levels.Next() {
				level := levels.Value().String()
				if level != "error" && level != "warn" && level != "observe" {
					return invalid("规则等级必须为 error、warn 或 observe")
				}
			}
		}
	}
	return nil
}

func SaveRule(db *gorm.DB, actor string, ruleID uint, input RuleInput) (RuleView, error) {
	var result RuleView
	row, err := normalizeRule(input)
	if err != nil {
		return result, err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		var before model.CoreRules
		if ruleID != 0 {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&before, ruleID).Error; err != nil {
				return knownNotFound(err)
			}
			row.ID = ruleID
			if err := checkRuleDialectChange(tx, &row); err != nil {
				return err
			}
			if err := tx.Model(&model.CoreRules{}).Where("id = ?", ruleID).Select("desc", "dialect", "scope", "audit_role", "definition").Updates(&row).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&row).Error; err != nil {
			return err
		}
		result = RuleView{ID: row.ID, RuleInput: RuleInput{Name: row.Desc, Dialect: row.Dialect, AuditRole: json.RawMessage(row.AuditRole), Definition: json.RawMessage(row.Definition)}}
		action := "rule_updated"
		if ruleID == 0 {
			action = "rule_created"
		}
		return managementEvent(tx, actor, action, fmt.Sprintf("rule:%d", row.ID), before, result)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return result, err
}

func DeleteRule(db *gorm.DB, actor string, ruleID uint) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actor); err != nil {
			return err
		}
		var row model.CoreRules
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, ruleID).Error; err != nil {
			return knownNotFound(err)
		}
		if err := CheckRuleDeletion(tx, ruleID); err != nil {
			return err
		}
		if err := tx.Where("id = ?", ruleID).Delete(&model.CoreRules{}).Error; err != nil {
			return err
		}
		return managementEvent(tx, actor, "rule_deleted", fmt.Sprintf("rule:%d", ruleID), row, nil)
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
}

func managementEvent(tx *gorm.DB, actor, action, target string, before, after any) error {
	old, err := json.Marshal(before)
	if err != nil {
		return err
	}
	next, err := json.Marshal(after)
	if err != nil {
		return err
	}
	return tx.Create(&model.V4GovernanceEvent{Actor: actor, Action: action, Target: target, Before: old, After: next}).Error
}

func knownNotFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

func validateSourceFlowReferences(tx *gorm.DB, source *model.CoreDataSource) error {
	var rows []model.V4Flow
	if err := tx.Where("archived = ?", false).Find(&rows).Error; err != nil {
		return err
	}
	for i := range rows {
		flow, err := decodeFlow(&rows[i])
		if err != nil {
			return err
		}
		for _, stage := range flow.Stages {
			if stage.SourceID == source.SourceId {
				if err := validateSourceAndRule(tx, flow.Kind, &stage, source); err != nil {
					return invalid("数据源修改使流程 %s 不再有效：%s", flow.Name, err.Error())
				}
			}
		}
	}
	return nil
}

func checkRuleDialectChange(tx *gorm.DB, rule *model.CoreRules) error {
	var rows []model.V4Flow
	if err := tx.Where("archived = ?", false).Find(&rows).Error; err != nil {
		return err
	}
	for i := range rows {
		flow, err := decodeFlow(&rows[i])
		if err != nil {
			return err
		}
		for _, stage := range flow.Stages {
			if stage.RuleID != rule.ID {
				continue
			}
			var source model.CoreDataSource
			if err := tx.Where("source_id = ?", stage.SourceID).First(&source).Error; err != nil {
				return err
			}
			if rule.Dialect != string(dbengine.For(source.DBType).RuleDialect()) {
				return invalid("规则方言修改与流程 %s 的数据源不兼容", flow.Name)
			}
		}
	}
	return nil
}

func checkSourceRuntimeReferences(tx *gorm.DB, sourceID string) error {
	var snapshots []model.V4FlowSnapshot
	active := tx.Model(&model.V4FlowRun{}).Select("id").Where("status NOT IN ?", []model.FlowRunStatus{model.RunCompleted, model.RunRejected, model.RunGrantApproved})
	if err := tx.Where("id IN (?)", active).Find(&snapshots).Error; err != nil {
		return err
	}
	for _, snapshot := range snapshots {
		var document SnapshotDocument
		if err := json.Unmarshal(snapshot.Document, &document); err != nil {
			return err
		}
		for _, stage := range document.Stages {
			if stage.SourceID == sourceID {
				return invalid("存在未结束的冻结流程，不能修改数据源身份")
			}
		}
	}
	var count int64
	if err := tx.Model(&model.V4QueryGrant{}).Where("source_id = ? AND expires_at > ? AND revoked_at IS NULL", sourceID, time.Now().UTC()).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return invalid("存在有效查询授权，不能修改数据源身份")
	}
	return nil
}
