package assistantadmin

import (
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/assistantcrypto"
	"Yearning-go/src/lib/assistantprovider"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func reply(c yee.Context, payload any) error {
	return c.JSON(http.StatusOK, common.SuccessPayload(payload))
}
func reject(c yee.Context, code int, text string) error {
	return c.JSON(http.StatusOK, common.Resp{Code: code, Text: text})
}
func admin(c yee.Context) bool {
	return permission.IsSuperUser(new(factory.Token).JwtParse(c).Username)
}
func bind(c yee.Context, v any) error {
	if !strings.HasPrefix(strings.ToLower(c.Request().Header.Get("Content-Type")), "application/json") {
		return errors.New("JSON content type required")
	}
	d := json.NewDecoder(io.LimitReader(c.Request().Body, 128<<10))
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("invalid request")
	}
	return nil
}

type providerForm struct {
	model.AssistantProvider
	APIKey      string `json:"api_key"`
	ClearAPIKey bool   `json:"clear_api_key"`
}
type providerView struct {
	model.AssistantProvider
	HasAPIKey bool `json:"has_api_key"`
}

func view(p model.AssistantProvider) providerView {
	has := len(p.KeyCipher) > 0
	p.KeyCipher = nil
	return providerView{AssistantProvider: p, HasAPIKey: has}
}

func ListProviders(c yee.Context) error {
	if !admin(c) {
		return reject(c, 6002, "无管理权限")
	}
	var rows []model.AssistantProvider
	if err := model.DB().Order("selection_priority, id").Find(&rows).Error; err != nil {
		return reject(c, 6004, "Provider 配置读取失败")
	}
	out := make([]providerView, 0, len(rows))
	for _, p := range rows {
		out = append(out, view(p))
	}
	return reply(c, out)
}

func SaveProvider(c yee.Context) error {
	if !admin(c) {
		return reject(c, 6002, "无管理权限")
	}
	var form providerForm
	if err := bind(c, &form); err != nil {
		return reject(c, 6003, "Provider 配置格式无效")
	}
	p := form.AssistantProvider
	p.Name = strings.TrimSpace(p.Name)
	p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	p.Model = strings.TrimSpace(p.Model)
	if p.Profile == "" {
		p.Profile = "default"
	}
	if p.Name == "" || len(p.Name) > 100 || p.Model == "" || len(p.Model) > 200 || strings.ContainsAny(p.Model, "\r\n") || p.SelectionPriority < 0 || p.SelectionPriority > 10000 || p.MaxTokens < 1 || p.MaxTokens > 32768 || p.Temperature < 0 || p.Temperature > 2 {
		return reject(c, 6003, "名称、模型或生成参数无效")
	}
	if p.ReasoningEffort != "" && p.ReasoningEffort != "low" && p.ReasoningEffort != "medium" && p.ReasoningEffort != "high" {
		return reject(c, 6003, "推理强度配置无效")
	}
	if err := assistantprovider.ValidateEndpoint(p.BaseURL, p.Profile); err != nil {
		return reject(c, 6003, err.Error())
	}
	if err := assistantprovider.ValidatePrices(p.Prices); err != nil {
		return reject(c, 6003, err.Error())
	}
	if p.Enabled && len(p.Prices) == 0 {
		return reject(c, 6003, "启用 Provider 前必须明确配置计价，免费模型请显式填写零单价")
	}
	if len(form.APIKey) > 4096 || strings.ContainsAny(form.APIKey, "\r\n\x00") {
		return reject(c, 6003, "API Key 格式无效")
	}
	if form.APIKey != "" && form.ClearAPIKey {
		return reject(c, 6003, "不能同时设置和清除 API Key")
	}
	if p.ID != "" {
		if _, err := uuid.Parse(p.ID); err != nil {
			return reject(c, 6003, "Provider 标识无效")
		}
	}
	err := model.DB().Transaction(func(tx *gorm.DB) error {
		if p.ID == "" {
			p.ID = uuid.NewString()
			p.Revision = 1
		} else {
			var old model.AssistantProvider
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, "id = ?", p.ID).Error; err != nil {
				return err
			}
			if old.Revision != p.Revision {
				return errors.New("stale")
			}
			p.KeyCipher = old.KeyCipher
			p.Revision++
		}
		if form.ClearAPIKey {
			p.KeyCipher = nil
		}
		if form.APIKey != "" {
			cipher, err := assistantcrypto.Seal("provider-key:"+p.ID, []byte(form.APIKey))
			if err != nil {
				return err
			}
			p.KeyCipher = cipher
		}
		if p.Enabled && p.Profile == "default" && len(p.KeyCipher) == 0 {
			return errors.New("missing credential")
		}
		p.UpdatedAt = time.Now()
		canonical, _ := json.Marshal(struct {
			Provider       model.AssistantProvider
			KeyFingerprint string
		}{p, assistantcrypto.MAC("provider-key-fingerprint", p.KeyCipher)})
		p.PlanHash = assistantcrypto.MAC("provider-plan-v1", canonical)
		return tx.Save(&p).Error
	})
	if err != nil {
		return reject(c, 6005, "保存失败：配置已变化、名称重复或凭据缺失，请刷新后重试")
	}
	return reply(c, view(p))
}

func DeleteProvider(c yee.Context) error {
	if !admin(c) {
		return reject(c, 6002, "无管理权限")
	}
	revision, err := strconv.ParseUint(c.QueryParam("revision"), 10, 64)
	if err != nil || revision == 0 {
		return reject(c, 6005, "删除需要当前配置版本")
	}
	r := model.DB().Where("id = ? AND revision = ?", c.Params("provider_id"), revision).Delete(&model.AssistantProvider{})
	if r.Error != nil || r.RowsAffected != 1 {
		return reject(c, 6005, "配置已变化，请刷新后重试")
	}
	return reply(c, nil)
}

func GetBudget(c yee.Context) error {
	if !admin(c) {
		return reject(c, 6002, "无管理权限")
	}
	b, err := assistantprovider.EnsureBudget(model.DB())
	if err != nil {
		return reject(c, 2010, "预算配置读取失败")
	}
	day, err := assistantprovider.BudgetDay(b, time.Now())
	if err != nil {
		return reject(c, 2010, "预算时区无效")
	}
	d := model.AssistantBudgetDay{Day: day}
	if err := model.DB().First(&d, "day = ?", day).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return reject(c, 2010, "预算统计读取失败")
	}
	var usage []model.AssistantUsage
	if err := model.DB().Where("day = ?", day).Order("created_at DESC").Limit(50).Find(&usage).Error; err != nil {
		return reject(c, 2010, "AI 用量读取失败")
	}
	return reply(c, map[string]any{"config": b, "day": d, "usage": usage})
}

type budgetForm struct {
	model.AssistantBudget
	ImpactToken string `json:"impact_token"`
}
type impact struct {
	User    string                `json:"user"`
	Budget  model.AssistantBudget `json:"budget"`
	Expires int64                 `json:"expires"`
}

func normalizeBudget(b model.AssistantBudget) model.AssistantBudget { b.ID = 1; return b }
func budgetToken(user string, b model.AssistantBudget, expires int64) string {
	raw, _ := json.Marshal(impact{User: user, Budget: normalizeBudget(b), Expires: expires})
	return base64.RawURLEncoding.EncodeToString(raw) + "." + assistantcrypto.MAC("budget-impact-v1", raw)
}
func validToken(token, user string, b model.AssistantBudget) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	if !hmac.Equal([]byte(parts[1]), []byte(assistantcrypto.MAC("budget-impact-v1", raw))) {
		return false
	}
	var signed impact
	if json.Unmarshal(raw, &signed) != nil || signed.Expires < time.Now().Unix() || signed.Expires > time.Now().Add(5*time.Minute).Unix() {
		return false
	}
	return hmac.Equal([]byte(token), []byte(budgetToken(user, b, signed.Expires)))
}

func AssessBudget(c yee.Context) error {
	if !admin(c) {
		return reject(c, 6002, "无管理权限")
	}
	var f budgetForm
	if bind(c, &f) != nil {
		return reject(c, 2010, "预算配置格式无效")
	}
	if err := assistantprovider.ValidateBudget(f.AssistantBudget); err != nil {
		return reject(c, 2010, err.Error())
	}
	b, err := assistantprovider.EnsureBudget(model.DB())
	if err != nil {
		return reject(c, 2010, "预算配置读取失败")
	}
	if b.Revision != f.Revision {
		return reject(c, 6005, "预算配置已变化，请刷新")
	}
	expires := time.Now().Add(5 * time.Minute).Unix()
	user := new(factory.Token).JwtParse(c).Username
	return reply(c, map[string]any{"impact_token": budgetToken(user, f.AssistantBudget, expires), "expires_at": expires, "impact": "影响所有已接入统一门禁的 AI 调用；额度不足将拒绝新调用，已有工单审批与执行不受影响。"})
}

func SaveBudget(c yee.Context) error {
	if !admin(c) {
		return reject(c, 6002, "无管理权限")
	}
	var f budgetForm
	if bind(c, &f) != nil {
		return reject(c, 2010, "预算配置格式无效")
	}
	b := normalizeBudget(f.AssistantBudget)
	if err := assistantprovider.ValidateBudget(b); err != nil {
		return reject(c, 2010, err.Error())
	}
	user := new(factory.Token).JwtParse(c).Username
	if b.Enforced && !validToken(f.ImpactToken, user, b) {
		return reject(c, 6005, "启用强制阻断需要先确认本版本的影响范围")
	}
	err := model.DB().Transaction(func(tx *gorm.DB) error {
		if _, err := assistantprovider.EnsureBudget(tx); err != nil {
			return err
		}
		var old model.AssistantBudget
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, 1).Error; err != nil {
			return err
		}
		if old.Revision != b.Revision {
			return errors.New("stale")
		}
		if old.Currency != b.Currency || old.Timezone != b.Timezone {
			var count int64
			if err := tx.Model(&model.AssistantUsage{}).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return errors.New("currency and timezone cannot change after usage exists")
			}
		}
		b.Revision++
		return tx.Save(&b).Error
	})
	if err != nil {
		return reject(c, 6005, "预算配置已变化；已有用量时不能更换结算币种或预算时区")
	}
	return reply(c, b)
}
