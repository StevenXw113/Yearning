package router

import (
	"Yearning-go/src/apis"
	"Yearning-go/src/handler/governance"
	"Yearning-go/src/handler/login"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
)

func AddRouter(e *yee.Core) {
	apis.RegisterProbeRoutes(e)
	auth := e.Group("/api/v4/auth")
	auth.POST("/login", login.UserGeneralLogin)
	auth.POST("/mfa", login.MfaLogin)
	auth.GET("/oidc/callback", login.OidcLogin)
	auth.GET("/oidc/state", login.OidcState)
	self := auth.Group("", factory.JwtMiddleware(model.JwtSigningKey()))
	self.GET("/mfa/status", login.MfaStatus)
	self.POST("/mfa/setup", login.MfaSetup)
	self.POST("/mfa/enable", login.MfaEnable)
	self.POST("/mfa/disable", login.MfaDisable)
	governance.RegisterRoutes(e)
}
