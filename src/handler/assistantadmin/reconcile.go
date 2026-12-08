package assistantadmin

import (
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"Yearning-go/src/lib/assistantcrypto"
	"Yearning-go/src/lib/assistantprovider"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type reconciliation struct {
	UsageID     string `json:"usage_id"`
	CostMicros  int64  `json:"cost_micros"`
	Reason      string `json:"reason"`
	Assess      bool   `json:"assess"`
	ImpactToken string `json:"impact_token"`
}

type reconcileImpact struct {
	User           string `json:"user"`
	UsageID        string `json:"usage_id"`
	Status         string `json:"status"`
	ReservedMicros int64  `json:"reserved_micros"`
	CostMicros     int64  `json:"cost_micros"`
	ReasonMAC      string `json:"reason_mac"`
	BudgetRevision uint64 `json:"budget_revision"`
	Expires        int64  `json:"expires"`
}

func reconcileToken(proof reconcileImpact) string {
	raw, _ := json.Marshal(proof)
	return base64.RawURLEncoding.EncodeToString(raw) + "." + assistantcrypto.MAC("budget-reconciliation-v1", raw)
}

func canReconcile(u model.AssistantUsage) bool {
	// A reserved entry can survive a process crash. Never release an entry
	// while its bounded HTTP call could still be in progress.
	return u.Status == "pending" || u.Status == "reserved" && u.CreatedAt.Before(time.Now().Add(-10*time.Minute))
}

// ReconcileUsage is a two-phase administrative operation. The operator first
// checks the supplier's bill, then explicitly confirms the assessed adjustment.
func ReconcileUsage(c yee.Context) error {
	if !admin(c) {
		return reject(c, 6002, "无管理权限")
	}
	var f reconciliation
	if bind(c, &f) != nil || f.UsageID == "" || f.CostMicros < 0 || f.CostMicros > 1_000_000_000_000_000 {
		return reject(c, 2010, "对账参数无效")
	}
	f.Reason = strings.TrimSpace(f.Reason)
	if len([]rune(f.Reason)) < 3 || len([]rune(f.Reason)) > 300 {
		return reject(c, 2010, "请填写 3 至 300 字的供应商账单核对说明")
	}
	var usage model.AssistantUsage
	if err := model.DB().First(&usage, "id = ?", f.UsageID).Error; err != nil || !canReconcile(usage) {
		return reject(c, 6005, "该用量尚在进行或已经结算，请刷新")
	}
	b, err := assistantprovider.EnsureBudget(model.DB())
	if err != nil {
		return reject(c, 2010, "预算配置读取失败")
	}
	user := new(factory.Token).JwtParse(c).Username
	proof := reconcileImpact{User: user, UsageID: usage.ID, Status: usage.Status, ReservedMicros: usage.ReservedMicros, CostMicros: f.CostMicros, ReasonMAC: assistantcrypto.MAC("budget-reconcile-reason", []byte(f.Reason)), BudgetRevision: b.Revision, Expires: time.Now().Add(5 * time.Minute).Unix()}
	if f.Assess {
		return reply(c, map[string]any{"impact_token": reconcileToken(proof), "expires_at": proof.Expires, "usage_id": usage.ID, "day": usage.Day, "currency": usage.Currency, "release_reserved_micros": usage.ReservedMicros, "add_spent_micros": f.CostMicros, "impact": "将依据您核对的供应商账单释放本次预留并计入实际费用，操作会保留管理审计记录；请勿将未知费用填零。"})
	}
	parts := strings.Split(f.ImpactToken, ".")
	if len(parts) != 2 {
		return reject(c, 6005, "对账需要先确认影响范围")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return reject(c, 6005, "对账确认已失效")
	}
	var signed reconcileImpact
	if json.Unmarshal(raw, &signed) != nil || signed.Expires < time.Now().Unix() || signed.Expires > time.Now().Add(5*time.Minute).Unix() {
		return reject(c, 6005, "对账确认已失效")
	}
	proof.Expires = signed.Expires
	if !hmac.Equal([]byte(f.ImpactToken), []byte(reconcileToken(proof))) {
		return reject(c, 6005, "对账内容已变化，请重新确认")
	}
	cipher, err := assistantcrypto.Seal("budget-reconcile-reason:"+usage.ID, []byte(f.Reason))
	if err != nil {
		return reject(c, 2010, "无法保存加密对账说明")
	}
	var alert *model.AssistantBudgetDay
	err = model.DB().Transaction(func(tx *gorm.DB) error {
		var budget model.AssistantBudget
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&budget, 1).Error; err != nil {
			return err
		}
		if budget.Revision != proof.BudgetRevision {
			return errors.New("stale budget")
		}
		var current model.AssistantUsage
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", usage.ID).Error; err != nil {
			return err
		}
		if !canReconcile(current) || current.Status != proof.Status || current.ReservedMicros != proof.ReservedMicros {
			return errors.New("stale usage")
		}
		var day model.AssistantBudgetDay
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&day, "day = ?", usage.Day).Error; err != nil {
			return err
		}
		if day.ReservedMicros < current.ReservedMicros || day.SpentMicros < 0 || day.SpentMicros > math.MaxInt64-f.CostMicros {
			return errors.New("invalid budget balance")
		}
		day.ReservedMicros -= current.ReservedMicros
		day.SpentMicros += f.CostMicros
		if day.SpentMicros > math.MaxInt64-day.ReservedMicros {
			return errors.New("invalid budget balance")
		}
		if !day.WarningTriggered && day.SpentMicros+day.ReservedMicros >= budget.DailyLimitMicros*int64(budget.WarningPercent)/100 {
			day.WarningTriggered = true
			copy := day
			alert = &copy
		}
		if err := tx.Save(&day).Error; err != nil {
			return err
		}
		now := time.Now()
		return tx.Model(&current).Updates(map[string]any{"status": "reconciled", "cost_micros": f.CostMicros, "reconciled_by": user, "reconciled_at": now, "reconcile_reason_cipher": cipher}).Error
	})
	if err != nil {
		return reject(c, 6005, "对账失败：用量或预算已变化，请刷新后重新确认")
	}
	if alert != nil {
		assistantprovider.NotifyBudget(b, *alert)
	}
	return reply(c, map[string]any{"usage_id": usage.ID, "status": "reconciled", "cost_micros": f.CostMicros})
}
