package sso

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"Yearning-go/src/model"
)

var (
	ErrInvalid          = errors.New("SSO session invalid")
	ErrActivityRequired = errors.New("OIDC refresh requires user activity")
	ErrUnavailable      = errors.New("SSO service unavailable")
	client              = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

type tokens struct {
	Access         string `json:"access_token"`
	Refresh        string `json:"refresh_token"`
	SessionID      string `json:"session_id"`
	Expires        int64  `json:"expires_in"`
	RefreshExpires int64  `json:"refresh_expires_in"`
	ACR            int    `json:"acr"`
}

type Identity struct {
	OIDCSub       string      `json:"-"`
	VerifiedEmail string      `json:"-"`
	Active        bool        `json:"active"`
	UserID        json.Number `json:"user_id"`
	Username      string      `json:"username"`
	RealName      string      `json:"real_name"`
	AppCode       string      `json:"app_code"`
	SessionID     string      `json:"session_id"`
	ACR           int         `json:"acr"`
}

// Never propagate response bodies, credentials or transport details to callers.
func post(ctx context.Context, path string, params map[string]any, out any) error {
	cfg := &model.C.SSO
	params["client_id"] = cfg.ClientID
	params["client_secret"] = cfg.ClientSecret
	body, err := json.Marshal(params)
	if err != nil {
		return ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.ServerBaseURL+"/api/sso/v1/"+path, bytes.NewReader(body))
	if err != nil {
		return ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	var result struct {
		Code string          `json:"error_code"`
		Data json.RawMessage `json:"data"`
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || json.Unmarshal(raw, &result) != nil {
		return ErrUnavailable
	}
	if result.Code == "SSO_2004" || result.Code == "SSO_2005" || result.Code == "SSO_2002" {
		return ErrInvalid
	}
	if resp.StatusCode != http.StatusOK || result.Code != "0" {
		return ErrUnavailable
	}
	if out != nil && json.Unmarshal(result.Data, out) != nil {
		return ErrUnavailable
	}
	return nil
}

func accessParams(access string) map[string]any {
	return map[string]any{"app_code": model.C.SSO.AppCode, "access_token": access}
}

// Revalidate the subject on rotation, before replacing the active credentials.
func grant(ctx context.Context, path string, params map[string]any) (*Session, Identity, error) {
	var t tokens
	var id Identity
	now := time.Now()
	if err := post(ctx, path, params, &t); err != nil {
		return nil, id, err
	}
	if t.Access == "" || t.Refresh == "" || t.SessionID == "" || t.Expires <= 0 || t.RefreshExpires <= 0 || t.ACR < model.C.SSO.MinACR {
		return nil, id, ErrInvalid
	}
	if err := post(ctx, "introspect", accessParams(t.Access), &id); err != nil {
		return nil, id, err
	}
	uid, err := id.UserID.Int64()
	if !id.Active || err != nil || uid <= 0 || strings.TrimSpace(id.Username) == "" || id.AppCode != model.C.SSO.AppCode || id.SessionID != t.SessionID || id.ACR < model.C.SSO.MinACR {
		return nil, id, ErrInvalid
	}
	return &Session{
		platformID: t.SessionID, subject: id.UserID.String(),
		credentials: credentials{
			access: t.Access, refresh: t.Refresh,
			accessUntil:  now.Add(time.Duration(t.Expires) * time.Second),
			refreshUntil: now.Add(time.Duration(t.RefreshExpires) * time.Second),
		},
	}, id, nil
}

func Exchange(ctx context.Context, code, verifier string) (*Session, Identity, error) {
	return grant(ctx, "token", map[string]any{
		"grant_type": "authorization_code", "code": code,
		"code_verifier": verifier, "redirect_uri": model.C.SSO.RedirectURI,
	})
}
