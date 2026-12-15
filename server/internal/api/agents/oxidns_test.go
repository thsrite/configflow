package agents_test

// Route cases of backend/test_oxidns_monitor.py
// (test_routes_require_admin_auth_and_never_accept_agent_token,
// test_clients_route_auth_no_store_and_agent_isolation) and
// backend/test_oxidns_dashboard.py
// (test_reset_route_auth_method_no_store_and_unchanged_config). A fake
// Agent client answers instead of the patched requests.Session / _request.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"configflow/internal/agents"
	"configflow/internal/agents/monitor"
	apiagents "configflow/internal/api/agents"
	"configflow/internal/deploy"
	"configflow/internal/httpx/httpxtest"
	"configflow/internal/model"
	"configflow/internal/oxidns"
)

const oxidnsToken = "agent-private-token-0123456789abcdef"

type oxidnsAgent struct {
	mu    sync.Mutex
	calls []string
}

func (a *oxidnsAgent) Do(_ context.Context, r agents.Request) (*agents.Response, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	u, _ := url.Parse(r.URL)
	a.calls = append(a.calls, u.Path)
	section := func() map[string]any { return map[string]any{"sample_size": 0, "rows": []any{}, "at_limit": false} }
	var data any
	switch u.Path {
	case "/api/oxidns/overview":
		data = map[string]any{
			"success":         true,
			"health":          map[string]any{"version": "1.6.1", "status": "ok", "uptime_ms": 1234, "instance_id": "instance"},
			"capabilities":    map[string]any{"query_recorders": []any{"records"}},
			"collected_at_ms": 1000, "source_revision": strings.Repeat("a", 64), "runtime_revision": strings.Repeat("d", 64),
			"metrics": "server_request_total{plugin_tag=\"udp\",protocol=\"udp\"} 5\n",
			"config":  "private configuration must not be forwarded",
		}
	case "/api/oxidns/rankings":
		blocked := section()
		blocked["available"] = true
		data = map[string]any{
			"success": true, "recorder": "records", "collected_at_ms": 1000,
			"source_revision": strings.Repeat("a", 64), "runtime_revision": strings.Repeat("d", 64), "instance_id": "instance",
			"retention_days": 7, "sample_limit": 10000, "clients": section(), "domains": section(), "blocked": blocked,
		}
	case "/api/oxidns/insights":
		data = map[string]any{
			"ok": true, "recorder": "log", "sample_size": 1, "sample_limit": 10000,
			"sample_since_ms": 1100, "sample_until_ms": 1100, "sample_truncated": false,
			"stats": []any{map[string]any{"kind": "matcher", "tag": "qs.match.main.test.1.0.qname", "matched": 1, "checked": 1, "query_total": 1}},
		}
	case "/api/oxidns/clients":
		data = map[string]any{
			"ok": true, "recorder": "records", "sample_size": 3,
			"rows":  []any{map[string]any{"key": "192.168.0.2", "count": 2}, map[string]any{"key": "2001:db8::2", "count": 1}},
			"token": "core-private-token",
		}
	default:
		data = map[string]any{"ok": true, "records": []any{}, "next_cursor": nil}
	}
	body, _ := json.Marshal(data)
	return &agents.Response{StatusCode: 200, Header: http.Header{}, Body: body}, nil
}

func (a *oxidnsAgent) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.calls)
}

func oxidnsServer(t *testing.T, version string) (*httpxtest.Server, *oxidnsAgent, httpxtest.Option) {
	t.Helper()
	reset := func() { agents.ResetRuntime(); monitor.ResetRankingsCache() }
	reset()
	t.Cleanup(reset)
	fake := &oxidnsAgent{}
	t.Cleanup(agents.SetDefaultClient(fake))
	s := httpxtest.New(t, httpxtest.Options{Auth: true})
	err := s.Repo.UpdateSystem(s.Context(), func(_ context.Context, system *model.System) error {
		return system.SetJSON("agents", mustRawJSON(t, []any{map[string]any{
			"id": "oxi", "name": "DNS", "service_type": "oxidns", "profile_id": "default",
			"token": oxidnsToken, "host": "127.0.0.1", "port": 8082, "version": version, "status": "online",
		}}))
	})
	if err != nil {
		t.Fatal(err)
	}
	m, err := agents.New(s.Context(), s.Repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	apiagents.NewHandler(apiagents.Deps{Repo: s.Repo, Agents: m}).Register(s.App.Router)
	return s, fake, s.Login()
}

func TestOxidnsRoutesRequireAdminAuthAndNeverAcceptAgentToken(t *testing.T) {
	s, fake, admin := oxidnsServer(t, "1.7.0-go")
	for _, suffix := range []string{"overview", "queries", "queries/42"} {
		path := "/api/agents/oxi/oxidns/" + suffix
		s.Get(path).WantStatus(401)
		s.Get(path, httpxtest.Bearer(oxidnsToken)).WantStatus(401)
	}
	if fake.count() != 0 {
		t.Fatal(fake.calls)
	}
	r := s.Get("/api/agents/oxi/oxidns/overview", admin).WantStatus(200)
	if r.Header.Get("Cache-Control") != "no-store" || r.Contains(oxidnsToken) || r.Contains("private configuration") {
		t.Fatal(r.Header, r.Text())
	}
	before := fake.count()
	s.Post("/api/agents/oxi/oxidns/overview", admin).WantStatus(405)
	if fake.count() != before {
		t.Fatal(fake.calls)
	}
}

func TestOxidnsClientsRouteAuthNoStoreAndAgentIsolation(t *testing.T) {
	s, fake, admin := oxidnsServer(t, "1.7.1-go")
	endpoint := "/api/agents/oxi/oxidns/clients"
	s.Get(endpoint).WantStatus(401)
	s.Get(endpoint, httpxtest.Bearer(oxidnsToken)).WantStatus(401)
	s.Post(endpoint, admin).WantStatus(405)
	if fake.count() != 0 {
		t.Fatal(fake.calls)
	}
	r := s.Get(endpoint, admin).WantStatus(200)
	if r.Header.Get("Cache-Control") != "no-store" || r.Contains(oxidnsToken) || r.Contains("core-private-token") {
		t.Fatal(r.Header, r.Text())
	}
	before := fake.count()
	wantBodyJSON(t, s.Get("/api/agents/missing/oxidns/clients", admin).WantStatus(404), map[string]any{
		"success": false, "code": "AGENT_NOT_FOUND", "message": "未找到这台 Agent。",
	})
	r = s.Get(endpoint+"?agent_id=elsewhere", admin).WantStatus(400)
	if r.Header.Get("Cache-Control") != "no-store" || fake.count() != before {
		t.Fatal(r.Header, fake.calls)
	}
}

func TestOxidnsResetRouteAuthMethodNoStoreAndUnchangedConfig(t *testing.T) {
	s, fake, admin := oxidnsServer(t, "1.8.14-go")
	url := "/api/agents/oxi/oxidns/dashboard/reset"
	s.Post(url, httpxtest.JSON(map[string]any{})).WantStatus(401)
	s.Post(url, httpxtest.JSON(map[string]any{}), httpxtest.Bearer(oxidnsToken)).WantStatus(401)
	s.Get(url, admin).WantStatus(405)
	if fake.count() != 0 {
		t.Fatal(fake.calls)
	}
	before, err := s.Repo.Store().Fingerprint()
	if err != nil {
		t.Fatal(err)
	}
	r := s.Post(url, httpxtest.JSON(map[string]any{}), admin).WantStatus(200)
	if r.Header.Get("Cache-Control") != "no-store" || mapObj(parseBodyMap(t, r), "statistics")["reason"] != "manual" || r.Contains(oxidnsToken) {
		t.Fatal(r.Header, r.Text())
	}
	after, _ := s.Repo.Store().Fingerprint()
	if before != after {
		t.Fatal("configuration changed", before, after)
	}
	invalid := map[string]any{"success": false, "code": "INVALID_QUERY", "message": "重置请求格式无效。"}
	wantBodyJSON(t, s.Post(url+"?agent_id=elsewhere", httpxtest.JSON(map[string]any{}), admin).WantStatus(400), invalid)
	wantBodyJSON(t, s.Post(url, httpxtest.JSON(map[string]any{"recorder": strings.Repeat("x", 3000)}), admin).WantStatus(400), invalid)
	wantBodyJSON(t, s.Post(url, httpxtest.Body([]byte("{"), "application/json"), admin).WantStatus(400), invalid)
	wantBodyJSON(t, s.Post(url, httpxtest.Body([]byte("{}"), "text/plain"), admin).WantStatus(400), invalid)
	wantBodyJSON(t, s.Post(url, httpxtest.Body([]byte(`{"recorder": "../x"}`), "application/json"), admin).WantStatus(400),
		map[string]any{"success": false, "code": "INVALID_QUERY", "message": "查询条件无效，请检查筛选内容。"})
	s.Get("/api/agents/oxi/oxidns/overview?recorder=records", admin).WantStatus(200)
	s.Get("/api/agents/oxi/oxidns/overview?unknown=1", admin).WantStatus(400)
}

func TestMatcherUsesAppliedBundleAndLiveLibraryName(t *testing.T) {
	s, fake, admin := oxidnsServer(t, monitor.InsightsAgentVersion)
	ctx := s.Context()
	const endpoint = "/api/agents/oxi/oxidns/insights?view=matchers&recorder=log&since_ms=1000&until_ms=2000"
	if r := s.Get(endpoint, admin).WantStatus(200); !r.Contains("qs.match.main.test") || r.Contains("matcher_info") {
		t.Fatal(r.Text())
	}
	setName := func(name string) {
		t.Helper()
		if err := s.Repo.UpdateShared(ctx, func(_ context.Context, shared *model.Shared) error {
			shared.RuleLibrary = []model.RuleLibraryItem{{ID: "source", Name: name, Behavior: new("domain")}}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	setName("示例分流")
	if _, err := s.Repo.UpdateProfile(ctx, "default", func(_ context.Context, p *model.Profile) error {
		p.RuleConfigs = []model.RuleConfig{{ID: "reference", ItemType: "ruleset", LibraryRuleID: "source"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	config, err := s.Repo.Config(ctx, "default", nil)
	if err != nil {
		t.Fatal(err)
	}
	source, err := deploy.SourceFromConfig(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	main := []byte(fmt.Sprintf(`plugins:
  - tag: main.test
    type: sequence
    args:
      - exec: $recorder
      - matches: [qname $rules_domain_27]
        exec: goto china_dns
  - tag: rules_domain_27
    type: domain_set
    args:
      files: [./rules/%s_domain.txt]
  - tag: recorder
    type: query_recorder
    args: {file: private-file}
`, oxidns.TagFor("rule", oxidns.S("reference"))))
	version := fmt.Sprintf("%x", sha256.Sum256(main))
	manifest := deploy.Manifest{ProtocolVersion: 1, DeploymentID: "applied", AgentID: "oxi", ProfileID: "default", ServiceType: "oxidns", ConfigPath: "config.yaml",
		Files: []deploy.File{{Path: "config.yaml", Role: deploy.RoleConfig, Size: int64(len(main)), SHA256: version}}}
	bundle, err := deploy.Pack(manifest, map[string]deploy.Content{"config.yaml": {Data: main, Role: deploy.RoleConfig}}, version, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := deploy.NewReceipts(s.Repo).Capture(ctx, "oxi", bundle, source, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Repo.UpdateSystem(ctx, func(_ context.Context, system *model.System) error {
		a := &system.Agents[0]
		a.ConfigVersion, a.PushedAt = version, new("2026-01-01T00:00:00Z")
		a.AppliedContent = &model.AppliedContent{ProfileID: "default", ServiceType: "oxidns", DeploymentID: "applied", ConfigVersion: version}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"示例分流", "改名后的分流"} {
		setName(name)
		r := s.Get(endpoint, admin).WantStatus(200)
		if !r.Contains(name) || !r.Contains(`"library_id":"source"`) || !r.Contains(`"action":"direct"`) || !r.Contains("pushed_at") || r.Contains("private-file") {
			t.Fatal(r.Text())
		}
	}
	if fake.count() != 3 {
		t.Fatalf("unexpected Agent calls: %v", fake.calls)
	}
}
