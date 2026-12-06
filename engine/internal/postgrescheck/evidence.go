package postgrescheck

import (
	"encoding/json"
	"engine/api"
	"engine/internal/sqltext"
	"fmt"
	"strings"
	"time"
)

type Relation struct {
	Schema                 string          `json:"schema"`
	Name                   string          `json:"name"`
	OID                    uint64          `json:"oid"`
	Kind                   string          `json:"kind"`
	Bytes                  int64           `json:"bytes"`
	EstimatedRows          float64         `json:"estimated_rows"`
	Readable               bool            `json:"readable"`
	Writable               bool            `json:"writable"`
	SchemaWritable         bool            `json:"schema_writable"`
	Owner                  bool            `json:"owner"`
	Protected              bool            `json:"protected"`
	RLS                    bool            `json:"rls"`
	Partition              bool            `json:"partition"`
	Triggers               int             `json:"triggers"`
	ForeignKeys            int             `json:"foreign_keys"`
	KeyColumns             []string        `json:"key_columns"`
	SensitiveColumns       []string        `json:"sensitive_columns"`
	InvalidIndexes         int             `json:"invalid_indexes"`
	UnvalidatedConstraints int             `json:"unvalidated_constraints"`
	StatisticsAgeHours     *float64        `json:"statistics_age_hours"`
	DeadTuples             int64           `json:"dead_tuples"`
	Dependencies           json.RawMessage `json:"dependencies"`
	Declaration            bool            `json:"declaration"`
}

type Instance struct {
	Version             int      `json:"version"`
	Product             string   `json:"product"`
	SystemID            string   `json:"system_id"`
	Role                string   `json:"role"`
	Recovery            bool     `json:"recovery"`
	Superuser           bool     `json:"superuser"`
	BypassRLS           bool     `json:"bypass_rls"`
	SettingsHash        string   `json:"settings_hash"`
	WorkMemKB           int      `json:"work_mem_kb"`
	TempFileKB          int      `json:"temp_file_kb"`
	Parallel            int      `json:"parallel"`
	HashMultiplier      float64  `json:"hash_multiplier"`
	Active              int      `json:"active"`
	OldestTransactionMS float64  `json:"oldest_transaction_ms"`
	OldestSnapshotMS    float64  `json:"oldest_snapshot_ms"`
	Blocked             int      `json:"blocked"`
	ReplicationLagBytes *float64 `json:"replication_lag_bytes"`
	ArchiveFailures     int64    `json:"archive_failures"`
	Monitoring          bool     `json:"monitoring"`
	ReadOnly            bool     `json:"read_only"`
	ObservedAt          string   `json:"observed_at"`
}

func EvidenceRules(t []sqltext.Token, s Statement, cfg api.PostgresRules, inst *Instance, rels []Relation) (out []api.Finding) {
	defer func() { out = ApplyPolicy(out, cfg) }()
	add := func(id, category, status, action, reason, message string, evidence any) {
		f := Finding(id, category, status, action, reason, message)
		f.Source = "pg_catalog/pg_stat"
		f.EvidenceTime = time.Now().UTC().Format(time.RFC3339Nano)
		f.Evidence, _ = json.Marshal(evidence)
		out = append(out, f)
	}
	pass := func(id, category, message string, evidence any) {
		add(id, category, "PASS", "ALLOW", "", message, evidence)
	}
	deny := func(id, category, message string, evidence any) {
		add(id, category, "HIT", "DENY", "", message, evidence)
	}
	warn := func(id, category, message string, evidence any) {
		add(id, category, "HIT", "WARN", "", message, evidence)
	}
	unknown := func(id, category, message string) {
		add(id, category, "UNKNOWN", "DENY", "METADATA_UNAVAILABLE", message, nil)
	}
	write := s.Kind != "query"
	if inst == nil {
		for _, id := range []string{"PostgresObjectPermission", "PostgresExtensionAuthorization", "PostgresAuditEvidence", "PostgresSessionTimeout", "PostgresTransactionAge", "PostgresLockWait", "PostgresInstanceHealth", "PostgresSessionIsolation"} {
			unknown(id, "engine", "实例或监控目录证据不可用")
		}
		return out
	}
	cap := api.PostgresCapability{}
	_ = api.DecodePostgresPolicy(cfg.PostgresCapabilityJSON, &cap)
	expiry, err := time.Parse(time.RFC3339, cap.ValidUntil)
	if err != nil || !expiry.After(time.Now()) || cap.Version != inst.Version || cap.Role != inst.Role || cap.SystemID != inst.SystemID || cap.SettingsHash != inst.SettingsHash || cap.Product != inst.Product || !cap.Cancellation || !cap.TempLimit || !cap.Monitoring {
		add("PostgresAuditEvidence", "security", "UNKNOWN", "DENY", "CAPABILITY_UNVERIFIED", "实例版本、角色、参数、取消/临时空间/监控能力未验收或已失效", inst)
	} else {
		pass("PostgresAuditEvidence", "security", "实例能力签发与实际版本、角色及参数匹配", inst)
	}
	if inst.Superuser || inst.BypassRLS {
		deny("PostgresObjectPermission", "security", "普通入口不能使用超级用户或 BYPASSRLS 账号", inst)
	} else {
		pass("PostgresObjectPermission", "security", "当前角色受数据库权限约束；随后原生校验目标列及操作权限", inst.Role)
	}
	has := func(word string) bool { return contains(t, word) }
	governance := map[string]api.ObjectGovernance{}
	_ = api.DecodePostgresPolicy(cfg.PostgresGovernanceJSON, &governance)
	protected := splitNames(cfg.PostgresProtectedObjects)
	sensitive := splitNames(cfg.PostgresSensitiveColumns)
	for _, rel := range rels {
		name := rel.Schema + "." + rel.Name
		if rel.Declaration {
			if !rel.SchemaWritable {
				deny("PostgresObjectPermission", "security", "目标 schema 无 CREATE 权限", rel)
			}
		} else if write && !rel.Writable || !write && !rel.Readable {
			deny("PostgresObjectPermission", "security", "目标对象操作权限不足", rel)
		}
		if rel.RLS || rel.Kind != "r" && !rel.Declaration || rel.Partition {
			deny("PostgresExtensionAuthorization", "security", "RLS、视图、FDW、分区及继承行为没有本次可信证明，规划前拒绝", rel)
		}
		if rel.Kind == "f" {
			deny("PostgresRemoteRead", "query", "外部关系的远端负载与规划回调未获批准", rel)
		}
		if write && (protected[name] || protected[rel.Name] || rel.Protected) {
			deny("PostgresProtectedObjectWrite", "write", "保护对象禁止普通写入；需要业务及数据责任人的专项授权", rel)
			if s.Kind == "ddl" {
				deny("PostgresDestructiveDDL", "table", "保护对象不允许破坏性 DDL", rel)
			}
		}
		for full := range sensitive {
			parts := strings.Split(full, ".")
			col := parts[len(parts)-1]
			matches := len(parts) == 1 || strings.Join(parts[:len(parts)-1], ".") == name
			if matches && (has(col) || has("*")) {
				id := "PostgresSensitiveDataAccess"
				if write {
					id = "PostgresProtectedObjectWrite"
				}
				deny(id, "security", "包含未授权敏感列或无法解除血缘的星号结果", map[string]string{"object": name, "column": col})
			}
		}
		if s.Kind == "ddl" {
			g, ok := governance[name]
			if !ok || g.Owner == "" || g.Purpose == "" || g.Classification == "" || g.Retention == "" || g.RecoveryReference == "" {
				deny("PostgresObjectGovernance", "table", "缺少对象负责人、用途、等级、保留及恢复来源", name)
			} else {
				pass("PostgresObjectGovernance", "table", "对象治理及恢复来源已登记", g)
			}
			if rel.Bytes > int64(cfg.PostgresMaxRelationBytes) && cfg.PostgresMaxRelationBytes > 0 && s.Command == "CREATE" && has("INDEX") && !s.Autocommit {
				add("PostgresBlockingIndex", "index", "HIT", "REQUIRE_APPROVAL", "", "对象规模超过实例门槛，普通建索引可能阻塞写入；评审并发方案", rel)
			} else {
				pass("PostgresBlockingIndex", "index", "按目标关系规模和并发模式评估，不一律强制并发索引", rel)
			}
			if rel.Partition && s.Autocommit {
				deny("PostgresPartitionConcurrentIndex", "index", "分区对象未签发该并发索引能力", rel)
			} else {
				pass("PostgresPartitionConcurrentIndex", "index", "未对分区父表使用未验证的并发命令", rel)
			}
			if rel.InvalidIndexes > 0 {
				deny("PostgresIndexValidity", "index", "目标已有无效/未就绪索引，必须先核实残留及唯一性影响", rel)
			} else {
				pass("PostgresIndexValidity", "index", "当前目录未发现无效索引；执行后仍需再次核验", rel)
			}
			if rel.UnvalidatedConstraints > 0 {
				warn("PostgresConstraintValidation", "table", "目录中存在未验证约束，需登记后续核验义务", rel)
			}
		}
		if s.Kind == "dml" {
			if rel.Triggers > 0 || rel.ForeignKeys > 0 {
				deny("PostgresWriteSideEffect", "write", "触发器或相关外键扩展写集合，普通入口无法证明全部副作用", rel)
			} else {
				pass("PostgresWriteSideEffect", "write", "未发现用户触发器及相关外键级联", rel)
			}
			keyChange := false
			if s.Command == "UPDATE" {
				set := sqltext.Find(t, "SET", 0)
				end := sqltext.Find(t, "WHERE", 0)
				if set >= 0 && end > set {
					for _, tok := range t[set+1 : end] {
						for _, key := range rel.KeyColumns {
							if sqltext.Name(tok) == key {
								keyChange = true
							}
						}
					}
				}
			}
			if keyChange {
				add("PostgresKeyColumnChange", "write", "HIT", "REQUIRE_APPROVAL", "", "修改主键、引用键或路由关键列，必须补充完整性证明", rel.KeyColumns)
			} else {
				pass("PostgresKeyColumnChange", "write", "未检测到目录关键列修改", rel.KeyColumns)
			}
			if rel.DeadTuples > 0 {
				warn("PostgresBatchWritePressure", "write", "已有死元组；本次写入仍会产生 WAL/清理压力，不自动 VACUUM FULL", rel)
			} else {
				pass("PostgresBatchWritePressure", "write", "已采集死元组估算与复制健康，非精确 WAL 预测", rel)
			}
		}
		if s.Kind == "query" || s.Kind == "dml" {
			maxAge := cfg.PostgresMaxStatisticsAgeHours
			if maxAge == 0 {
				maxAge = 24
			}
			if !rel.Declaration && (rel.StatisticsAgeHours == nil || *rel.StatisticsAgeHours > float64(maxAge)) {
				add("PostgresStatisticsFreshness", "query", "UNKNOWN", "WARN", "STATISTICS_UNAVAILABLE", "统计缺失或超过门槛，计划估算可信度受限；不自动 ANALYZE", rel)
			} else {
				pass("PostgresStatisticsFreshness", "query", "已采集统计时间；统计仍为估算", rel)
			}
		}
	}
	// No relation still has a defined permission/security decision (SELECT constants).
	pass("PostgresSensitiveDataAccess", "security", "结果继续受平台字段权限与保守脱敏控制；配置的敏感列命中单独拒绝", nil)
	pass("PostgresExtensionAuthorization", "security", "后续可信对象/函数检查仍须通过，审批不能覆盖拒绝", nil)
	if len(rels) == 0 {
		add("PostgresStatisticsFreshness", "query", "NOT_APPLICABLE", "ALLOW", "NO_BASE_RELATION", "无基表统计依赖", nil)
	}
	pass("PostgresSessionTimeout", "engine", "受控会话已设置语句、取锁、空闲事务及执行总预算", nil)
	if s.Kind == "ddl" {
		pass("PostgresDDLLockBudget", "engine", "会话已设置受控 lock_timeout；不将其解释为整单持锁时限", nil)
	}
	maxAge := cfg.PostgresMaxSnapshotAgeMS
	if maxAge == 0 {
		maxAge = 60000
	}
	if inst.OldestTransactionMS > float64(maxAge) || inst.OldestSnapshotMS > float64(maxAge) {
		add("PostgresTransactionAge", "engine", "HIT", "DENY", "", "实例存在超过预算的事务或长快照，延后本任务，不终止其他会话", inst)
	} else {
		pass("PostgresTransactionAge", "engine", "按 xact_start 和 backend_xmin 检查事务及快照年龄", inst)
	}
	if inst.Blocked > 0 {
		deny("PostgresLockWait", "engine", "实例已有阻塞队列，延后本任务，不终止无关阻塞者", inst)
	} else {
		pass("PostgresLockWait", "engine", "目录采样未发现阻塞队列；执行时仍受 lock_timeout 约束", inst)
	}
	if s.Autocommit && inst.OldestTransactionMS > 2000 {
		add("PostgresConcurrentIndexConflict", "index", "HIT", "REQUIRE_APPROVAL", "", "并发索引可能等待长事务，须评估冲突及窗口", inst)
	} else {
		pass("PostgresConcurrentIndexConflict", "index", "已采集长事务及活动会话，运行期间仍需监控", inst)
	}
	maxActive := cfg.PostgresMaxActiveSessions
	if maxActive == 0 {
		maxActive = 20
	}
	unhealthy := !inst.Monitoring || inst.Active > maxActive || inst.ArchiveFailures > 0 || cfg.PostgresMaxReplicationLagBytes > 0 && (inst.ReplicationLagBytes == nil || *inst.ReplicationLagBytes > float64(cfg.PostgresMaxReplicationLagBytes))
	if unhealthy {
		deny("PostgresInstanceHealth", "engine", "活动会话、归档或复制健康证据不满足接纳预算", inst)
	} else {
		pass("PostgresInstanceHealth", "engine", "按活动/阻塞、归档及复制采样接纳；不声称数据库提供单查询 CPU 硬限制", inst)
	}
	if inst.Recovery && write {
		deny("PostgresQueryTargetHealth", "query", "备库拒绝写入", inst)
	} else if inst.Recovery {
		warn("PostgresQueryTargetHealth", "query", "备库长快照可能与恢复冲突；受独立快照及取消预算约束", inst)
	} else {
		pass("PostgresQueryTargetHealth", "query", "当前为主库，重查询还需通过计划与资源门槛", inst)
	}
	maxWork := cfg.PostgresMaxWorkMemKB
	if maxWork == 0 {
		maxWork = 4096
	}
	maxTemp := cfg.PostgresMaxTempFileKB
	if maxTemp == 0 {
		maxTemp = 65536
	}
	if inst.WorkMemKB > maxWork || inst.TempFileKB < 0 || inst.TempFileKB > maxTemp || inst.Parallel > cfg.PostgresMaxParallelWorkers {
		deny("PostgresQueryResourceBudget", "query", "实际 work_mem、临时文件或并行参数超过规则预算", inst)
	} else {
		pass("PostgresQueryResourceBudget", "query", "实际参数在预算内；多算子/Hash/并行仍可能叠加内存，计划另行评估", inst)
	}
	pass("PostgresSessionIsolation", "engine", "执行连接固定并销毁，search_path 限定 pg_catalog", nil)
	for _, id := range []string{"PostgresApprovalIntegrity", "PostgresUnknownWriteRetry", "PostgresPreCommitValidation", "PostgresTransactionFailure", "PostgresCancellationCleanup", "PostgresCommitOutcome", "PostgresDuplicateExecution", "PostgresQueryRuntimeLimit"} {
		add(id, "engine", "NOT_APPLICABLE", "ALLOW", "RUNTIME_ONLY", "在提交、结果核验、取消或持久化领取阶段检查，预检不声称已执行", nil)
	}
	if s.Kind == "dml" {
		pass("PostgresProtectedObjectWrite", "write", "已检查配置的保护表及敏感字段", nil)
		pass("PostgresWriteTransactionBudget", "write", fmt.Sprintf("单次事务总时限 %d ms；不自动分批或重试", TransactionMS(cfg)), nil)
	}
	return out
}

func TransactionMS(cfg api.PostgresRules) int {
	if cfg.PostgresMaxTransactionMS > 0 {
		return cfg.PostgresMaxTransactionMS
	}
	return 60000
}
func splitNames(s string) map[string]bool {
	out := map[string]bool{}
	for _, name := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' }) {
		out[name] = true
	}
	return out
}
