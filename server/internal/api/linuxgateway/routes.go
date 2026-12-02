// Package linuxgateway translates gateway editor and authenticated provider HTTP
// routes. Draft transactions and device operations belong to their owners.
package linuxgateway

import (
	"encoding/json"
	"errors"
	"strings"

	"configflow/internal/agents"
	"configflow/internal/auth"
	"configflow/internal/gateway"
	"configflow/internal/gateway/draft"
	"configflow/internal/gateway/host"
	"configflow/internal/httpx"
	"configflow/internal/repo"
	"configflow/internal/routersplit"
	"configflow/internal/setupflow"
)

// Handler serves the Linux gateway editor and provider routes backed by
// explicit services.
type Handler struct {
	Repo       *repo.Repository
	Agents     *agents.Manager
	RuleReader gateway.RuleSourceReader
}

// NewHandler constructs a Linux gateway Handler. Nil dependencies fall back to
// context/package defaults until W11.
func NewHandler(r *repo.Repository, m *agents.Manager, ruleReader gateway.RuleSourceReader) *Handler {
	return &Handler{Repo: r, Agents: m, RuleReader: ruleReader}
}

// Register adds the legacy and explicit-profile editor/provider routes to r.
func (h *Handler) Register(r *httpx.Router) {
	for _, root := range []struct{ editor, provider, endpoint string }{{"/api/custom-config/linux-gateway", "/api/custom-config/linux-gateway", "custom_config"}, {"/api/profiles/<profile_id>/custom-config/linux-gateway", "/api/profiles/<profile_id>/linux-gateway", "profiles"}} {
		for _, suffix := range []string{"", "/preview", "/restore", "/restore/preview"} {
			methods := []string{"POST"}
			if suffix == "" {
				methods = append(methods, "GET")
			}
			r.Handle(methods, root.editor+suffix, root.endpoint+".linux_gateway_settings", auth.Require(h.editor))
		}
		auth.RegisterDownload(r, root.provider+"/rules/<path:rule_id>", root.endpoint+".linux_gateway_rule_provider", h.Repo, auth.ProfileConfiguration, h.provider)
		auth.RegisterDownload(r, root.provider+"/source/<path:rule_id>", root.endpoint+".linux_gateway_source_provider", h.Repo, auth.ProfileConfiguration, h.provider)
	}
}

func responseError(err error, status int) (*httpx.Response, error) {
	if errors.Is(err, setupflow.ErrReadSession) {
		return httpx.Message(500, false, setupflow.ErrReadSession.Error()), nil
	}
	var split *routersplit.RouterSplitError
	if errors.As(err, &split) {
		return httpx.JSONStatus(split.Status, struct {
			Success bool   `json:"success"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}{false, split.Code, split.Error()}), nil
	}
	var gw *gateway.Error
	if errors.As(err, &gw) {
		return httpx.Message(status, false, gw.Error()), nil
	}
	return nil, err
}
func (h *Handler) editor(c *httpx.Ctx) (*httpx.Response, error) {
	if h == nil || h.Repo == nil {
		return nil, errors.New("api/linuxgateway: repository is nil")
	}
	r := h.Repo
	profile, err := r.ResolveProfileID(c.Context(), c.Param("profile_id"))
	if err != nil {
		return nil, err
	}
	m := h.Agents
	if m == nil {
		return nil, errors.New("api/linuxgateway: agents manager is nil")
	}
	op := draft.Operation{ProfileID: profile, BaseURL: strings.TrimRight(c.HostURL(), "/"), Write: c.Request.Method == "POST", Preview: strings.HasSuffix(c.Request.URL.Path, "/preview"), Restore: strings.Contains(c.Request.URL.Path, "/linux-gateway/restore")}
	if op.Write {
		if !c.BindSilent(&op.Body) || op.Body == nil {
			return httpx.Message(400, false, msgSettingsJSON), nil
		}
	}
	service := draft.Service{Repository: r, Host: &host.Bridge{Repository: r, Manager: m}}
	data, err := service.Execute(c.Context(), op)
	if err != nil {
		return responseError(err, 400)
	}
	return httpx.JSON(json.RawMessage(data)).NoStore(), nil
}
func (h *Handler) provider(c *httpx.Ctx, d auth.Download) (*httpx.Response, error) {
	gw := gateway.NewConfigWithReader(h.Repo, d.Config, h.RuleReader)
	var err error
	var content string
	if strings.Contains(c.Request.URL.Path, "/linux-gateway/source/") {
		content, err = gw.SourceYAML(c.Context(), c.Param("rule_id"), nil)
	} else {
		content, err = gw.ProviderYAML(c.Context(), c.Param("rule_id"), nil)
	}
	if err != nil {
		return responseError(err, 503)
	}
	return httpx.Bytes(200, "text/yaml; charset=utf-8", []byte(content)).NoStore(), nil
}
