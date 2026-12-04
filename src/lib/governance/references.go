package governance

import (
	"encoding/json"
	"time"

	"Yearning-go/src/model"
	"gorm.io/gorm"
)

// CheckSourceDeletion is called after the caller locks the source row FOR UPDATE.
func CheckSourceDeletion(tx *gorm.DB, sourceID string) error {
	var flows []model.V4Flow
	if err := tx.Where("archived = ?", false).Find(&flows).Error; err != nil {
		return err
	}
	for i := range flows {
		flow, err := decodeFlow(&flows[i])
		if err != nil {
			return err
		}
		for _, stage := range flow.Stages {
			if stage.SourceID == sourceID {
				return invalid("数据源仍被流程 %s 引用，请先归档或修改流程", flow.Name)
			}
		}
	}
	var snapshots []model.V4FlowSnapshot
	activeIDs := tx.Model(&model.V4FlowRun{}).Select("id").Where("status NOT IN ?", []model.FlowRunStatus{model.RunCompleted, model.RunRejected, model.RunGrantApproved})
	if err := tx.Where("id IN (?)", activeIDs).Find(&snapshots).Error; err != nil {
		return err
	}
	for _, snapshot := range snapshots {
		var document SnapshotDocument
		if err := json.Unmarshal(snapshot.Document, &document); err != nil {
			return err
		}
		for _, stage := range document.Stages {
			if stage.SourceID == sourceID {
				return invalid("数据源仍被未结束的冻结记录 %s 引用", snapshot.ID)
			}
		}
	}
	var count int64
	if err := tx.Model(&model.V4QueryGrant{}).Where("source_id = ? AND expires_at > ? AND revoked_at IS NULL", sourceID, time.Now().UTC()).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return invalid("数据源仍有未过期的查询授权，请先撤销授权")
	}
	return nil
}

// CheckRuleDeletion only checks live definitions; frozen records contain their own immutable rule copies.
func CheckRuleDeletion(tx *gorm.DB, ruleID uint) error {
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
			if stage.RuleID == ruleID {
				return invalid("规则集仍被流程 %s 引用，请先归档或修改流程", flow.Name)
			}
		}
	}
	return nil
}
