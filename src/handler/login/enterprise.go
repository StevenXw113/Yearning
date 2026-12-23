package login

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

type loginFlow struct {
	expires    time.Time
	nonce      string
	verifier   string
	account    *model.CoreAccount
	returnTo   string
	sessionKey string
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

func enterpriseAccount(subject, username, realname, email string, disableAutoCreate bool) (*model.CoreAccount, error) {
	identityHash := sha256.Sum256([]byte(subject))
	identity := hex.EncodeToString(identityHash[:])
	var account model.CoreAccount
	lookupErr := model.DB().Where("oidc_identity = ?", identity).First(&account).Error
	if lookupErr == nil {
		return &account, nil
	}
	if !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		return nil, lookupErr
	}
	if disableAutoCreate {
		return nil, errors.New("Enterprise automatic account creation is disabled")
	}
	username = strings.TrimSpace(username)
	if username == "" || utf8.RuneCountInString(username) > 50 {
		return nil, errors.New("Enterprise username is missing or exceeds 50 characters")
	}
	for _, reserved := range strings.Split("admin,"+model.C.General.SuperUsers, ",") {
		if strings.EqualFold(username, strings.TrimSpace(reserved)) {
			return nil, errors.New("Enterprise cannot automatically provision a superuser")
		}
	}
	if utf8.RuneCountInString(realname) > 50 || utf8.RuneCountInString(email) > 50 {
		return nil, errors.New("Enterprise profile exceeds account field limits")
	}
	account = model.CoreAccount{
		Username: username, RealName: realname, Email: email, IsRecorder: 2, OidcIdentity: &identity,
		Password: factory.DjangoEncrypt(oauth2.GenerateVerifier(), string(factory.GetRandom())),
	}
	// A username collision must never link an enterprise identity to a local account.
	if err := model.CreateAccount(&account); err != nil {
		var existing model.CoreAccount
		if lookupErr := model.DB().Where("oidc_identity = ?", identity).First(&existing).Error; lookupErr == nil {
			return &existing, nil
		}
		return nil, err
	}
	return &account, nil
}

// 兑换会话时重新核对身份绑定，使用账号的最新权限。
func (flow loginFlow) currentAccount() (*model.CoreAccount, error) {
	var account model.CoreAccount
	err := model.DB().Where("id = ? AND oidc_identity = ?", flow.account.ID, flow.account.OidcIdentity).First(&account).Error
	return &account, err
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
