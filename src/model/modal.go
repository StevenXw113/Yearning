package model

import (
	"database/sql/driver"
	"encoding/json"
	"engine/api"
	"errors"
)

type JSON []byte

func (j *JSON) Scan(value interface{}) error {
	if value == nil {
		*j = nil
		return nil
	}
	s, ok := value.([]byte)
	if !ok {
		return errors.New("Invalid Scan Source")
	}
	*j = append((*j)[0:0], s...)
	return nil
}

func (j JSON) Value() (driver.Value, error) {
	if len(j) == 0 {
		return nil, nil
	}
	return string(j), nil
}

func (j JSON) MarshalJSON() ([]byte, error) {
	if j == nil {
		return []byte("null"), nil
	}
	return j, nil
}

func (j *JSON) UnmarshalJSON(data []byte) error {
	if j == nil {
		return errors.New("null point exception")
	}
	*j = append((*j)[0:0], data...)
	return nil
}

func (j *JSON) UnmarshalToJSON(i interface{}) error {
	err := json.Unmarshal(*j, i)
	return err
}

type CoreAccount struct {
	ID         uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	Username   string `gorm:"type:varchar(50);not null;uniqueIndex:account_username_unique" json:"username"`
	Password   string `gorm:"type:varchar(150);not null" json:"password"`
	Department string `gorm:"type:varchar(50);" json:"department"`
	RealName   string `gorm:"type:varchar(50);" json:"real_name"`
	Email      string `gorm:"type:varchar(50);" json:"email"`
	IsRecorder uint   `gorm:"type:tinyint(2) not null default 2" json:"is_recorder"`
	// NULL keeps local accounts independent; the hash binds SSO to issuer + subject.
	OidcIdentity *string `gorm:"type:char(64);uniqueIndex:account_oidc_identity_unique" json:"-"`
	// MFA 二级认证（TOTP）。Secret 为 AES-GCM 加密存储（enc 包，与数据源密码同密钥派生），
	// 任何接口不得将其原文返回前端（json:"-"）。MfaEnabled 启用后登录走两步验证；
	// MfaLastStep 记录最近一次成功使用的 TOTP 步长，防同一验证码重放。列由 AutoMigrate 添加。
	MfaSecret   string `gorm:"type:varchar(255);not null;default:''" json:"-"`
	MfaEnabled  uint   `gorm:"type:tinyint(2);not null;default:0" json:"mfa_enabled"`
	MfaLastStep int64  `gorm:"type:bigint;not null;default:0" json:"-"`
}

type CoreGlobalConfiguration struct {
	ID            uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	Authorization string `gorm:"type:varchar(50);not null" json:"authorization"`
	Message       JSON   `gorm:"type:json;" json:"message"`
	Other         JSON   `gorm:"type:json;" json:"other"`
	Stmt          uint   `gorm:"type:tinyint(2) not null default 0" json:"stmt"`
	AuditRole     JSON   `gorm:"type:json;" json:"audit_role"`
	Board         string `gorm:"type:longtext" json:"board"`
	AI            JSON   `gorm:"type:json;" json:"ai"`
	Brand         JSON   `gorm:"type:json;" json:"brand"`
}

type CoreSqlRecord struct {
	OSCReceipt    JSON `gorm:"type:json" json:"osc_receipt,omitempty"`
	SQLRevision   uint `gorm:"not null;default 0" json:"sql_revision"`
	Findings      JSON `gorm:"type:json" json:"findings,omitempty"`
	Plan          JSON `gorm:"type:json" json:"plan,omitempty"`
	RuleVersion   int  `gorm:"not null;default 0" json:"rule_version"`
	RulesSnapshot JSON `gorm:"type:json" json:"rules_snapshot,omitempty"`
	// AttemptState keeps aggregate retry evidence on the first detail, without a display row.
	AttemptState   string `gorm:"type:varchar(20);not null;default ''" json:"-"`
	ExecutionState string `gorm:"type:varchar(20);not null;default ''" json:"execution_state"`
	Affected       uint64 `gorm:"type:bigint unsigned;not null;default 0" json:"affected"`
	AffectedKnown  bool   `gorm:"not null;default false" json:"affected_known"`
	AffectUnit     string `gorm:"type:varchar(32);not null;default ''" json:"affect_unit"`
	ID             uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	WorkId         string `gorm:"type:varchar(50);not null;index:workId_idx" json:"work_id"`
	SQL            string `gorm:"type:longtext;not null" json:"sql"`
	State          string `gorm:"type:varchar(50);not null;" json:"state"`
	Affectrow      uint   `gorm:"type:int(50);not null;" json:"affect_row"`
	Time           string `gorm:"type:varchar(50);not null;" json:"time"`
	Error          string `gorm:"type:longtext" json:"error"`
}

// CoreOrderRelevant 工单相关人关联表:core_sql_orders.relevant JSON 列的
// 索引化镜像,专供审计列表按「相关人」过滤(原 JSON_SEARCH 全表扫)。
// JSON 列保留——详情页判相关人仍直读它,双写不双读。
type CoreOrderRelevant struct {
	ID       uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	WorkId   string `gorm:"type:varchar(50);not null;index:idx_relevant_user_work,priority:2" json:"work_id"`
	Username string `gorm:"type:varchar(50);not null;index:idx_relevant_user_work,priority:1" json:"username"`
}

type CoreSqlOrder struct {
	QueueState             string `gorm:"type:varchar(16);not null;default '';index:idx_order_queue" json:"queue_state"`
	QueueReason            string `gorm:"type:varchar(255);not null;default ''" json:"queue_reason"`
	QueueActor             string `gorm:"type:varchar(50);not null;default ''" json:"queue_actor"`
	QueueOwner             string `gorm:"type:varchar(64);not null;default ''" json:"-"`
	QueueHash              string `gorm:"type:char(64);not null;default ''" json:"-"`
	QueueAfter             string `gorm:"type:varchar(30);not null;default ''" json:"queue_after"`
	QueueAt                int64  `gorm:"not null;default 0" json:"queue_at"`
	QueueLimit             uint32 `gorm:"not null;default 0" json:"-"`
	QueueStep              int    `gorm:"not null;default 0" json:"-"`
	AssistantOrigin        bool   `gorm:"not null;default false" json:"-"`
	ExecutionAuthorization JSON   `gorm:"type:json" json:"-"`
	ID                     uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	WorkId                 string `gorm:"type:varchar(50);not null;index:workId_idx" json:"work_id"`
	Username               string `gorm:"type:varchar(50);not null;index:query_idx" json:"username"`
	// 组合索引供每分钟 cron 的(status,delay)/(status,execute_time)扫描:
	// 表上挂着 SQL/Text/OSCInfo 三个 longtext,没索引时每次都是全表聚类扫描。
	Status   uint   `gorm:"type:tinyint(2);not null;index:idx_order_status_delay,priority:1;index:idx_order_status_exectime,priority:1" json:"status"`
	Type     int    `gorm:"type:tinyint(2);not null" json:"type"` // 1 dml  0 ddl
	Backup   uint   `gorm:"type:tinyint(2);not null" json:"backup"`
	IDC      string `gorm:"type:varchar(50);not null" json:"idc"`
	Source   string `gorm:"type:varchar(50);not null" json:"source"`
	SourceId string `gorm:"type:varchar(200);not null;index:source_idx"  json:"source_id"`
	DataBase string `gorm:"type:varchar(50);not null" json:"data_base"`
	Table    string `gorm:"type:varchar(50);not null" json:"table"`
	// date_idx 供首页 banner 的「近 N 天」统计走范围扫（format: 2006-01-02 15:04）
	Date        string `gorm:"type:varchar(50);not null;index:date_idx" json:"date"`
	SQL         string `gorm:"type:longtext;not null" json:"sql"`
	Text        string `gorm:"type:longtext;not null" json:"text"`
	Assigned    string `gorm:"type:varchar(550);not null" json:"assigned"`
	Delay       string `gorm:"type:varchar(50);not null;default:'none';index:idx_order_status_delay,priority:2" json:"delay"`
	RealName    string `gorm:"type:varchar(50);not null" json:"real_name"`
	ExecuteTime string `gorm:"type:varchar(50);index:idx_order_status_exectime,priority:2" json:"execute_time"`
	CurrentStep int    `gorm:"type:int(50);not null default 1;" json:"current_step"`
	Relevant    JSON   `gorm:"type:json" json:"relevant"`
	OSCInfo     string `gorm:"type:longtext;default ''" json:"osc_info"`
	File        string `gorm:"type:varchar(200);not null;default ''" json:"file"`
	// 项目级工单（批量提交）批次号 = 项目工单号（项目内第一条子工单的自增 id），
	// 同一批次的子工单共享它；空字符串表示普通单工单，向后兼容
	BatchId string `gorm:"type:varchar(50);not null;default '';index:batch_idx" json:"batch_id"`
	// GroupKey 列表分组键：普通工单=自身工单号（自增 id），项目级工单=批次号。
	// 由提交链路在回填 work_id 的同一事务里写入，历史行由启动迁移回填。
	// 「我的工单/工单审核/记录」三处列表按它 GROUP BY 分页（common.GroupedOrderPage），
	// 取代原 IF(batch_id='',id,batch_id) 表达式分组（无法走索引，工单量大后全表扫+临时表）。
	//
	// 注意部署顺序：滚动发布时旧实例写入的新行该列为空，在新实例启动回填前会从分组列表
	// 中缺失；换完实例重启一次即恢复（与 AuthDatabase 列同类 caveat）。
	GroupKey string `gorm:"type:varchar(64);not null;default '';index:group_key_idx" json:"group_key"`
	// TxMode 工单级事务模式：1=开启。开启后执行时强制该工单的 DML 走事务
	//（引擎按规则集 DmlTransaction 开事务，此处按工单覆写，优先级高于规则集）。
	// MySQL 的 DDL 语句隐式提交、无法纳入事务，引擎仅对 DML 工单开事务。
	TxMode    uint   `gorm:"type:tinyint(2);not null;default 0" json:"tx_mode"`
	DDLMethod string `gorm:"type:varchar(16);not null;default:'native'" json:"ddl_method"`
	// 示例 SQL 必须由 DBA 修订并重新审批，版本确认后才能执行。
	NeedsDBAInput       bool   `gorm:"not null;default false" json:"needs_dba_input"`
	SQLReady            bool   `gorm:"not null;default false" json:"sql_ready"`
	SQLRevision         uint   `gorm:"not null;default 0" json:"sql_revision"`
	SQLPreparedBy       string `gorm:"type:varchar(50);not null;default ''" json:"sql_prepared_by"`
	SQLApprovedRevision uint   `gorm:"not null;default 0" json:"sql_approved_revision"`
	// 各引擎高危操作的 DBA 特批闭环。
	RequiresDBAApproval bool   `gorm:"type:tinyint(2);not null;default 0" json:"requires_dba_approval"`
	DBAApprovalStatus   string `gorm:"type:varchar(20);not null;default 'none'" json:"dba_approval_status"`
	DBAApprover         string `gorm:"type:varchar(50);not null;default ''" json:"dba_approver"`
	DBAApprovalReason   string `gorm:"type:longtext" json:"dba_approval_reason"`
	DBAApprovalTime     string `gorm:"type:varchar(30);not null;default ''" json:"dba_approval_time"`
}

const (
	DDLMethodNative = "native"
	DDLMethodGhost  = "gh-ost"
)

type CoreRollback struct {
	RecoveryPlan string `gorm:"type:longtext" json:"recovery_plan"`
	ID           uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	WorkId       string `gorm:"type:varchar(50);not null;index:workId_idx" json:"work_id"`
	SQL          string `gorm:"type:longtext;not null" json:"sql"`
}

type CoreDataSource struct {
	Connection       *api.ConnectionConfig `gorm:"serializer:json;type:longtext" json:"connection,omitempty"`
	ID               uint                  `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	IDC              string                `gorm:"type:varchar(50);not null" json:"idc"`
	Source           string                `gorm:"type:varchar(50);not null" json:"source"`
	IP               string                `gorm:"type:varchar(200);not null" json:"ip"`
	Port             int                   `gorm:"type:int(10);not null" json:"port"`
	Username         string                `gorm:"type:varchar(50);not null" json:"username"`
	Password         string                `gorm:"type:varchar(150);not null" json:"password"`
	IsQuery          int                   `gorm:"type:tinyint(2);not null" json:"is_query"` // 0写 1读 2读写
	FlowID           int                   `gorm:"type:int(100);not null" json:"flow_id"`
	SourceId         string                `gorm:"type:varchar(200);not null;index:source_idx"  json:"source_id"`
	ExcludeDbList    string                `gorm:"type:varchar(200);not null" json:"exclude_db_list"`
	InsulateWordList string                `gorm:"type:varchar(200);not null" json:"insulate_word_list"`
	Principal        string                `gorm:"type:varchar(150);not null" json:"principal"`
	CAFile           string                `gorm:"type:longtext;default ''" json:"ca_file"`
	Cert             string                `gorm:"type:longtext;default ''" json:"cert"`
	KeyFile          string                `gorm:"type:longtext;default ''" json:"key_file"`
	DBType           int                   `gorm:"type:int(5);not null;default 0" json:"db_type"` // 0 mysql 1 PostgreSQL 2 mongodb 3 redis 4 doris 5 hbase
	// AuthDatabase 认证库：MongoDB 的 authSource（空 = 默认 admin）。
	// 账号建在业务库上的部署必须显式配置，否则认证失败。列由 AutoMigrate 自动添加。
	AuthDatabase string `gorm:"type:varchar(64);not null;default ''" json:"auth_database"`
	RuleId       int    `gorm:"type:int(100);not null;default 0" json:"rule_id"`
	// IsProduction 是否生产数据源：审核侧对生产写入给出「补影响面/回滚」提示。
	// 列由 AutoMigrate 自动添加。
	IsProduction bool `gorm:"type:tinyint(2);not null;default 0" json:"is_production"`
	// EnvironmentTag 环境标签（production / pre-production / test 等）。
	// 生产强制审核按标签批量启用；空标签时兼容 IsProduction。
	EnvironmentTag string `gorm:"type:varchar(32);not null;default ''" json:"environment_tag"`
}

type CoreGrained struct {
	ID       uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	Username string `gorm:"type:varchar(50);not null;index:user_idx" json:"username"`
	Group    JSON   `gorm:"type:json" json:"group"`
}

type CoreRoleGroup struct {
	ID          uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	Name        string `gorm:"type:varchar(50);not null" json:"name"`
	Permissions JSON   `gorm:"type:json" json:"permissions"`
	GroupId     string `gorm:"type:varchar(200);not null;index:group_idx"  json:"group_id"`
}

type CoreQueryOrder struct {
	ID     uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	WorkId string `gorm:"type:varchar(50);not null;index:workId_idx" json:"work_id"`
	// 查询页 WS 审核模式下每条消息都按 username+status 查这张表(无限增长)
	Username     string `gorm:"type:varchar(50);not null;index:idx_query_order_username" json:"username"`
	Date         string `gorm:"type:varchar(50);not null;index:date_idx" json:"date"`
	ApprovalTime string `gorm:"type:varchar(50);not null" json:"approval_time"`
	Text         string `gorm:"type:longtext;not null" json:"text"`
	Assigned     string `gorm:"type:varchar(50);not null" json:"assigned"`
	RealName     string `gorm:"type:varchar(50);not null" json:"real_name"`
	Export       uint   `gorm:"type:tinyint(2);not null" json:"export"`
	SourceId     string `gorm:"type:varchar(200);not null;index:source_idx"  json:"source_id"`
	Status       int    `gorm:"type:tinyint(2);not null;index:status_idx" json:"status"`
}

type CoreQueryRecord struct {
	ID     uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	WorkId string `gorm:"type:varchar(50);not null;index:workId_idx" json:"work_id"`
	SQL    string `gorm:"type:longtext;not null" json:"sql"`
	ExTime int    `gorm:"type:int(10);not null" json:"ex_time"`
	Time   string `gorm:"type:varchar(50);not null" json:"time"`
	Source string `gorm:"type:varchar(50);not null" json:"source"`
	Schema string `gorm:"type:varchar(50);not null" json:"schema"`
	// Audit 查询侧规则审核的命中说明（MongoDB 查询才有；引擎不可用/无命中时为空或说明原因）。
	// 列的自动迁移由启动时的 AutoMigrate 完成，不需要手写迁移脚本。
	//
	// 注意部署顺序：这一列由新版本启动时加上（NOT NULL、无默认值），
	// 若此时仍有**旧版本实例**在跑，它的 INSERT 不带该列会报 1364
	// （错误被忽略，表现为那段窗口内查询日志缺失）。滚动发布时先换完实例即可。
	Audit string `gorm:"type:longtext;not null" json:"audit"`
}

type CoreAutoTask struct {
	ID        uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	Name      string `gorm:"type:varchar(50);not null" json:"name"`
	Source    string `gorm:"type:varchar(50);not null" json:"source"`
	SourceId  string `gorm:"type:varchar(200);not null;index:source_idx"  json:"source_id"`
	DataBase  string `gorm:"type:varchar(50);not null" json:"data_base"`
	Table     string `gorm:"type:varchar(50);not null" json:"table"`
	Tp        int    `gorm:"type:tinyint(2);not null" json:"tp"` // 0 insert 1 update 2delete
	Affectrow uint   `gorm:"type:int(50);not null default 0;" json:"affect_rows"`
	Status    int    `gorm:"type:tinyint(2);not null default 0" json:"status"` // 0 close 1 on
	TaskId    string `gorm:"type:varchar(200);not null;index:task_idx"  json:"task_id"`
	IDC       string `gorm:"type:varchar(50);not null" json:"idc"`
}

type CoreWorkflowTpl struct {
	ID     uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	Source string `gorm:"type:varchar(50);not null;index:source_idx" json:"source"`
	Steps  JSON   `gorm:"type:json" json:"steps"`
}

type CoreWorkflowDetail struct {
	ID       uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	WorkId   string `gorm:"type:varchar(50);not null;index:workId_idx" json:"work_id"`
	Username string `gorm:"type:varchar(50);not null;index:query_idx" json:"username"`
	Time     string `gorm:"type:varchar(50);not null;" json:"time"`
	Action   string `gorm:"type:varchar(550);not null;" json:"action"`
}

type CoreOrderComment struct {
	ID       uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	WorkId   string `gorm:"type:varchar(50);not null;index:workId_idx" json:"work_id"`
	Username string `gorm:"type:varchar(50);not null;" json:"username"`
	Content  string `gorm:"type:longtext;" json:"content"`
	Time     string `gorm:"type:varchar(50);not null" json:"time"`
}

type CoreRules struct {
	ID        uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	Desc      string `gorm:"type:longtext;not null" json:"desc"`
	AuditRole JSON   `gorm:"type:json;" json:"audit_role"`
	// Definition 是 MongoDB 数据源规则集；AuditRole 是其扁平映射，供引擎请求使用。
	Definition JSON   `gorm:"type:json;" json:"definition"`
	Dialect    string `gorm:"type:varchar(32);not null;default ''" json:"dialect"`
	Scope      string `gorm:"type:varchar(32);not null;default ''" json:"scope"`
}

// CoreCustomRule 用户自定义审核规则：对提交的 SQL 文本做正则匹配，命中即按级别拦截/提示。
// 内置规则编译在引擎里无法在线新增，这里补的是"文本层"校验，不做语法级判断。
type CoreCustomRule struct {
	ID   uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	Name string `gorm:"type:varchar(100);not null" json:"name"`
	Desc string `gorm:"type:varchar(255);not null;default ''" json:"desc"`
	// Pattern 正则（Go RE2，无回溯风险），由保存接口校验可编译
	Pattern string `gorm:"type:text;not null" json:"pattern"`
	// Level: error = 拦截，warning = 仅提示
	Level   string `gorm:"type:varchar(16);not null;default 'error'" json:"level"`
	Enabled uint   `gorm:"type:tinyint(2);not null;default 1" json:"enabled"`
}

// CoreRuleSetHistory 记录审核规则集的每次变更，用于审计与一键回滚。
// RuleId 语义：0 = 全局规则（core_global_configurations.audit_role），>0 = core_rules.id。
type CoreRuleSetHistory struct {
	ID        uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	RuleId    uint   `gorm:"type:int(11);not null;index:rule_idx" json:"rule_id"`
	Before    JSON   `gorm:"type:json;" json:"before"`
	After     JSON   `gorm:"type:json;" json:"after"`
	Operator  string `gorm:"type:varchar(50);not null" json:"operator"`
	Note      string `gorm:"type:varchar(255)" json:"note"`
	CreatedAt string `gorm:"type:varchar(30);not null" json:"created_at"`
}

type CoreTotalTickets struct {
	ID         uint   `gorm:"primary_key;AUTO_INCREMENT" json:"id"`
	Date       string `gorm:"type:varchar(50);not null;index:date_idx" json:"date"`
	TotalOrder int64  `gorm:"type:int(50);not null" json:"total_order"`
	TotalQuery int64  `gorm:"type:int(50);not null" json:"total_query"`
}
