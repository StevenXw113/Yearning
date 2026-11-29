package db

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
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

// UnmarshalJSON keeps the legacy request envelope while strictly decoding every
// field within the versioned connection namespace, including nested options.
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
	descriptor, ok := api.EngineByDBType(source.DBType)
	if !ok {
		return errors.New("unsupported datasource engine")
	}
	if descriptor.ConnectionVersion > 0 {
		return source.Connection.Validate(descriptor.Kind)
	}
	if source.Connection != nil {
		return errors.New("connection configuration is unsupported for this engine")
	}
	return nil
}

func ConnTest(u *model.CoreDataSource) error {
	if err := validateConnection(u); err != nil {
		return err
	}
	// MongoDB 数据源用 mongo 驱动探活，不经过 gorm / mysql 方言。
	// 口令在这里已经是明文（调用方解过密文），别再走会解密的 ConnectMongo
	if u.DBType == model.DBTypeMongoDB {
		client, err := u.ConnectMongoWith(u.Password)
		if err != nil {
			return err
		}
		return client.Disconnect(context.Background())
	}
	// Redis 数据源用 go-redis 探活，同样不经过 gorm / mysql 方言
	if u.DBType == model.DBTypeRedis {
		client, err := u.ConnectRedisWith(u.Password)
		if err != nil {
			return err
		}
		return client.Close()
	}
	// NewDBSub 按 DBType 选驱动:ConnTest 曾把 pg 的 libpq 串喂给 mysql 驱动,
	// PostgreSQL 数据源永远报 "invalid connection"。
	db, err := model.NewDBSub(model.DSN{
		Username: u.Username,
		Password: u.Password,
		Host:     u.IP,
		Port:     u.Port,
		DBName:   "",
		CA:       u.CAFile,
		Cert:     u.Cert,
		Key:      u.KeyFile,
		DBType:   u.DBType,
	})
	if err != nil {
		return err
	}
	d, err := db.DB()
	if err != nil {
		return err
	}
	return d.Close()
}

func SuperEditSource(source *model.CoreDataSource, fields tlsFields) common.Resp {
	if err := validateConnection(source); err != nil {
		return common.ERR_COMMON_TEXT_MESSAGE(err.Error())
	}
	if err := validateDataSourceRuleBinding(source); err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	source.EnvironmentTag = strings.TrimSpace(source.EnvironmentTag)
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
	if err := model.DB().Model(&model.CoreDataSource{}).Where("source_id =?", source.SourceId).Updates(updates).Error; err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	model.DB().Model(model.CoreQueryOrder{}).Where("status =? and source_id =?", 1, source.SourceId).Updates(&model.CoreQueryOrder{Assigned: source.Principal})
	var k []model.CoreRoleGroup
	model.DB().Find(&k)
	for i := range k {
		var p model.PermissionList
		if err := json.Unmarshal(k[i].Permissions, &p); err != nil {
			return common.ERR_COMMON_MESSAGE(err)
		}
		// 权限列表里存的是 source_id（不是展示名），用 source.Source 会永不相等、删除变空操作
		if source.IsQuery == 0 {
			p.QuerySource = factory.RemoveString(p.QuerySource, source.SourceId)
		}
		if source.IsQuery == 1 {
			p.DDLSource = factory.RemoveString(p.DDLSource, source.SourceId)
			p.DMLSource = factory.RemoveString(p.DMLSource, source.SourceId)
		}
		r, _ := json.Marshal(p)
		model.DB().Model(&model.CoreRoleGroup{}).Where("id =?", k[i].ID).Updates(model.CoreRoleGroup{Permissions: r})
	}
	return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.DB_EDIT_SUCCESS))
}

func SuperCreateSource(source *model.CoreDataSource) common.Resp {
	if err := validateConnection(source); err != nil {
		return common.ERR_COMMON_TEXT_MESSAGE(err.Error())
	}
	if err := validateDataSourceRuleBinding(source); err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	source.EnvironmentTag = strings.TrimSpace(source.EnvironmentTag)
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
	source.SourceId = factory.NextSourceId()
	if err := model.DB().Create(source).Error; err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	// 新建数据源默认授权给所有权限组：数据源是团队资源，默认可见、再按需收紧，
	// 比「默认谁都看不到、要逐个组去勾」更符合直觉，也避免漏授权导致「看不到数据源」。
	// （曾出现过：新加的 MongoDB 源只有 admin 可见，因为超管走特判、其余组没勾。）
	grantSourceToAllGroups(source.SourceId, int(source.IsQuery))
	return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.DB_SAVE_SUCCESS))
}

func SuperTestDBConnect(source *model.CoreDataSource) common.Resp {
	if err := ConnTest(source); err != nil {
		return common.ERR_COMMON_MESSAGE(connectionTestError(err, source))
	}
	return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.CONN_TEST_SUCCESS))
}

// grantSourceToAllGroups 把新数据源按读写属性追加进所有已有权限组。
// IsQuery 语义（与 SuperEditSource 的清理逻辑一致）：0 = 可变更（ddl/dml）、
// 1 = 只读（query）、2 = 读写（三者都给）。组里已存在则跳过，不重复添加。
func grantSourceToAllGroups(sourceId string, isQuery int) {
	if sourceId == "" {
		return
	}
	var groups []model.CoreRoleGroup
	model.DB().Find(&groups)
	for i := range groups {
		var p model.PermissionList
		if err := json.Unmarshal(groups[i].Permissions, &p); err != nil {
			// 单个组的权限 JSON 坏掉不该影响数据源创建，跳过并留痕
			model.DefaultLogger.Errorf("解析权限组 %s 失败，跳过授权: %v", groups[i].Name, err)
			continue
		}
		if isQuery != 1 {
			p.DDLSource = appendIfMissing(p.DDLSource, sourceId)
			p.DMLSource = appendIfMissing(p.DMLSource, sourceId)
		}
		if isQuery != 0 {
			p.QuerySource = appendIfMissing(p.QuerySource, sourceId)
		}
		r, _ := json.Marshal(p)
		model.DB().Model(&model.CoreRoleGroup{}).Where("id =?", groups[i].ID).Updates(model.CoreRoleGroup{Permissions: r})
	}
}

// appendIfMissing 追加且去重
func appendIfMissing(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// dataSourceDialect 返回数据源类型对应的规则集方言。
func dataSourceDialect(dbType int) ruleset.Dialect {
	switch dbType {
	case model.DBTypeMongoDB:
		return ruleset.DialectMongoDB
	case model.DBTypeRedis:
		return ruleset.DialectRedis
	case model.DBTypeDoris:
		return ruleset.DialectDoris
	case model.DBTypePostgreSQL:
		return ruleset.DialectPostgres
	default:
		return ruleset.DialectMySQL
	}
}

// validateDataSourceRuleBinding 校验数据源只能绑定本方言规则集。
// 空方言且无 Definition 的旧规则集保持兼容；v2 MongoDB 规则集必须声明 mongodb。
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
	expected := dataSourceDialect(source.DBType)
	if rule.Dialect != "" && rule.Dialect != string(expected) {
		return fmt.Errorf("%s 数据源不能绑定 %s 规则集", expected, rule.Dialect)
	}
	inferred, err := factory.InferLegacyRuleDialect(rule)
	if err != nil {
		return err
	}
	if len(rule.Definition) > 0 {
		if expected != ruleset.DialectMongoDB {
			return errors.New("仅 MongoDB 支持 v2 规则集")
		}
		def, err := ruleset.Decode(rule.Definition)
		if err != nil {
			return fmt.Errorf("MongoDB v2 规则集 Definition 非法: %w", err)
		}
		if err := ruleset.ValidateMongoDefinition(def); err != nil {
			return fmt.Errorf("MongoDB v2 规则集非法: %w", err)
		}
		return nil
	}

	if !legacyRuleDialectCompatible(expected, inferred) {
		return fmt.Errorf("%s 数据源不能绑定 %s 规则集", expected, legacyRuleDialectLabel(inferred))
	}
	return nil
}

func legacyRuleDialectCompatible(expected ruleset.Dialect, inferred factory.LegacyRuleDialect) bool {
	switch expected {
	case ruleset.DialectMySQL, ruleset.DialectPostgres:
		return inferred == factory.LegacyRuleDialectSQL || inferred == ""
	default:
		return string(inferred) == string(expected)
	}
}

func legacyRuleDialectLabel(inferred factory.LegacyRuleDialect) string {
	if inferred == "" {
		return "未知方言"
	}
	return string(inferred)
}
