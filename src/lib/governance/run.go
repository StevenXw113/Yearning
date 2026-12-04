package governance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"Yearning-go/src/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type FrozenStage struct {
	model.FlowStage
	SourceName     string     `json:"source_name"`
	SourceIdentity string     `json:"source_identity"`
	DBType         int        `json:"db_type"`
	Rules          model.JSON `json:"rules"`
	RuleDefinition model.JSON `json:"rule_definition,omitempty"`
}

type SnapshotDocument struct {
	Name                 string         `json:"name"`
	Kind                 model.FlowKind `json:"kind"`
	Stages               []FrozenStage  `json:"stages"`
	GrantDurationMinutes int            `json:"grant_duration_minutes,omitempty"`
}

type FreezeRequest struct {
	FlowID               uint   `json:"flow_id"`
	FlowVersion          uint   `json:"flow_version"`
	SQL                  string `json:"sql"`
	Purpose              string `json:"purpose"`
	GrantDurationMinutes int    `json:"grant_duration_minutes,omitempty"`
}

type RunDetail struct {
	Run      model.V4FlowRun      `json:"run"`
	Snapshot model.V4FlowSnapshot `json:"snapshot"`
	Events   []model.V4FlowEvent  `json:"events"`
}

func hashBytes(value []byte) string {
	hash := sha256.Sum256(value)
	return hex.EncodeToString(hash[:])
}

// FingerprintSource binds the execution target without retaining credentials in the snapshot.
func FingerprintSource(source *model.CoreDataSource) (string, error) {
	identity := struct {
		SourceID     string `json:"source_id"`
		IP           string `json:"ip"`
		Port         int    `json:"port"`
		Username     string `json:"username"`
		DBType       int    `json:"db_type"`
		IsQuery      int    `json:"is_query"`
		AuthDatabase string `json:"auth_database"`
		Connection   any    `json:"connection"`
	}{source.SourceId, source.IP, source.Port, source.Username, source.DBType, source.IsQuery, source.AuthDatabase, source.Connection}
	data, err := json.Marshal(identity)
	if err != nil {
		return "", err
	}
	return hashBytes(data), nil
}

// Freeze creates an approval record. It does not execute SQL or replace v4 precheck submission gates.
func Freeze(db *gorm.DB, actor string, input FreezeRequest) (RunDetail, error) {
	var result RunDetail
	purpose, err := textField(input.Purpose, "申请用途", 2000)
	if err != nil {
		return result, err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if _, err := CurrentUser(tx, actor); err != nil {
			return err
		}
		var row model.V4Flow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND archived = ?", input.FlowID, false).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if !row.Enabled {
			return invalid("流程已停用")
		}
		if input.FlowVersion == 0 || input.FlowVersion != row.Version {
			return ErrConflict
		}
		allowed, err := CanSubmit(tx, actor, row.ID)
		if err != nil {
			return err
		}
		if !allowed {
			return ErrForbidden
		}
		flow, err := decodeFlow(&row)
		if err != nil {
			return err
		}
		if err := validateDefinition(tx, &flow.FlowDefinition); err != nil {
			return err
		}
		if flow.Kind == model.FlowChangeReview && strings.TrimSpace(input.SQL) == "" {
			return invalid("变更流程必须提供 SQL 以冻结内容摘要")
		}
		if len(input.SQL) > 4*1024*1024 {
			return invalid("SQL 超过 4 MiB 请求限制")
		}
		if flow.Kind == model.FlowQueryAccess && strings.TrimSpace(input.SQL) != "" {
			return invalid("查询授权审批访问资格，不接收 SQL")
		}
		document := SnapshotDocument{Name: flow.Name, Kind: flow.Kind, Stages: make([]FrozenStage, 0, len(flow.Stages))}
		if flow.Kind == model.FlowQueryAccess {
			duration := input.GrantDurationMinutes
			if duration == 0 {
				duration = 60
			}
			if duration < 5 || duration > 1440 {
				return invalid("查询授权时长必须为 5–1440 分钟")
			}
			document.GrantDurationMinutes = duration
		}
		for _, stage := range flow.Stages {
			var source model.CoreDataSource
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("source_id = ?", stage.SourceID).First(&source).Error; err != nil {
				return err
			}
			identity, err := FingerprintSource(&source)
			if err != nil {
				return err
			}
			frozen := FrozenStage{FlowStage: stage, SourceName: source.Source, SourceIdentity: identity, DBType: source.DBType}
			if stage.RuleID == 0 {
				var global model.CoreGlobalConfiguration
				if err := tx.Select("id, audit_role").First(&global).Error; err != nil {
					return err
				}
				frozen.Rules = append(model.JSON{}, global.AuditRole...)
			} else {
				var rules model.CoreRules
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&rules, stage.RuleID).Error; err != nil {
					return err
				}
				frozen.Rules = append(model.JSON{}, rules.AuditRole...)
				frozen.RuleDefinition = append(model.JSON{}, rules.Definition...)
			}
			if len(frozen.Rules) == 0 || !json.Valid(frozen.Rules) {
				return invalid("阶段 %s 的审核规则缺失或损坏", stage.Name)
			}
			if len(frozen.RuleDefinition) > 0 && !json.Valid(frozen.RuleDefinition) {
				return invalid("阶段 %s 的规则定义损坏", stage.Name)
			}
			document.Stages = append(document.Stages, frozen)
		}
		encoded, err := json.Marshal(document)
		if err != nil {
			return err
		}
		id := uuid.NewString()
		sqlHash := ""
		if flow.Kind == model.FlowChangeReview {
			sqlHash = hashBytes([]byte(input.SQL))
		}
		snapshot := model.V4FlowSnapshot{ID: id, FlowID: flow.ID, Version: flow.Version, Submitter: actor, Kind: flow.Kind, SQLHash: sqlHash, Purpose: purpose, Document: encoded}
		if err := tx.Create(&snapshot).Error; err != nil {
			return err
		}
		run := model.V4FlowRun{ID: id, Status: model.RunApprovalPending, Stage: 0, ApprovalStep: 0, Version: 1}
		if err := tx.Create(&run).Error; err != nil {
			return err
		}
		participants := map[string]bool{actor: true}
		for _, stage := range document.Stages {
			for _, step := range stage.ApprovalSteps {
				for _, user := range step.Approvers {
					participants[user] = true
				}
			}
			for _, user := range stage.Executors {
				participants[user] = true
			}
		}
		names := make([]string, 0, len(participants))
		for user := range participants {
			names = append(names, user)
		}
		slices.Sort(names)
		rows := make([]model.V4RunParticipant, 0, len(names))
		for _, name := range names {
			rows = append(rows, model.V4RunParticipant{RunID: id, Username: name})
		}
		if err := tx.CreateInBatches(rows, 200).Error; err != nil {
			return err
		}
		event := model.V4FlowEvent{RunID: id, Version: 1, Actor: actor, Action: "submitted", Stage: 0, Step: 0, Reason: purpose}
		if err := tx.Create(&event).Error; err != nil {
			return err
		}
		result = RunDetail{Run: run, Snapshot: snapshot, Events: []model.V4FlowEvent{event}}
		return nil
	})
	return result, err
}

func participant(db *gorm.DB, actor, runID string) error {
	if _, err := CurrentUser(db, actor); err != nil {
		return err
	}
	var row model.V4RunParticipant
	if err := db.Where("run_id = ? AND username = ?", runID, actor).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return err
	}
	if row.Username != actor || row.RunID != runID {
		return ErrNotFound
	}
	return nil
}

func ListRuns(db *gorm.DB, actor string) ([]model.V4FlowRun, error) {
	if _, err := CurrentUser(db, actor); err != nil {
		return nil, err
	}
	var participants []model.V4RunParticipant
	if err := db.Where("username = ?", actor).Find(&participants).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(participants))
	for _, participant := range participants {
		if participant.Username == actor {
			ids = append(ids, participant.RunID)
		}
	}
	rows := []model.V4FlowRun{}
	if len(ids) == 0 {
		return rows, nil
	}
	err := db.Where("id IN ?", ids).Order("updated_at DESC").Limit(200).Find(&rows).Error
	return rows, err
}

func GetRun(db *gorm.DB, actor, runID string) (RunDetail, error) {
	var result RunDetail
	if err := participant(db, actor, runID); err != nil {
		return result, err
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", runID).First(&result.Run).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", runID).First(&result.Snapshot).Error; err != nil {
			return err
		}
		result.Events = []model.V4FlowEvent{}
		return tx.Where("run_id = ?", runID).Order("version").Find(&result.Events).Error
	})
	return result, err
}

func loadLockedRun(tx *gorm.DB, runID string, version uint) (model.V4FlowRun, model.V4FlowSnapshot, SnapshotDocument, error) {
	var run model.V4FlowRun
	var snapshot model.V4FlowSnapshot
	var document SnapshotDocument
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", runID).First(&run).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = ErrNotFound
		}
		return run, snapshot, document, err
	}
	if version == 0 || version != run.Version {
		return run, snapshot, document, ErrConflict
	}
	if err := tx.Where("id = ?", runID).First(&snapshot).Error; err != nil {
		return run, snapshot, document, err
	}
	if err := json.Unmarshal(snapshot.Document, &document); err != nil {
		return run, snapshot, document, fmt.Errorf("decode frozen document: %w", err)
	}
	if run.Stage < 0 || run.Stage >= len(document.Stages) {
		return run, snapshot, document, errors.New("invalid frozen stage index")
	}
	return run, snapshot, document, nil
}

type Decision struct {
	Version uint   `json:"version"`
	Action  string `json:"action"`
	Reason  string `json:"reason"`
}

func Decide(db *gorm.DB, actor, runID string, decision Decision) (model.V4FlowRun, error) {
	var updated model.V4FlowRun
	if decision.Action != "approve" && decision.Action != "reject" {
		return updated, invalid("操作必须是 approve 或 reject")
	}
	decision.Reason = strings.TrimSpace(decision.Reason)
	if utf8.RuneCountInString(decision.Reason) > 2000 || (decision.Action == "reject" && decision.Reason == "") {
		return updated, invalid("拒绝时必须填写原因，原因最多 2000 字符")
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := participant(tx, actor, runID); err != nil {
			return err
		}
		run, snapshot, document, err := loadLockedRun(tx, runID, decision.Version)
		if err != nil {
			return err
		}
		stage := document.Stages[run.Stage]
		if run.Status != model.RunApprovalPending || run.ApprovalStep < 0 || run.ApprovalStep >= len(stage.ApprovalSteps) {
			return ErrConflict
		}
		if !slices.Contains(stage.ApprovalSteps[run.ApprovalStep].Approvers, actor) {
			return ErrForbidden
		}
		event := model.V4FlowEvent{RunID: runID, Actor: actor, Action: decision.Action, Stage: run.Stage, Step: run.ApprovalStep, Reason: decision.Reason}
		if decision.Action == "reject" {
			run.Status = model.RunRejected
		} else if run.ApprovalStep+1 < len(stage.ApprovalSteps) {
			run.ApprovalStep++
		} else if snapshot.Kind == model.FlowQueryAccess {
			if document.GrantDurationMinutes < 5 || document.GrantDurationMinutes > 1440 {
				return errors.New("invalid frozen grant duration")
			}
			var source model.CoreDataSource
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("source_id = ?", stage.SourceID).First(&source).Error; err != nil {
				return err
			}
			identity, err := FingerprintSource(&source)
			if err != nil {
				return err
			}
			if source.SourceId != stage.SourceID || identity != stage.SourceIdentity {
				return invalid("数据源身份已改变，不能授予访问资格")
			}
			grant := model.V4QueryGrant{ID: uuid.NewString(), RunID: run.ID, Username: snapshot.Submitter, SourceID: stage.SourceID, SourceIdentity: stage.SourceIdentity, Database: stage.Database, ExpiresAt: time.Now().UTC().Add(time.Duration(document.GrantDurationMinutes) * time.Minute)}
			if err := tx.Create(&grant).Error; err != nil {
				return err
			}
			run.Status = model.RunGrantApproved
		} else {
			run.Status = model.RunExecutionPending
		}
		if err := persistTransition(tx, &run, &event); err != nil {
			return err
		}
		updated = run
		return nil
	})
	return updated, err
}

func persistTransition(tx *gorm.DB, run *model.V4FlowRun, event *model.V4FlowEvent) error {
	previous := run.Version
	run.Version++
	run.UpdatedAt = time.Now().UTC()
	result := tx.Model(&model.V4FlowRun{}).Where("id = ? AND version = ?", run.ID, previous).Updates(map[string]any{
		"status": run.Status, "stage": run.Stage, "approval_step": run.ApprovalStep, "version": run.Version, "execution_id": run.ExecutionID, "updated_at": run.UpdatedAt,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrConflict
	}
	event.Version = run.Version
	return tx.Create(event).Error
}

type ExecutionClaim struct {
	RunID       string      `json:"run_id"`
	ExecutionID string      `json:"execution_id"`
	Version     uint        `json:"version"`
	Actor       string      `json:"actor"`
	Stage       FrozenStage `json:"stage"`
	SQLHash     string      `json:"sql_hash"`
}

// ClaimExecution is for a trusted execution adapter. No HTTP endpoint calls it until preflight is integrated.
func ClaimExecution(db *gorm.DB, actor, runID string, version uint, sql string) (ExecutionClaim, error) {
	var claim ExecutionClaim
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := participant(tx, actor, runID); err != nil {
			return err
		}
		run, snapshot, document, err := loadLockedRun(tx, runID, version)
		if err != nil {
			return err
		}
		stage := document.Stages[run.Stage]
		if run.Status != model.RunExecutionPending || snapshot.Kind != model.FlowChangeReview {
			return ErrConflict
		}
		if !slices.Contains(stage.Executors, actor) {
			return ErrForbidden
		}
		if snapshot.SQLHash == "" || hashBytes([]byte(sql)) != snapshot.SQLHash {
			return invalid("SQL 内容与冻结摘要不一致")
		}
		var source model.CoreDataSource
		if err := tx.Where("source_id = ?", stage.SourceID).First(&source).Error; err != nil {
			return err
		}
		fingerprint, err := FingerprintSource(&source)
		if err != nil {
			return err
		}
		if fingerprint != stage.SourceIdentity {
			return invalid("数据源身份已改变，不能继续执行冻结记录")
		}
		run.Status, run.ExecutionID = model.RunExecuting, uuid.NewString()
		event := model.V4FlowEvent{RunID: runID, Actor: actor, Action: "execution_claimed", Stage: run.Stage, Step: run.ApprovalStep}
		if err := persistTransition(tx, &run, &event); err != nil {
			return err
		}
		claim = ExecutionClaim{RunID: run.ID, ExecutionID: run.ExecutionID, Version: run.Version, Actor: actor, Stage: stage, SQLHash: snapshot.SQLHash}
		return nil
	})
	return claim, err
}

type ExecutionOutcome string

const (
	ExecutionSucceeded ExecutionOutcome = "succeeded"
	ExecutionFailed    ExecutionOutcome = "failed"
	ExecutionUnknown   ExecutionOutcome = "unknown"
)

// CompleteExecution must receive the real engine outcome from a trusted adapter, never client confirmation.
func CompleteExecution(db *gorm.DB, claim ExecutionClaim, outcome ExecutionOutcome) (model.V4FlowRun, error) {
	var updated model.V4FlowRun
	if outcome != ExecutionSucceeded && outcome != ExecutionFailed && outcome != ExecutionUnknown {
		return updated, invalid("未知的执行结果")
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		run, _, document, err := loadLockedRun(tx, claim.RunID, claim.Version)
		if err != nil {
			return err
		}
		if run.Status != model.RunExecuting || run.ExecutionID == "" || run.ExecutionID != claim.ExecutionID || !slices.Contains(document.Stages[run.Stage].Executors, claim.Actor) {
			return ErrConflict
		}
		event := model.V4FlowEvent{RunID: run.ID, Actor: claim.Actor, Action: "execution_" + string(outcome), Stage: run.Stage, Step: run.ApprovalStep}
		switch outcome {
		case ExecutionUnknown:
			run.Status = model.RunResultUnknown
		case ExecutionFailed:
			run.Status = model.RunExecutionFailed
		case ExecutionSucceeded:
			if run.Stage+1 < len(document.Stages) {
				run.Stage++
				run.ApprovalStep = 0
				run.Status = model.RunApprovalPending
			} else {
				run.Status = model.RunCompleted
			}
		}
		run.ExecutionID = ""
		if err := persistTransition(tx, &run, &event); err != nil {
			return err
		}
		updated = run
		return nil
	})
	return updated, err
}
