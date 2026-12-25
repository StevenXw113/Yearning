package db

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"bytes"
	"context"
	"encoding/json"
	"engine/api"
	"engine/ruleset"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strings"
)

type CommonDBPost struct {
	Encrypt       bool                 `json:"encrypt"`
	Tp            string               `json:"tp"`
	DB            model.CoreDataSource `json:"db"`
	ExcludeDbList []string             `json:"exclude_db_list"`
	WordList      []string             `json:"word_list"`
}

// UnmarshalJSON keeps the request envelope while strictly decoding every
// field within the connection namespace, including nested options.
func (u *CommonDBPost) UnmarshalJSON(data []byte) error {
	type plain CommonDBPost
	var envelope struct {
		DB map[string]json.RawMessage `json:"db"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return errors.New("invalid datasource request")
	}
	for name, raw := range envelope.DB {
		if !strings.EqualFold(name, "connection") {
			continue
		}
		var connection *api.ConnectionConfig
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&connection); err != nil {
			return errors.New("invalid connection configuration")
		}
	}
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return errors.New("invalid datasource request")
	}
	*u = CommonDBPost(decoded)
	return nil
}

func validateConnection(source *model.CoreDataSource) error {
	if source == nil {
		return errors.New("数据源为空")
	}
	return dbengine.For(source.DBType).ValidateConnection(source)
}

func ConnTest(u *model.CoreDataSource) error {
	if err := validateConnection(u); err != nil {
		return err
	}
	return dbengine.For(u.DBType).TestConnection(context.Background(), u, u.Password)
}

func SuperEditSource(source *model.CoreDataSource, fields tlsFields, saved *model.CoreDataSource) common.Resp {
	if err := validateConnection(source); err != nil {
		return common.ERR_COMMON_TEXT_MESSAGE(err.Error())
	}
	if err := validateDataSourceRuleBinding(source); err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	source.EnvironmentTag = strings.TrimSpace(source.EnvironmentTag)
	if model.TestChangeExempt(source) || source.IsQuery == 1 {
		source.FlowID = 0
	}
	// Engine selection is immutable: validate the submitted profile against the
	// stored type before changing connection settings.
	if saved.DBType != source.DBType {
		return common.ERR_COMMON_TEXT_MESSAGE("不允许修改数据源类型")
	}
	if source.DBType == model.DBTypeHBase {
		access := ""
		if saved.Connection != nil && saved.Connection.HBase != nil {
			access = saved.Connection.HBase.Access
		}
		if access != source.Connection.HBase.Access || saved.IsProduction != source.IsProduction {
			return common.ERR_COMMON_TEXT_MESSAGE("HBase 用途和生产属性不可修改，请新建独立数据源并重新授权")
		}
	}
	// Map updates bypass GORM's struct serializer; encode the same JSON format
	// explicitly so list/edit reads can use CoreDataSource.Connection's serializer.
	var connection interface{}
	if source.Connection != nil {
		encoded, err := json.Marshal(source.Connection)
		if err != nil {
			return common.ERR_COMMON_MESSAGE(err)
		}
		connection = string(encoded)
	}
	updates := map[string]interface{}{
		"id_c":               source.IDC,
		"ip":                 source.IP,
		"port":               source.Port,
		"connection":         connection,
		"auth_database":      source.AuthDatabase,
		"source":             source.Source,
		"username":           source.Username,
		"is_query":           source.IsQuery,
		"flow_id":            source.FlowID,
		"exclude_db_list":    source.ExcludeDbList,
		"principal":          source.Principal,
		"insulate_word_list": source.InsulateWordList,
		"rule_id":            source.RuleId,
		"is_production":      source.IsProduction,
		"environment_tag":    source.EnvironmentTag,
	}
	fields.apply(updates, source.CAFile, source.Cert, source.KeyFile)
	// Submitted passwords are plaintext; empty means preserve. Only stored values
	// are decrypted, so normal edits do not generate decryption-error logs.
	if source.Password != "" {
		pwd := enc.Encrypt(model.C.General.SecretKey, source.Password)
		if pwd == "" {
			return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_KEY_DECRYPTION_FAILED))
		}
		updates["password"] = pwd
	}
	if model.ProtectedSource(saved) && !model.ProtectedSource(source) {
		return common.ERR_COMMON_TEXT_MESSAGE("生产源不能原地降级，请使用独立的测试连接")
	}
	err := model.DB().Transaction(func(tx *gorm.DB) error {
		if err := validateEnvironment(tx, source); err != nil {
			return err
		}
		result := tx.Model(&model.CoreDataSource{}).Where("id = ? AND source_id = ? AND db_type = ? AND is_production = ? AND COALESCE(environment_tag,'') = ?", saved.ID, source.SourceId, source.DBType, saved.IsProduction, saved.EnvironmentTag).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("数据源未修改或配置已变化，请刷新后核对")
		}
		return tx.Model(model.CoreQueryOrder{}).Where("status =? and source_id =?", 1, source.SourceId).Updates(&model.CoreQueryOrder{Assigned: source.Principal}).Error
	})
	if err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.DB_EDIT_SUCCESS))
}

func SuperCreateSource(source *model.CoreDataSource) common.Resp {
	// Creating sources is a separate capability from managing an existing production source.
	if err := validateConnection(source); err != nil {
		return common.ERR_COMMON_TEXT_MESSAGE(err.Error())
	}
	if err := validateDataSourceRuleBinding(source); err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	source.EnvironmentTag = strings.TrimSpace(source.EnvironmentTag)
	if model.TestChangeExempt(source) || source.IsQuery == 1 {
		source.FlowID = 0
	}
	// 空口令(如无认证 MongoDB / 默认 root 的 Doris)存空串,不落密文:
	// 否则解密回空明文会撞上「解密失败」的判定,数据源在引擎链路上不可用。
	pwd := ""
	if source.Password != "" {
		pwd = enc.Encrypt(model.C.General.SecretKey, source.Password)
		if pwd == "" {
			return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_KEY_DECRYPTION_FAILED))
		}
	}
	source.Password = pwd
	// 4 位短 ID（查重分配）：source_id 会在工单、权限配置里被人眼看，UUID 太长
	source.ID = 0
	source.SourceId = factory.NextSourceId()
	if err := model.DB().Transaction(func(tx *gorm.DB) error {
		if err := validateEnvironment(tx, source); err != nil {
			return err
		}
		return tx.Create(source).Error
	}); err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	// New sources receive no individual grants. Test access is evaluated at request time.
	return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.DB_SAVE_SUCCESS))
}

// dataSourceDialect 返回数据源类型对应的规则集方言。
func dataSourceDialect(dbType int) ruleset.Dialect {
	return dbengine.For(dbType).RuleDialect()
}

// validateDataSourceRuleBinding 校验数据源只能绑定本方言规则集。
// MongoDB 规则集必须声明 mongodb，并携带合法的 Definition。
func validateDataSourceRuleBinding(source *model.CoreDataSource) error {
	if source == nil || source.RuleId == 0 {
		return nil
	}
	var rule model.CoreRules
	err := model.DB().Model(model.CoreRules{}).Where("id = ?", source.RuleId).First(&rule).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("规则集 #%d 不存在", source.RuleId)
	}
	if err != nil {
		return fmt.Errorf("读取规则集 #%d 失败: %w", source.RuleId, err)
	}
	return validateRuleSetBinding(source, &rule)
}

func validateRuleSetBinding(source *model.CoreDataSource, rule *model.CoreRules) error {
	if source == nil || rule == nil || source.RuleId == 0 {
		return nil
	}
	if source.DBType == model.DBTypeHBase {
		_, err := rule.HBaseRole()
		return err
	}
	expected := dataSourceDialect(source.DBType)
	if rule.Dialect != "" && rule.Dialect != string(expected) {
		return fmt.Errorf("%s 数据源不能绑定 %s 规则集", expected, rule.Dialect)
	}
	if len(rule.Definition) > 0 {
		adapter := dbengine.For(source.DBType)
		if !adapter.SupportsRuleDefinition() {
			return errors.New("仅 MongoDB 支持规则集定义")
		}
		def, err := ruleset.Decode(rule.Definition)
		if err != nil {
			return fmt.Errorf("MongoDB 规则集 Definition 非法: %w", err)
		}
		if err := adapter.ValidateRuleDefinition(def); err != nil {
			return fmt.Errorf("MongoDB 规则集非法: %w", err)
		}
	}
	return nil
}
