package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"Yearning-go/src/lib/assistantcrypto"
	"Yearning-go/src/lib/assistantprovider"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type assistantError struct {
	code int
	text string
}

func (e *assistantError) Error() string { return e.text }
func fail(code int) error {
	texts := map[int]string{6001: "ASSISTANT_OUT_OF_SCOPE：仅支持 Yearning 咨询、SQL 生成与优化，或请求包含禁止操作", 6002: "ASSISTANT_DATASOURCE_FORBIDDEN：没有对应数据源或操作权限", 6003: "ASSISTANT_ANONYMIZATION_FAILED：包含凭据或无法安全脱敏，请移除敏感凭据并补充结构化信息", 6004: "ASSISTANT_SQL_RESTORATION_INVALID：SQL 未通过方言、授权对象或占位符校验", 6005: "ASSISTANT_DRAFT_REVISION_STALE：草稿版本或目标流程已变化，请重新确认", 6006: "ASSISTANT_CONTEXT_BUDGET_EXCEEDED：上下文超出预算，请精简输入或新建会话", 6007: "ASSISTANT_STREAM_IN_PROGRESS：当前会话正在生成，请等待或停止", 1012: "活跃会话已达到 50 个，请删除旧会话"}
	return &assistantError{code: code, text: texts[code]}
}
func username(c yee.Context) string { return new(factory.Token).JwtParse(c).Username }
func respond(c yee.Context, payload any, err error) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	if err == nil {
		return c.JSON(http.StatusOK, map[string]any{"code": 1200, "text": "", "payload": payload})
	}
	code, text := 6004, "助手处理失败，请重试或联系管理员检查配置"
	var ae *assistantError
	var pe *assistantprovider.Error
	if errors.As(err, &ae) {
		code, text = ae.code, ae.text
	} else if errors.As(err, &pe) {
		code, text = pe.Code, pe.Text
	}
	// Never reflect database, parser or upstream error strings into an API response.
	return c.JSON(http.StatusOK, map[string]any{"code": code, "text": text})
}
func bind(c yee.Context, v any) error {
	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, 128<<10)
	d := json.NewDecoder(c.Request().Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fail(6006)
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return fail(6004)
	}
	return nil
}
func lockSession(tx *gorm.DB, user, id string) (*model.AssistantSession, error) {
	var s model.AssistantSession
	if tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND username = ? AND expires_at > ?", id, user, time.Now()).First(&s).Error != nil {
		return nil, fail(6002)
	}
	return &s, nil
}
func ownedSession(c yee.Context) (*model.AssistantSession, error) {
	var s model.AssistantSession
	if err := model.DB().Where("id = ? AND username = ? AND expires_at > ?", c.Params("session_id"), username(c), time.Now()).First(&s).Error; err != nil {
		return nil, fail(6002)
	}
	return &s, nil
}
func removeSession(tx *gorm.DB, id string) error {
	for _, m := range []any{&model.AssistantMessage{}, &model.AssistantDraft{}, &model.AssistantSubmission{}, &model.AssistantContextSummary{}} {
		if err := tx.Where("session_id = ?", id).Delete(m).Error; err != nil {
			return err
		}
	}
	return tx.Where("id = ?", id).Delete(&model.AssistantSession{}).Error
}

// CleanupExpired is also used by the retention scheduler. It never touches orders.
func CleanupExpired(ctx context.Context) error {
	for {
		var ids []string
		if err := model.DB().WithContext(ctx).Model(&model.AssistantSession{}).Where("expires_at <= ?", time.Now()).Limit(500).Pluck("id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := model.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				var s model.AssistantSession
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND expires_at <= ?", id, time.Now()).First(&s).Error; err != nil {
					if errors.Is(err, gorm.ErrRecordNotFound) {
						return nil
					}
					return err
				}
				return removeSession(tx, id)
			}); err != nil {
				return err
			}
		}
		if len(ids) < 500 {
			return nil
		}
	}
}

func ListSessions(c yee.Context) error {
	rows := []model.AssistantSession{}
	if err := model.DB().Where("username = ? AND expires_at > ?", username(c), time.Now()).Order("updated_at DESC").Limit(50).Find(&rows).Error; err != nil {
		return respond(c, nil, err)
	}
	return respond(c, rows, nil)
}
func CreateSession(c yee.Context) error {
	s := model.AssistantSession{ID: uuid.NewString(), Username: username(c), Title: "新会话", CreatedAt: time.Now(), UpdatedAt: time.Now(), LeaseUntil: time.Now(), ExpiresAt: time.Now().Add(30 * 24 * time.Hour)}
	err := model.DB().Transaction(func(tx *gorm.DB) error {
		var account model.CoreAccount
		if tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("username = ?", s.Username).First(&account).Error != nil {
			return fail(6002)
		}
		var count int64
		if err := tx.Model(&model.AssistantSession{}).Where("username = ? AND expires_at > ?", s.Username, time.Now()).Count(&count).Error; err != nil {
			return err
		}
		if count >= 50 {
			return fail(1012)
		}
		return tx.Create(&s).Error
	})
	return respond(c, s, err)
}

type storedMessage struct {
	Content string       `json:"content"`
	Result  *turnResult  `json:"result,omitempty"`
	Request *turnRequest `json:"request,omitempty"`
}

func messagePurpose(s string, id uint64) string { return fmt.Sprintf("session:%s:message:%d", s, id) }
func saveMessage(tx *gorm.DB, session, role string, value storedMessage) (*model.AssistantMessage, error) {
	m := &model.AssistantMessage{SessionID: session, Role: role, Cipher: []byte{}, CreatedAt: time.Now()}
	if err := tx.Create(m).Error; err != nil {
		return nil, err
	}
	plain, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	m.Cipher, err = assistantcrypto.Seal(messagePurpose(session, m.ID), plain)
	if err != nil {
		return nil, err
	}
	if err = tx.Model(m).Update("cipher", m.Cipher).Error; err != nil {
		return nil, err
	}
	return m, nil
}
func openMessage(m model.AssistantMessage) (storedMessage, error) {
	var value storedMessage
	plain, err := assistantcrypto.Open(messagePurpose(m.SessionID, m.ID), m.Cipher)
	if err != nil {
		return value, err
	}
	err = json.Unmarshal(plain, &value)
	return value, err
}
func GetSession(c yee.Context) error {
	s, err := ownedSession(c)
	if err != nil {
		return respond(c, nil, err)
	}
	rows := []model.AssistantMessage{}
	if err = model.DB().Where("session_id = ?", s.ID).Order("id ASC").Limit(200).Find(&rows).Error; err != nil {
		return respond(c, nil, err)
	}
	messages := []map[string]any{}
	for _, m := range rows {
		value, err := openMessage(m)
		if err != nil {
			return respond(c, nil, err)
		}
		messages = append(messages, map[string]any{"id": m.ID, "role": m.Role, "content": value.Content, "result": value.Result, "created_at": m.CreatedAt})
	}
	// SQL plaintext is only returned by an explicit draft reveal, never in history/SSE.
	drafts := []model.AssistantDraft{}
	if err = model.DB().Select("ID", "Revision", "SQLHMAC", "SubmittedWorkID", "CreatedAt").Where("session_id = ?", s.ID).Order("revision DESC").Find(&drafts).Error; err != nil {
		return respond(c, nil, err)
	}
	return respond(c, map[string]any{"session": s, "messages": messages, "drafts": drafts}, nil)
}
func DeleteSession(c yee.Context) error {
	err := model.DB().Transaction(func(tx *gorm.DB) error {
		s, err := lockSession(tx, username(c), c.Params("session_id"))
		if err != nil {
			return err
		}
		return removeSession(tx, s.ID)
	})
	return respond(c, nil, err)
}
func ClearSession(c yee.Context) error {
	err := model.DB().Transaction(func(tx *gorm.DB) error {
		s, err := lockSession(tx, username(c), c.Params("session_id"))
		if err != nil {
			return err
		}
		if s.ActiveRunID != "" && s.LeaseUntil.After(time.Now()) {
			return fail(6007)
		}
		var last model.AssistantMessage
		err = tx.Where("session_id = ?", s.ID).Order("id DESC").First(&last).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Where("session_id = ?", s.ID).Delete(&model.AssistantContextSummary{}).Error; err != nil {
			return err
		}
		return tx.Model(s).Updates(map[string]any{"context_start": last.ID, "updated_at": time.Now()}).Error
	})
	return respond(c, nil, err)
}
func Stop(c yee.Context) error {
	err := model.DB().Transaction(func(tx *gorm.DB) error {
		s, err := lockSession(tx, username(c), c.Params("session_id"))
		if err != nil {
			return err
		}
		return tx.Model(s).Updates(map[string]any{"active_run_id": "", "lease_until": time.Now()}).Error
	})
	return respond(c, nil, err)
}
