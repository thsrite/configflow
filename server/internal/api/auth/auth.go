// Package auth holds the routes of /api/auth: status, login (rate limited per
// client), verify, and the panel account (set, change, turn off). The global
// gate and the account storage live in internal/auth.
package auth

import (
	"errors"
	"fmt"

	"configflow/internal/auth"
	"configflow/internal/httpx"
	"configflow/internal/logx"
)

var logger = logx.Get("backend.routes.auth")

// Handler serves the /api/auth routes.
type Handler struct{ attempts *loginAttempts }

// NewHandler constructs a Handler for the auth blueprint.
func NewHandler() *Handler { return &Handler{attempts: newLoginAttempts()} }

// Register adds the auth blueprint routes to r.
func (h *Handler) Register(r *httpx.Router) {
	r.GET("/api/auth/status", "auth.auth_status", h.authStatus)
	r.POST("/api/auth/login", "auth.login", h.login)
	r.GET("/api/auth/verify", "auth.verify", auth.Require(h.verify))
	r.PUT("/api/auth/account", "auth.account_save", h.saveAccount)
	r.DELETE("/api/auth/account", "auth.account_clear", auth.Require(h.clearAccount))
}

func (h *Handler) authStatus(c *httpx.Ctx) (*httpx.Response, error) {
	source := auth.Source()
	return httpx.JSON(map[string]any{"authEnabled": source != auth.SourceNone, "accountSource": source}), nil
}

func (h *Handler) login(c *httpx.Ctx) (*httpx.Response, error) {
	fail := func(message string) (*httpx.Response, error) {
		return httpx.Message(500, false, fmt.Sprintf(msgLoginFailure, message)), nil
	}
	var body loginRequest
	if err := c.Bind(&body); err != nil {
		return nil, err
	}
	username, password := body.credentials()
	if !auth.IsAuthEnabled() {
		return httpx.Message(400, false, msgLoginDisabled), nil
	}
	client := logx.ClientIP(c.Request)
	if wait := h.attempts.blocked(client); wait > 0 {
		return httpx.Message(429, false, fmt.Sprintf(msgTooManyAttempts, wait)), nil
	}
	if auth.CheckCredentials(username, password) {
		h.attempts.succeeded(client)
		name := username
		logger.Info("登录成功：用户 " + logx.LogText(username, 120) + "，来源 " + logx.ClientIP(c.Request))
		token, err := auth.GenerateToken(name)
		if err != nil {
			return fail(err.Error())
		}
		return httpx.JSON(map[string]any{"success": true, "token": token, "username": name, "expiresIn": auth.ExpirationHours * 3600}), nil
	}
	logger.Warning("登录失败：用户名或密码错误，用户 " + logx.LogText(username, 120) + "，来源 " + logx.ClientIP(c.Request))
	if h.attempts.failed(client) {
		logger.Warning(fmt.Sprintf("登录失败次数过多，来源 %s 暂停登录 %d 秒", client, int(lockDuration.Seconds())))
	}
	return httpx.Message(401, false, msgInvalidCredentials), nil
}

type accountRequest struct {
	CurrentPassword string `json:"current_password"`
	Username        string `json:"username"`
	Password        string `json:"password"`
}

// saveAccount sets the panel account, or changes it after checking the
// current password. It returns a login token for the new account, so the page
// that made the change stays signed in.
func (h *Handler) saveAccount(c *httpx.Ctx) (*httpx.Response, error) {
	var body accountRequest
	if err := c.Bind(&body); err != nil {
		return nil, err
	}
	switch auth.Source() {
	case auth.SourceEnv:
		return httpx.Message(409, false, auth.ErrEnvManaged.Error()), nil
	case auth.SourcePanel:
		// The gate already required a valid session; the password guards an
		// unattended open page.
		if !auth.CheckCredentials(auth.PanelAccount().Username, body.CurrentPassword) {
			return httpx.Message(403, false, msgCurrentPassword), nil
		}
	}
	if message := auth.ValidateAccount(body.Username, body.Password); message != "" {
		return httpx.Message(400, false, message), nil
	}
	account, err := auth.SavePanelAccount(c.Context(), body.Username, body.Password)
	if errors.Is(err, auth.ErrEnvManaged) {
		return httpx.Message(409, false, err.Error()), nil
	}
	if err != nil {
		return nil, err
	}
	logger.Info("已设置面板登录账号：用户 " + logx.LogText(account.Username, 120) + "，来源 " + logx.ClientIP(c.Request))
	token, err := auth.GenerateToken(account.Username)
	if err != nil {
		return nil, err
	}
	return httpx.JSON(map[string]any{"success": true, "token": token, "username": account.Username, "expiresIn": auth.ExpirationHours * 3600}), nil
}

// clearAccount turns login off after checking the current password.
func (h *Handler) clearAccount(c *httpx.Ctx) (*httpx.Response, error) {
	var body accountRequest
	if err := c.Bind(&body); err != nil {
		return nil, err
	}
	switch auth.Source() {
	case auth.SourceEnv:
		return httpx.Message(409, false, auth.ErrEnvManaged.Error()), nil
	case auth.SourceNone:
		return httpx.Message(400, false, msgLoginDisabled), nil
	}
	if !auth.CheckCredentials(auth.PanelAccount().Username, body.CurrentPassword) {
		return httpx.Message(403, false, msgCurrentPassword), nil
	}
	if err := auth.ClearPanelAccount(c.Context()); err != nil {
		return nil, err
	}
	logger.Info("已关闭面板登录，来源 " + logx.ClientIP(c.Request))
	return httpx.Message(200, true, msgLoginTurnedOff), nil
}

func (h *Handler) verify(c *httpx.Ctx) (*httpx.Response, error) {
	return httpx.Message(200, true, "登录状态有效。"), nil
}
