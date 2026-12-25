package login

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/sso"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
)

type loginFlow struct {
	expires                    time.Time
	nonce                      string
	state                      string
	verifier                   string
	identity                   sso.Identity
	returnTo                   string
	sessionKey                 string
	logoutEndpoint, logoutHint string
}

// 各协议独立保存登录事务，take 只允许消费一次。
type flowStore struct {
	mu      sync.Mutex
	entries map[string]loginFlow
}

func newFlowStore() *flowStore { return &flowStore{entries: make(map[string]loginFlow)} }

func (store *flowStore) save(flow loginFlow) (string, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	now := time.Now()
	for key, existing := range store.entries {
		if now.After(existing.expires) {
			delete(store.entries, key)
		}
	}
	if len(store.entries) >= 4096 {
		return "", errors.New("too many pending logins")
	}
	key := oauth2.GenerateVerifier()
	store.entries[key] = flow
	return key, nil
}

func (store *flowStore) take(key string) (loginFlow, bool) {
	store.mu.Lock()
	defer store.mu.Unlock()
	flow, ok := store.entries[key]
	delete(store.entries, key)
	return flow, ok && time.Now().Before(flow.expires)
}

// Provision only after the browser redeemed its one-time flow and SSO revalidated the session.
func provisionMember(db *gorm.DB, id sso.Identity) (*model.CoreMember, error) {
	name, display := strings.TrimSpace(id.Username), strings.TrimSpace(id.RealName)
	if !id.Active || name == "" || utf8.RuneCountInString(name) > 128 || utf8.RuneCountInString(display) > 128 || utf8.RuneCountInString(id.VerifiedEmail) > 254 {
		return nil, sso.ErrInvalid
	}
	if display == "" {
		display = name
	}
	var key, subject string
	var bootstrap bool
	if model.C.OIDC.Enable {
		subject = id.OIDCSub
		if !model.ValidOIDCSubject(subject) {
			return nil, sso.ErrInvalid
		}
		key = model.OIDCSubject(subject)
		bootstrap = slices.Contains(model.C.OIDC.AdminSubjects, subject)
	} else {
		uid, err := id.UserID.Int64()
		if err != nil || uid <= 0 || id.AppCode != model.C.SSO.AppCode {
			return nil, sso.ErrInvalid
		}
		subject = id.UserID.String()
		key = model.MemberSubject(uid)
		bootstrap = slices.Contains(model.C.SSO.Bootstrap.AdminUserIDs, uid)
	}
	now := time.Now()
	var member model.CoreMember
	err := db.Transaction(func(tx *gorm.DB) error {
		// Immutable actor keys never reuse a renamed account's login name or a legacy local name.
		seed := model.CoreMember{Subject: key, Username: "sso_" + key[:24], SSOUserID: subject, LoginName: name, RealName: display}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&seed).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("subject=?", key).Take(&member).Error; err != nil {
			return err
		}
		if member.Disabled {
			return errors.New("成员已停用")
		}
		if member.LastLoginAt == nil && member.RoleVersion == 0 && bootstrap {
			if err := permission.GrantInitialAdmin(tx, &member, "bootstrap"); err != nil {
				return err
			}
		}
		member.LastLoginAt = &now
		member.LoginName = name
		member.RealName = display
		columns := []string{"last_login_at", "login_name", "real_name"}
		if model.C.OIDC.Enable {
			member.Email = id.VerifiedEmail
			columns = append(columns, "email")
		}
		return tx.Model(&member).Select(columns).Updates(&member).Error
	})
	return &member, err
}

func setLoginCookie(c yee.Context, redirectURI, name, path, value string, ttl time.Duration) {
	u, _ := url.Parse(redirectURI)
	maxAge := int(ttl.Seconds())
	if value == "" {
		maxAge = -1
	}
	c.SetCookie(&http.Cookie{
		Name: name, Value: value, Path: path, MaxAge: maxAge,
		HttpOnly: true, Secure: u != nil && u.Scheme == "https", SameSite: http.SameSiteLaxMode,
	})
}
