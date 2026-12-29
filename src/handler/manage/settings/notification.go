package settings

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/pusher"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
)

// Saving resolves both channels. A draft test resolves only the requested one.
// The test recipient is not the SMTP authentication endpoint.
func resolveNotificationSecrets(draft *model.Message, saved model.Message, channel string) int {
	if (channel == "" || channel == "mail") && draft.Password == "" && saved.Password != "" {
		switch {
		case draft.Host == saved.Host && draft.Port == saved.Port && draft.Ssl == saved.Ssl && draft.User == saved.User:
			draft.Password = saved.Password
		case channel != "" || draft.Mail || draft.Host != "":
			return i18n.ER_MAIL_PASSWORD_REQUIRED
		}
	}
	if (channel == "" || channel == "ding") && draft.Key == "" && saved.Key != "" {
		switch {
		case draft.WebHook == saved.WebHook:
			draft.Key = saved.Key
		case channel != "" || draft.Ding || draft.WebHook != "":
			return i18n.ER_WEBHOOK_KEY_REQUIRED
		}
	}
	return 0
}

func SuperTestSetting(c yee.Context) error {
	var input struct {
		Mode    string         `json:"mode"`
		Message *model.Message `json:"message"`
	}
	fail := func(key int) error {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(key)))
	}
	channel := c.QueryParam("test")
	if channel != "mail" && channel != "ding" || c.Bind(&input) != nil {
		return fail(i18n.ER_REQ_BIND)
	}
	cfg := *model.GloMessage.Load()
	// Never combine saved mode with caller-supplied overrides.
	switch {
	case input.Mode == "saved" && input.Message == nil:
	case input.Mode == "draft" && input.Message != nil:
		if key := resolveNotificationSecrets(input.Message, cfg, channel); key != 0 {
			return fail(key)
		}
		cfg = *input.Message
	default:
		return fail(i18n.ER_REQ_BIND)
	}
	ctx, cancel := context.WithTimeout(c.Request().Context(), 10*time.Second)
	defer cancel()
	var err error
	state, key := "accepted", i18n.MAIL_TEST
	if channel == "mail" {
		if strings.TrimSpace(cfg.Host) == "" || cfg.Port < 1 || cfg.Port > 65535 || cfg.User == "" || cfg.Password == "" || cfg.ToUser == "" {
			return fail(i18n.ER_MAIL_TEST_CONFIG)
		}
		err = pusher.TestMail(ctx, cfg)
	} else {
		if strings.TrimSpace(cfg.WebHook) == "" {
			return fail(i18n.ER_WEBHOOK_TEST_CONFIG)
		}
		var queued bool
		queued, err = pusher.TestWebhook(ctx, cfg)
		key = i18n.WEBHOOK_TEST
		if queued {
			state, key = "queued", i18n.WEBHOOK_TEST_QUEUED
		}
	}
	// Never return a provider response, signed URL or SMTP diagnostics to the browser.
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return fail(i18n.ER_NOTIFICATION_TIMEOUT)
		}
		return fail(i18n.ER_NOTIFICATION_TEST)
	}
	return c.JSON(http.StatusOK, common.Resp{Code: 1200, Text: i18n.DefaultLang.Load(key), Payload: map[string]string{"state": state}})
}
