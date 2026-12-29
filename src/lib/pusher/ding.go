package pusher

import (
	"Yearning-go/src/i18n"
	"Yearning-go/src/model"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strings"
	"time"
)

type imCryGeneric struct {
	Assigned string
	WorkId   string
	Source   string
	Username string
	Text     string
}

var Commontext = `
{
        "msgtype": "markdown",
        "markdown": {
                "title": "Yearning",
                "text": "## Yearning工单通知 \n\n **工单编号:** $WORKID\n\n **数据源:** $SOURCE\n\n **工单说明:** $TEXT\n\n **提交人员:** <font color = \"#78beea\">$USER</font> \n \n **下一步操作人:** <font color=\"#fe8696\">$AUDITOR</font> \n \n **平台地址:** [$HOST]($HOST) \n \n  **状态:** <font color=\"#1abefa\">$STATE</font> \n \n"
        }
}

`

func PusherMessages(msg model.Message, sv string) {
	if _, err := postWebhook(context.Background(), msg, sv); err != nil {
		// The request URL may contain a token and a signature.
		model.DefaultLogger.Error("Webhook notification failed")
	}
}

func TestWebhook(ctx context.Context, msg model.Message) (queued bool, err error) {
	const body = `{"msgtype":"markdown","markdown":{"title":"Yearning","text":"## Yearning 消息推送测试"}}`
	return postWebhook(ctx, msg, body)
}

func postWebhook(ctx context.Context, msg model.Message, body string) (bool, error) {
	hook := msg.WebHook
	if msg.Key != "" {
		hook = Sign(msg.Key, hook)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook, strings.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, errors.New("webhook rejected request")
	}
	// Robots may return HTTP 200 even when the provider rejected the message.
	const maxReply = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return false, err
	}
	if len(raw) > maxReply {
		return false, errors.New("webhook response too large")
	}
	return webhookAcknowledgement(resp.StatusCode, strings.TrimSpace(string(raw)))
}

func webhookAcknowledgement(status int, body string) (bool, error) {
	queued := status == http.StatusAccepted
	if body == "" || strings.EqualFold(body, "ok") || strings.EqualFold(body, "success") {
		return queued, nil
	}
	var ack struct {
		ErrCode *int   `json:"errcode"`
		Code    *int   `json:"code"`
		Success *bool  `json:"success"`
		OK      *bool  `json:"ok"`
		Status  string `json:"status"`
	}
	rejected := errors.New("webhook did not acknowledge message")
	if json.Unmarshal([]byte(body), &ack) != nil ||
		ack.ErrCode != nil && *ack.ErrCode != 0 ||
		ack.Code != nil && *ack.Code != 0 && *ack.Code != 200 ||
		ack.Success != nil && !*ack.Success || ack.OK != nil && !*ack.OK {
		return false, rejected
	}
	switch strings.ToLower(ack.Status) {
	case "queued", "pending":
		return true, nil
	case "accepted", "ok", "success":
		return queued, nil
	case "":
		if ack.ErrCode != nil || ack.Code != nil || ack.Success != nil || ack.OK != nil {
			return queued, nil
		}
	}
	return false, rejected
}

func Sign(secret, hook string) string {
	timestamp := time.Now().UnixNano() / 1e6
	stringToSign := fmt.Sprintf("%d\n%s", timestamp, secret)
	sign := hmacSha256(stringToSign, secret)
	// sign 是标准 base64，可能包含 + / =，必须转义后再拼进查询串
	separator := "?"
	if strings.Contains(hook, "?") {
		separator = "&"
	}
	return fmt.Sprintf("%s%stimestamp=%d&sign=%s", hook, separator, timestamp, neturl.QueryEscape(sign))
}

func dingMsgTplHandler(state string, generic interface{}) string {

	var order imCryGeneric
	switch v := generic.(type) {
	case model.CoreSqlOrder:
		order = imCryGeneric{
			Assigned: v.Assigned,
			WorkId:   v.WorkId,
			Source:   v.Source,
			Username: v.Username,
			Text:     v.Text,
		}
	case model.CoreQueryOrder:
		order = imCryGeneric{
			Assigned: v.Assigned,
			WorkId:   v.WorkId + i18n.DefaultLang.Load(i18n.INFO_QUERY),
			Source:   i18n.DefaultLang.Load(i18n.ER_QUERY_NO_DATA_SOURCE),
			Username: v.Username,
			Text:     v.Text,
		}
	}
	text := Commontext
	if !stateHandler(state) {
		order.Assigned = "无"
	}
	text = strings.Replace(text, "$STATE", state, -1)
	text = strings.Replace(text, "$WORKID", order.WorkId, -1)
	text = strings.Replace(text, "$SOURCE", order.Source, -1)
	text = strings.Replace(text, "$HOST", model.GloOther.Load().Domain, -1)
	text = strings.Replace(text, "$USER", order.Username, -1)
	text = strings.Replace(text, "$AUDITOR", order.Assigned, -1)
	text = strings.Replace(text, "$TEXT", order.Text, -1)
	return text
}

func stateHandler(state string) bool {
	switch state {
	case i18n.DefaultLang.Load(i18n.INFO_TRANSFERRED_TO_NEXT_AGENT), i18n.DefaultLang.Load(i18n.INFO_SUBMITTED):
		return true
	}
	return false
}

func hmacSha256(stringToSign string, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(stringToSign))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}
