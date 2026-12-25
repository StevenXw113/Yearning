package login

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/localadmin"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"encoding/json"
	"github.com/cookieY/yee"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"io"
	"log"
	"mime"
	"net/http"
	"sync"
	"time"
)

type attemptWindow struct {
	sync.Mutex
	reset time.Time
	count int
}

func (w *attemptWindow) allow(now time.Time) bool {
	w.Lock()
	defer w.Unlock()
	if !now.Before(w.reset) {
		w.reset = now.Add(time.Minute)
		w.count = 0
	}
	if w.count >= 5 {
		return false
	}
	w.count++
	return true
}

var attempts attemptWindow

func localJSON(c yee.Context) bool {
	c.Response().Header().Set("Cache-Control", "no-store")
	r := c.Request()
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && media == "application/json" && localadmin.Allowed(r)
}
func localCookie(c yee.Context, token string) {
	age := int(localadmin.Lifetime.Seconds())
	if token == "" {
		age = -1
	}
	c.SetCookie(&http.Cookie{Name: localadmin.CookieName, Value: token, Path: "/", MaxAge: age, HttpOnly: true, Secure: model.C.LocalAdmin.Origin != "" || c.Request().TLS != nil, SameSite: http.SameSiteStrictMode})
}

// The single account serializes login and credential replacement to avoid a stale grant during rotation.
var credentialLock sync.Mutex
var changeAttempts attemptWindow

func readForm(c yee.Context, input any) bool {
	raw, err := io.ReadAll(io.LimitReader(c.Request().Body, 2049))
	return err == nil && len(raw) <= 2048 && json.Unmarshal(raw, input) == nil
}
func authenticate(db *gorm.DB, password string) (*model.CoreMember, bool) {
	var m model.CoreMember
	var credential model.CoreLocalCredential
	if len(password) > 72 || db.Where("username=? AND disabled=false", model.LocalAdminUsername).Take(&m).Error != nil || !m.IsLocalAdmin() || !permission.NewPermissionService(db).HasRole(m.Username, permission.SystemAdmin) {
		return nil, false
	}
	if db.Where("member_id=?", m.ID).Take(&credential).Error != nil || bcrypt.CompareHashAndPassword([]byte(credential.PasswordHash), []byte(password)) != nil {
		return nil, false
	}
	return &m, true
}
func LocalLogin(c yee.Context) error {
	if !localJSON(c) {
		return c.String(403, "")
	}
	if !attempts.allow(time.Now()) {
		return c.String(429, "")
	}
	var input struct{ Username, Password string }
	if !readForm(c, &input) || input.Username != model.LocalAdminUsername {
		return c.String(403, "")
	}
	credentialLock.Lock()
	defer credentialLock.Unlock()
	db := model.DB().WithContext(c.Request().Context())
	m, ok := authenticate(db, input.Password)
	if !ok {
		log.Print("local_admin: login rejected")
		return c.String(403, "")
	}
	if db.Model(m).Update("last_login_at", time.Now()).Error != nil {
		return c.String(503, "")
	}
	key := localadmin.Start()
	token, err := factory.JwtAuth(factory.Token{MemberID: m.ID, Username: m.Username, RealName: m.RealName, SessionVersion: m.SessionVersion, LocalSession: key})
	if err != nil {
		localadmin.End(key)
		return c.String(503, "")
	}
	localCookie(c, token)
	log.Print("local_admin: signed in")
	return c.JSON(200, common.SuccessPayload(loginPayload(m, "local."+key)))
}
func LocalLogout(c yee.Context) error {
	if !localJSON(c) {
		return c.String(403, "")
	}
	key, err := factory.LogoutKey(c.Request(), "local")
	if err != nil {
		return c.String(403, "")
	}
	localadmin.End(key)
	localCookie(c, "")
	log.Print("local_admin: signed out")
	return c.String(200, "")
}

func ChangeLocalPassword(c yee.Context) error {
	if new(factory.Token).JwtParse(c).Username != model.LocalAdminUsername || !localJSON(c) {
		return c.String(403, "")
	}
	if !changeAttempts.allow(time.Now()) {
		return c.String(429, "")
	}
	var input struct{ CurrentPassword, NewPassword string }
	if !readForm(c, &input) || input.CurrentPassword == input.NewPassword || !localadmin.ValidPassword(input.NewPassword) {
		return c.String(400, "")
	}
	credentialLock.Lock()
	defer credentialLock.Unlock()
	key, err := factory.LogoutKey(c.Request(), "local")
	if err != nil || !localadmin.Valid(key) {
		return c.String(403, "")
	}
	db := model.DB().WithContext(c.Request().Context())
	m, ok := authenticate(db, input.CurrentPassword)
	if !ok {
		return c.String(403, "")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.NewPassword), localadmin.Cost)
	if err != nil {
		return c.String(400, "")
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.CoreLocalCredential{}).Where("member_id=?", m.ID).Update("password_hash", string(hash))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return tx.Model(m).Update("session_version", gorm.Expr("session_version + 1")).Error
	})
	if err != nil {
		return c.String(503, "")
	}
	localadmin.End(key)
	localCookie(c, "")
	log.Print("local_admin: password changed; session revoked")
	return c.JSON(200, common.SuccessPayload(nil))
}
