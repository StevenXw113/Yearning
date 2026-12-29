package settings

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
)

type providerView struct {
	Settings         model.OIDCProviderSettings `json:"settings"`
	Active           bool                       `json:"active"`
	Pending          bool                       `json:"pending"`
	Lock             string                     `json:"lock"`
	SecretConfigured bool                       `json:"secret_configured"`
	TrustedIssuer    string                     `json:"trusted_issuer"`
}

func providerState(raw model.JSON) (providerView, error) {
	current := model.C.OIDC.PublicSettings()
	v := providerView{Settings: current, Active: current.Enable, Lock: model.OIDCManagementLock(), SecretConfigured: model.OIDCSecretConfigured(), TrustedIssuer: model.TrustedOIDCIssuer()}
	if v.Lock == "" && len(raw) > 0 {
		if err := json.Unmarshal(raw, &v.Settings); err != nil {
			return providerView{}, err
		}
		v.Pending = (v.Settings.Enable || current.Enable) && v.Settings != current
	} else if !current.Enable && v.Lock == "" {
		v.Settings = model.OIDCProviderSettings{Issuer: v.TrustedIssuer}
		if model.C.LocalAdmin.Origin != "" {
			v.Settings.RedirectURI = model.C.LocalAdmin.Origin + "/sso/callback"
		}
	}
	if v.Settings.AuthMethod == "" {
		v.Settings.AuthMethod = "client_secret_basic"
	}
	if v.Settings.Scopes == "" {
		v.Settings.Scopes = "openid profile email"
	}
	return v, nil
}

func SuperFetchOIDC(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	var row model.CoreGlobalConfiguration
	if err := model.DB().Select("oidc_provider").First(&row).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("无法读取 OIDC Provider"))
	}
	state, err := providerState(row.OIDCProvider)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("OIDC Provider 配置格式无效"))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(state))
}

func SuperSaveOIDC(c yee.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	fail := func(msg string) error { return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(msg)) }
	if model.OIDCManagementLock() != "" {
		return fail("登录方式由服务端管理，无法从平台修改")
	}
	mediaType, _, err := mime.ParseMediaType(c.Request().Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return fail("需要 JSON 配置")
	}
	var data model.OIDCProviderSettings
	decoder := json.NewDecoder(http.MaxBytesReader(c.Response(), c.Request().Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&data) != nil || decoder.Decode(new(any)) != io.EOF {
		return fail("配置格式无效，请勿提交密钥或管理员信息")
	}
	cfg, err := data.Config()
	if err != nil {
		return fail(err.Error())
	}
	raw, err := json.Marshal(cfg.PublicSettings())
	if err != nil {
		return fail("无法编码 OIDC Provider")
	}
	var row model.CoreGlobalConfiguration
	db := model.DB()
	if db.Select("id").First(&row).Error != nil || db.Model(&row).Update("oidc_provider", model.JSON(raw)).Error != nil {
		return fail("无法保存 OIDC Provider")
	}
	state, err := providerState(raw)
	if err != nil {
		return fail("无法读取 OIDC Provider")
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(state))
}
