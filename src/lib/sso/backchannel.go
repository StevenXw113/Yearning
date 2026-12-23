package sso

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"Yearning-go/src/model"
)

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func Backchannel(r *http.Request) bool {
	cfg := &model.C.SSO
	const event = "backchannel-logout"
	if !cfg.Enable || r.Header.Get("X-SSO-Event") != event {
		return false
	}
	stamp := r.Header.Get("X-SSO-Timestamp")
	ms, err := strconv.ParseInt(stamp, 10, 64)
	now := time.Now()
	if err != nil || ms < now.Add(-5*time.Minute).UnixMilli() || ms > now.Add(5*time.Minute).UnixMilli() {
		return false
	}
	keyID := r.Header.Get("X-SSO-Key-Id")
	var secret string
	switch keyID {
	case cfg.KeyID:
		secret = cfg.ClientSecret
	case cfg.PreviousKeyID:
		secret = cfg.PreviousSecret
	}
	if keyID == "" || secret == "" {
		return false
	}
	const limit = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || len(raw) > limit {
		return false
	}
	mac := hmac.New(sha256.New, []byte(digest([]byte(secret))))
	mac.Write([]byte(cfg.AppCode + "\n" + stamp + "\n" + digest(raw)))
	expected := "v1=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(r.Header.Get("X-SSO-Signature"))) {
		return false
	}
	var notice struct{ Event, AppCode, SessionID, Reason string }
	if json.Unmarshal(raw, &notice) != nil || notice.AppCode != cfg.AppCode || notice.Event != event {
		return false
	}
	if notice.Reason == "HEALTH_CHECK" {
		return true
	}
	if notice.SessionID == "" {
		return false
	}
	invalidate(notice.SessionID)
	return true
}
