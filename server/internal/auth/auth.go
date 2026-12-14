// Package auth is the port of backend/common/auth.py and the global
// authentication gate of backend/routes/auth.py (setup_before_request):
// HS256 login tokens interchangeable with PyJWT, strict Bearer parsing,
// require_auth, validate_token_or_jwt for client configuration pulls, and the
// list of public paths and self-authenticating endpoints.
//
// Login is enabled by ADMIN_USERNAME + ADMIN_PASSWORD (environment, takes
// precedence) or by the panel account stored with package authstore
// (UsePanelAccounts). Configuration comes from the environment once at
// startup (Configure, or FromEnv in main); tests call Configure with their
// own values.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"configflow/internal/authstore"
	"configflow/internal/httpx"
	"configflow/internal/logx"
)

// Constants of common/auth.py.
const (
	Algorithm           = "HS256"
	ExpirationHours     = 24
	MaxAuthTokenLength  = 8192
	invalidOrMissingMsg = "Invalid or missing authentication"
)

// Config is the authentication setup read from the environment.
type Config struct {
	// AdminUsername and AdminPassword enable login when both are set.
	AdminUsername string
	AdminPassword string
	// SecretKey signs the login tokens: JWT_SECRET_KEY, else the key stored
	// in the database (UsePanelAccounts), else random per process.
	SecretKey string
	// UnsafeSecretReason says why JWT_SECRET_KEY was not used ("" when it was).
	UnsafeSecretReason string
	// Now is the clock (tests); nil means time.Now.
	Now func() time.Time
}

var current atomic.Pointer[Config]

func init() { current.Store(&Config{SecretKey: randomSecret()}) }

// FromEnv reads login settings, replacing missing, example or short signing
// keys with a fresh per-process secret until UsePanelAccounts loads the stored
// one (TemporarySecretWarning reports a key that could not be stored).
func FromEnv() Config {
	username, password := os.Getenv("ADMIN_USERNAME"), os.Getenv("ADMIN_PASSWORD")
	secret := os.Getenv("JWT_SECRET_KEY")
	reason := ""
	switch {
	case secret == "":
		reason = msgJWTSecretUnset
	case secret == "your-unique-secret-key-at-least-32-chars" || secret == "replace-with-at-least-32-random-characters":
		reason = msgJWTSecretPlaceholder
	case len(secret) < 32:
		reason = msgJWTSecretShort
	}
	if reason != "" {
		secret = randomSecret()
	}
	return Config{
		AdminUsername:      username,
		AdminPassword:      password,
		SecretKey:          secret,
		UnsafeSecretReason: reason,
	}
}

// TemporarySecretWarning logs that the signing key lasts only for this process,
// when login is enabled by the environment. The key itself is never logged.
func (c Config) TemporarySecretWarning() {
	if c.UnsafeSecretReason != "" && c.AdminUsername != "" && c.AdminPassword != "" {
		logx.Get("backend.common.auth").Warningf(msgJWTSecretRandom, c.UnsafeSecretReason)
	}
}

// Configure installs the configuration and returns the previous one.
func Configure(c Config) Config {
	if c.SecretKey == "" {
		c.SecretKey = randomSecret()
	}
	previous := current.Swap(&c)
	return *previous
}

// Current returns the installed configuration.
func Current() Config { return *current.Load() }

// randomSecret is secrets.token_urlsafe(48).
func randomSecret() string {
	b := make([]byte, 48)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func now() time.Time {
	if c := current.Load(); c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Account sources reported by Source.
const (
	SourceEnv   = "env"
	SourcePanel = "panel"
	SourceNone  = "none"
)

// accountRefresh bounds how long a password reset made by the command line
// (another process) takes to reach a running server.
const accountRefresh = 5 * time.Second

// AccountStore is the stored panel account (implemented by authstore.Store).
type AccountStore interface {
	Account(ctx context.Context) (authstore.Account, error)
	SetAccount(ctx context.Context, username, passwordHash string) (authstore.Account, error)
	ClearAccount(ctx context.Context) error
}

// ErrEnvManaged is returned for account changes while ADMIN_USERNAME and
// ADMIN_PASSWORD manage login.
var ErrEnvManaged = errors.New(msgEnvManaged)

// ErrNoAccountStore is returned for account changes before UsePanelAccounts.
var ErrNoAccountStore = errors.New(msgNoAccountStore)

// SavePanelAccount hashes password, stores the account (ending every earlier
// session) and installs it. The caller validates the values first.
func SavePanelAccount(ctx context.Context, username, password string) (authstore.Account, error) {
	if envEnabled(current.Load()) {
		return authstore.Account{}, ErrEnvManaged
	}
	panel.mu.Lock()
	store := panel.store
	panel.mu.Unlock()
	if store == nil {
		return authstore.Account{}, ErrNoAccountStore
	}
	hash, err := HashPassword(password)
	if err != nil {
		return authstore.Account{}, err
	}
	account, err := store.SetAccount(ctx, username, hash)
	if err != nil {
		return authstore.Account{}, err
	}
	SetPanelAccount(account)
	return account, nil
}

// ClearPanelAccount removes the stored account: login is off afterwards.
func ClearPanelAccount(ctx context.Context) error {
	if envEnabled(current.Load()) {
		return ErrEnvManaged
	}
	panel.mu.Lock()
	store := panel.store
	panel.mu.Unlock()
	if store == nil {
		return ErrNoAccountStore
	}
	if err := store.ClearAccount(ctx); err != nil {
		return err
	}
	return refreshPanel(ctx)
}

var panel struct {
	mu      sync.Mutex
	store   AccountStore
	account atomic.Pointer[authstore.Account]
	loaded  atomic.Int64
}

// UsePanelAccounts makes the stored account enable login when the environment
// does not, and loads it now.
func UsePanelAccounts(ctx context.Context, store AccountStore) error {
	panel.mu.Lock()
	panel.store = store
	panel.mu.Unlock()
	if store == nil {
		panel.account.Store(nil)
		return nil
	}
	return refreshPanel(ctx)
}

func refreshPanel(ctx context.Context) error {
	panel.mu.Lock()
	defer panel.mu.Unlock()
	if panel.store == nil {
		return nil
	}
	account, err := panel.store.Account(ctx)
	if err != nil {
		return err
	}
	panel.account.Store(&account)
	panel.loaded.Store(time.Now().UnixNano())
	return nil
}

// SetPanelAccount installs an account this process has just stored.
func SetPanelAccount(account authstore.Account) {
	panel.mu.Lock()
	defer panel.mu.Unlock()
	panel.account.Store(&account)
	panel.loaded.Store(time.Now().UnixNano())
}

// PanelAccount returns the stored account, re-read at most every few seconds.
// A read failure keeps the last account rather than turning login off.
func PanelAccount() authstore.Account {
	if time.Since(time.Unix(0, panel.loaded.Load())) > accountRefresh {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if err := refreshPanel(ctx); err != nil {
			logx.Get("backend.common.auth").Warningf(msgAccountReadFailed, err)
			panel.loaded.Store(time.Now().UnixNano())
		}
		cancel()
	}
	if a := panel.account.Load(); a != nil {
		return *a
	}
	return authstore.Account{}
}

func envEnabled(c *Config) bool { return c.AdminUsername != "" && c.AdminPassword != "" }

// Source reports where the login account comes from: SourceEnv, SourcePanel
// or SourceNone (login disabled).
func Source() string {
	if envEnabled(current.Load()) {
		return SourceEnv
	}
	if PanelAccount().Set() {
		return SourcePanel
	}
	return SourceNone
}

// IsAuthEnabled reports whether login is required.
func IsAuthEnabled() bool { return Source() != SourceNone }

// CheckCredentials reports whether username and password match the active
// account.
func CheckCredentials(username, password string) bool {
	c := current.Load()
	if envEnabled(c) {
		return equalCredential(username, c.AdminUsername)&equalCredential(password, c.AdminPassword) == 1
	}
	account := PanelAccount()
	return account.Set() && equalCredential(username, account.Username) == 1 && CheckPassword(password, account.PasswordHash)
}

// SetSecret replaces the signing key (the key stored in the database).
func SetSecret(secret string) {
	next := *current.Load()
	next.SecretKey = secret
	current.Store(&next)
}

// ParseBearerToken is parse_bearer_token: the token of "Bearer <token>"
// when it is 1–8192 printable ASCII characters without spaces, else "", false.
func ParseBearerToken(header string, present bool) (string, bool) {
	if !present || !strings.HasPrefix(header, "Bearer ") {
		return "", false
	}
	token := header[len("Bearer "):]
	if token == "" || len([]rune(token)) > MaxAuthTokenLength {
		return "", false
	}
	for _, r := range token {
		if r < 0x21 || r > 0x7e {
			return "", false
		}
	}
	return token, true
}

// IsTokenWithinLength is is_token_within_length: a non-empty string of at
// most 8192 characters.
func IsTokenWithinLength(token string) bool {
	n := len([]rune(token))
	return n > 0 && n <= MaxAuthTokenLength
}

// GenerateToken is generate_token(username): {"username", "exp": now+24h,
// "iat": now} as integer UTC seconds, plus the panel account's session
// version ("sv") when the stored account is active.
func GenerateToken(username string) (string, error) {
	t := now().UTC()
	claims := struct {
		Username string `json:"username"`
		Expires  int64  `json:"exp"`
		IssuedAt int64  `json:"iat"`
		Session  *int64 `json:"sv,omitempty"`
	}{username, t.Add(ExpirationHours * time.Hour).Unix(), t.Unix(), nil}
	if Source() == SourcePanel {
		version := PanelAccount().SessionVersion
		claims.Session = &version
	}
	return EncodeHS256(claims, current.Load().SecretKey)
}

// currentSession reports whether claims belong to the current panel account
// session; tokens of an older version were ended by an account change.
func currentSession(claims *Claims) bool {
	if Source() != SourcePanel {
		return true
	}
	var version int64
	if raw, ok := claims.Extra["sv"]; ok && json.Unmarshal(raw, &version) != nil {
		return false
	}
	return version == PanelAccount().SessionVersion
}

// Verification is the result of verify_token: the claims, or Python's
// {'error': 'expired'} / {'error': 'invalid', 'detail': str(exc)}.
type Verification struct {
	Claims *Claims
	// Error is "" (decoded), "expired" or "invalid".
	Error string
	// Detail is str(exc) for "invalid".
	Detail string
}

// Failed is `not payload or 'error' in payload`: no claims, empty claims,
// a decoding error, or claims that themselves carry an "error" key (Python
// cannot tell those from its own error dict).
func (v Verification) Failed() bool {
	if v.Error != "" || v.Claims.empty() {
		return true
	}
	return v.Claims.Error != nil
}

// errorCode and detail are payload['error'] and payload.get('detail', ...).
func (v Verification) errorCode() any {
	if v.Error != "" {
		return v.Error
	}
	return claimString(v.Claims.Error)
}

func (v Verification) detail() string {
	if v.Error != "" {
		if v.Error == "invalid" {
			return v.Detail
		}
		return "unknown error"
	}
	if v.Claims.Detail != nil {
		var value any
		if json.Unmarshal(v.Claims.Detail, &value) == nil {
			return fmt.Sprint(value)
		}
	}
	return "unknown error"
}

// VerifyToken is verify_token(token): the claims, or the reason the token
// is expired or invalid. An error other than a *TokenError is returned.
func VerifyToken(token string) (Verification, error) {
	claims, err := DecodeHS256(token, current.Load().SecretKey, now())
	if err == nil {
		if !currentSession(claims) {
			return Verification{Error: "expired"}, nil
		}
		return Verification{Claims: claims}, nil
	}
	if te, ok := err.(*TokenError); ok {
		if te.Expired {
			return Verification{Error: "expired"}, nil
		}
		return Verification{Error: "invalid", Detail: te.Message}, nil
	}
	return Verification{}, err
}

func bearerOf(c *httpx.Ctx) (string, bool) {
	header, present := c.Header("Authorization")
	return ParseBearerToken(header, present)
}

// Require is the require_auth decorator: internal calls and auth-disabled
// mode pass; otherwise a valid Bearer JWT is required.
func Require(next httpx.HandlerFunc) httpx.HandlerFunc {
	return func(c *httpx.Ctx) (*httpx.Response, error) {
		if c.IsInternalCall() || !IsAuthEnabled() {
			return next(c)
		}
		token, ok := bearerOf(c)
		if !ok {
			return httpx.Message(401, false, msgMissingCredentials), nil
		}
		result, err := VerifyToken(token)
		if err != nil {
			return nil, err
		}
		if result.Claims.empty() && result.Error == "" {
			return httpx.Message(401, false, msgSessionInvalid), nil
		}
		if result.Failed() {
			if result.errorCode() == "expired" {
				return httpx.JSONStatus(401, failure{Message: msgExpired, Error: "token_expired"}), nil
			}
			return httpx.JSONStatus(401, failure{Message: msgInvalid + result.detail(), Error: "token_invalid"}), nil
		}
		return next(c)
	}
}

// ValidateResult reports unrestricted access in Valid. A profile token only
// authorizes the specific download checked by RegisterDownload.
type ValidateResult struct {
	Valid     bool
	Message   string
	profileID string
}

// equalCredential compares secrets without leaking their matching prefix or length.
func equalCredential(candidate, expected string) int {
	a := sha256.Sum256([]byte(candidate))
	b := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(a[:], b[:])
}

var publicExactPaths = map[string]bool{
	"/api/auth/status": true, "/api/auth/login": true, "/api/config/mihomo": true, "/api/config/surge": true,
	"/api/config/loon": true, "/api/config/mosdns": true, "/api/config/oxidns": true,
	"/api/mosdns/rule-proxy": true,
	"/api/agents/register":   true, "/api/agents/install-script": true, "/api/agents/core-install-script": true,
	"/api/agents/docker-compose": true, "/api/agents/docker-run": true,
	"/api/agents/gateway-network-probe.sh": true,
	"/api/agents/docker-mihomo-compose":    true, "/api/agents/docker-mihomo-run": true,
	"/api/agents/docker-mosdns-compose": true, "/api/agents/docker-mosdns-run": true,
	"/api/version": true, "/": true, "/mcp": true,
}

var publicPrefixes = []string{"/api/rule-library/content/", "/api/rules/local/", "/mcp/", "/api/static/agents/", "/assets/", "/static/"}

// Endpoints that never need a panel JWT at the gate: installer downloads,
// short-lived session capabilities, and routes that check Agent credentials
// themselves.
var publicEndpoints = map[string]bool{
	"agents.download_core": true, "agents.download_agent_binary": true, "agents.download_install_command": true,
	"agents.gateway_installation_script": true, "agents.gateway_installation_enroll": true,
	"agents.docker_oxidns_ha_enroll": true,
	"agents.agent_heartbeat":         true, "agents.agent_traffic_report": true, "agents.agent_traffic_history_report": true,
	"agents.get_agent_config":  true,
	"agents.get_agent_upgrade": true, "agents.report_agent_upgrade": true,
	"custom_config.linux_gateway_rule_provider": true, "profiles.linux_gateway_rule_provider": true,
	"custom_config.linux_gateway_source_provider": true, "profiles.linux_gateway_source_provider": true,
}

var profilePublicPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^/api/config/[A-Za-z0-9][A-Za-z0-9_-]{0,63}/(?:mihomo|surge|loon|mosdns|oxidns)\z`),
	regexp.MustCompile(`^/api/config/[A-Za-z0-9][A-Za-z0-9_-]{0,63}/loon/[^/]+\z`),
	regexp.MustCompile(`^/api/profiles/[A-Za-z0-9][A-Za-z0-9_-]{0,63}/mosdns/rule-proxy\z`),
	regexp.MustCompile(`^/api/profiles/[A-Za-z0-9][A-Za-z0-9_-]{0,63}/(?:subscriptions/[^/]+/proxies|aggregations/[^/]+/provider|rules/local/[^/]+|rule-library/content/[^/]+)\z`),
}

// IsPublicPath reports whether the gate lets a path through without a JWT.
func IsPublicPath(path string) bool {
	if publicExactPaths[path] {
		return true
	}
	for _, prefix := range publicPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	for _, pattern := range profilePublicPatterns {
		if pattern.MatchString(path) {
			return true
		}
	}
	return false
}

// Gate is setup_before_request's before_auth: with authentication enabled,
// every request that is not internal, not to a public path and not to a
// self-authenticating endpoint needs a valid Bearer JWT.
func Gate(c *httpx.Ctx) (*httpx.Response, error) {
	if c.IsInternalCall() || !IsAuthEnabled() {
		return nil, nil
	}
	if publicEndpoints[c.Endpoint] || IsPublicPath(c.Path()) {
		return nil, nil
	}
	token, ok := bearerOf(c)
	if !ok {
		return httpx.Message(401, false, msgLoginRequired), nil
	}
	result, err := VerifyToken(token)
	if err != nil {
		return nil, err
	}
	if result.Failed() {
		return httpx.Message(401, false, msgSessionInvalid), nil
	}
	return nil, nil
}

// Install adds the gate before profile resolution so unauthenticated requests
// cannot distinguish missing profiles from existing ones (O9-L6).
func Install(app *httpx.App) { app.InsertBeforeRequest(0, Gate) }
