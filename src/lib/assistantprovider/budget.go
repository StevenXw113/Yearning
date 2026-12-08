package assistantprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"time"
	_ "time/tzdata"

	"Yearning-go/src/lib/pusher"
	"Yearning-go/src/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func DefaultBudget() model.AssistantBudget {
	return model.AssistantBudget{ID: 1, Revision: 1, Currency: "CNY", DailyLimitMicros: 100_000_000, WarningPercent: 80, Timezone: "Asia/Shanghai", USDToCNYMicros: 7_000_000}
}

func EnsureBudget(db *gorm.DB) (model.AssistantBudget, error) {
	b := DefaultBudget()
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&b).Error; err != nil {
		return b, err
	}
	err := db.First(&b, 1).Error
	return b, err
}

func BudgetDay(b model.AssistantBudget, now time.Time) (string, error) {
	z, err := time.LoadLocation(b.Timezone)
	if err != nil {
		return "", failure(2010, "AI 预算时区无效")
	}
	return now.In(z).Format("2006-01-02"), nil
}

func ValidateBudget(b model.AssistantBudget) error {
	if b.Currency != "CNY" && b.Currency != "USD" {
		return failure(2010, "预算币种仅支持 CNY 或 USD")
	}
	if _, err := time.LoadLocation(b.Timezone); err != nil || b.Timezone == "" || len(b.Timezone) > 64 {
		return failure(2010, "预算时区无效")
	}
	if b.DailyLimitMicros <= 0 || b.DailyLimitMicros > 1_000_000_000_000 || b.WarningPercent < 1 || b.WarningPercent > 100 || b.USDToCNYMicros <= 0 || b.USDToCNYMicros > 1_000_000_000 {
		return failure(2010, "预算金额、汇率或告警阈值无效")
	}
	return nil
}

func ValidatePrices(prices []model.AssistantPrice) error {
	if len(prices) > 100 {
		return failure(6003, "计价时段过多")
	}
	for i, p := range prices {
		if _, err := time.Parse("2006-01-02", p.EffectiveDate); err != nil {
			return failure(6003, "计价生效日期无效")
		}
		if _, err := time.LoadLocation(p.Timezone); err != nil || p.Timezone == "" || len(p.Timezone) > 64 {
			return failure(6003, "计价时区无效")
		}
		if p.Currency != "CNY" && p.Currency != "USD" || p.StartMinute < 0 || p.EndMinute > 1440 || p.StartMinute >= p.EndMinute {
			return failure(6003, "计价币种或时段无效")
		}
		for _, v := range []int64{p.InputMicros, p.OutputMicros, p.CachedInputMicros, p.CacheWriteMicros} {
			if v < 0 || v > 1_000_000_000_000 {
				return failure(6003, "Token 单价无效")
			}
		}
		for j := 0; j < i; j++ {
			q := prices[j]
			if p.Timezone != q.Timezone {
				return failure(6003, "同一 Provider 的计价必须使用相同时区")
			}
			if p.EffectiveDate == q.EffectiveDate && p.StartMinute < q.EndMinute && q.StartMinute < p.EndMinute {
				return failure(6003, "同一生效日期的计价时段不能重叠")
			}
		}
	}
	return nil
}

func activePrice(prices []model.AssistantPrice, now time.Time) (model.AssistantPrice, error) {
	if err := ValidatePrices(prices); err != nil {
		return model.AssistantPrice{}, err
	}
	latest := ""
	for _, p := range prices {
		z, _ := time.LoadLocation(p.Timezone)
		if d := now.In(z).Format("2006-01-02"); p.EffectiveDate <= d && p.EffectiveDate > latest {
			latest = p.EffectiveDate
		}
	}
	for _, p := range prices {
		z, _ := time.LoadLocation(p.Timezone)
		local := now.In(z)
		minute := local.Hour()*60 + local.Minute()
		if p.EffectiveDate == latest && minute >= p.StartMinute && minute < p.EndMinute {
			return p, nil
		}
	}
	return model.AssistantPrice{}, failure(2010, "当前时段没有生效计价，已停止 AI 调用")
}

func mulCeil(a, b, denominator int64) (int64, error) {
	if a < 0 || b < 0 || denominator <= 0 {
		return 0, failure(2010, "AI 费用计算无效")
	}
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Add(n, big.NewInt(denominator-1)).Div(n, big.NewInt(denominator))
	if !n.IsInt64() {
		return 0, failure(2010, "AI 费用超出预算范围")
	}
	return n.Int64(), nil
}

func addMoney(a, b int64) (int64, error) {
	if a < 0 || b < 0 || a > math.MaxInt64-b {
		return 0, failure(2010, "AI 费用超出预算范围")
	}
	return a + b, nil
}

// NotifyBudget sends only aggregates through the existing notification channel.
// The transaction that flips warning_triggered is responsible for deduplication.
func NotifyBudget(b model.AssistantBudget, d model.AssistantBudgetDay) {
	content := fmt.Sprintf("预算日 %s，币种 %s，已结算 %d 微货币，预留 %d 微货币，每日上限 %d 微货币，已达到告警阈值 %d%%。", d.Day, b.Currency, d.SpentMicros, d.ReservedMicros, b.DailyLimitMicros, b.WarningPercent)
	model.DefaultLogger.Warn("AI 预算达到告警阈值")
	msg := *model.GloMessage.Load()
	if msg.Ding && msg.WebHook != "" {
		payload, _ := json.Marshal(map[string]any{"msgtype": "text", "text": map[string]string{"content": "【Yearning AI 预算告警】\n" + content}})
		go pusher.PusherMessages(msg, string(payload))
	}
}

func priceCost(p model.AssistantPrice, input, output, cached, written int64, target string, fx int64) (int64, error) {
	if input < 0 || output < 0 || cached < 0 || written < 0 || cached > input || written > input-cached || input > 10_000_000 || output > 1_000_000 {
		return 0, failure(2010, "Provider 用量信息不合法，保留预留额度待核算")
	}
	total := int64(0)
	for _, x := range [][2]int64{{input - cached - written, p.InputMicros}, {output, p.OutputMicros}, {cached, p.CachedInputMicros}, {written, p.CacheWriteMicros}} {
		v, err := mulCeil(x[0], x[1], 1_000_000)
		if err != nil {
			return 0, err
		}
		total, err = addMoney(total, v)
		if err != nil {
			return 0, err
		}
	}
	if p.Currency == target {
		return total, nil
	}
	if p.Currency == "USD" && target == "CNY" {
		return mulCeil(total, fx, 1_000_000)
	}
	if p.Currency == "CNY" && target == "USD" {
		return mulCeil(total, 1_000_000, fx)
	}
	return 0, failure(2010, "AI 计价币种无法换算")
}

func reserve(ctx context.Context, p model.AssistantProvider, inputBound int64, now time.Time) (model.AssistantUsage, error) {
	var usage model.AssistantUsage
	var alert *model.AssistantBudgetDay
	var alertBudget model.AssistantBudget
	price, err := activePrice(p.Prices, now)
	if err != nil {
		return usage, err
	}
	err = model.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := EnsureBudget(tx); err != nil {
			return err
		}
		var budget model.AssistantBudget
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&budget, 1).Error; err != nil {
			return err
		}
		if err := ValidateBudget(budget); err != nil {
			return err
		}
		day, err := BudgetDay(budget, now)
		if err != nil {
			return err
		}
		d := model.AssistantBudgetDay{Day: day}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&d).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, "day = ?", day).Error; err != nil {
			return err
		}
		// One UTF-8 byte per token plus framing is a conservative input bound.
		worst := price
		worst.InputMicros = max(price.InputMicros, price.CachedInputMicros, price.CacheWriteMicros)
		amount, err := priceCost(worst, inputBound, int64(p.MaxTokens), 0, 0, budget.Currency, budget.USDToCNYMicros)
		if err != nil {
			return err
		}
		currentTotal, err := addMoney(d.SpentMicros, d.ReservedMicros)
		if err != nil {
			return err
		}
		if budget.Enforced && (currentTotal >= budget.DailyLimitMicros || amount > budget.DailyLimitMicros || currentTotal > budget.DailyLimitMicros-amount) {
			return failure(2010, "AI_DAILY_BUDGET_EXHAUSTED：每日 AI 预算不足")
		}
		usage = model.AssistantUsage{ID: uuid.NewString(), ProviderID: p.ID, Day: day, Status: "reserved", ReservedMicros: amount, BudgetRevision: budget.Revision, Price: price, Currency: budget.Currency, USDToCNYMicros: budget.USDToCNYMicros}
		if err := tx.Create(&usage).Error; err != nil {
			return err
		}
		d.ReservedMicros, err = addMoney(d.ReservedMicros, amount)
		if err != nil {
			return err
		}
		newTotal, err := addMoney(d.SpentMicros, d.ReservedMicros)
		if err != nil {
			return err
		}
		if !d.WarningTriggered && newTotal >= budget.DailyLimitMicros*int64(budget.WarningPercent)/100 {
			d.WarningTriggered = true
			copy := d
			alert = &copy
			alertBudget = budget
		}
		return tx.Save(&d).Error
	})
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			return usage, e
		}
		return usage, failure(2010, "无法安全预留 AI 预算")
	}
	if alert != nil {
		NotifyBudget(alertBudget, *alert)
	}
	return usage, nil
}

func markPending(id string) {
	// No prompt, SQL, business value or provider error is persisted here.
	model.DB().Model(&model.AssistantUsage{}).Where("id = ? AND status = ?", id, "reserved").Update("status", "pending")
}

func settle(usage model.AssistantUsage, u *tokenUsage) error {
	if u == nil {
		markPending(usage.ID)
		return nil
	}
	for _, n := range []int64{u.PromptTokens, u.CompletionTokens, u.PromptCacheHitTokens, u.PromptCacheMissTokens, u.CacheCreationInputTokens, u.PromptTokensDetails.CachedTokens, u.PromptTokensDetails.CacheWriteTokens} {
		if n < 0 {
			markPending(usage.ID)
			return failure(2010, "Provider 用量信息不合法，已保留预留额度")
		}
	}
	if u.PromptTokens == 0 && u.CompletionTokens == 0 {
		markPending(usage.ID)
		return nil
	}
	if u.PromptTokensDetails.CachedTokens > 0 && u.PromptCacheHitTokens > 0 && u.PromptTokensDetails.CachedTokens != u.PromptCacheHitTokens || u.CacheCreationInputTokens > 0 && u.PromptTokensDetails.CacheWriteTokens > 0 && u.CacheCreationInputTokens != u.PromptTokensDetails.CacheWriteTokens {
		markPending(usage.ID)
		return failure(2010, "Provider 用量别名不一致，已保留预留额度")
	}
	cached := max(u.PromptTokensDetails.CachedTokens, u.PromptCacheHitTokens)
	written := max(u.CacheCreationInputTokens, u.PromptTokensDetails.CacheWriteTokens)
	if u.PromptCacheMissTokens > 0 && (cached > u.PromptTokens || u.PromptCacheMissTokens != u.PromptTokens-cached) {
		markPending(usage.ID)
		return failure(2010, "Provider 缓存用量不一致，已保留预留额度")
	}
	cost, err := priceCost(usage.Price, u.PromptTokens, u.CompletionTokens, cached, written, usage.Currency, usage.USDToCNYMicros)
	if err != nil {
		markPending(usage.ID)
		return err
	}
	err = model.DB().Transaction(func(tx *gorm.DB) error {
		var current model.AssistantUsage
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", usage.ID).Error; err != nil {
			return err
		}
		if current.Status == "settled" || current.Status == "reconciled" {
			return nil
		}
		var day model.AssistantBudgetDay
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&day, "day = ?", usage.Day).Error; err != nil {
			return err
		}
		day.ReservedMicros -= current.ReservedMicros
		day.SpentMicros, err = addMoney(day.SpentMicros, cost)
		if err != nil {
			return err
		}
		if day.ReservedMicros < 0 {
			return errors.New("invalid AI reservation balance")
		}
		if err := tx.Save(&day).Error; err != nil {
			return err
		}
		return tx.Model(&current).Updates(map[string]any{"status": "settled", "cost_micros": cost, "input_tokens": u.PromptTokens, "output_tokens": u.CompletionTokens, "cached_tokens": cached, "cache_write_tokens": written}).Error
	})
	if err != nil {
		return failure(2010, "AI 用量结算失败，已保留预留额度")
	}
	return nil
}
