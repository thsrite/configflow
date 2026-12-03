package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"configflow/internal/auth"
	"configflow/internal/convert/mihomoenv"
	"configflow/internal/httpx"
	"configflow/internal/logx"
	"configflow/internal/model"
	"configflow/internal/repo"
	"configflow/internal/substore"
)

const profileMainToken = "synthetic-main-token"

func seedTokenDownloads(t *testing.T, app *App) {
	t.Helper()
	ctx := t.Context()
	if _, err := app.Repo.CreateProfileRecord(ctx, repo.ProfileCreation{ID: "p2", Name: "第二空间"}, ""); err != nil {
		t.Fatal(err)
	}
	feeds := []string{"s1", "s2", "member", "covered", "inactive"}
	err := app.Repo.Update(ctx, func(_ context.Context, d *model.Document) error {
		d.System.SystemConfig.ConfigToken = profileMainToken
		d.System.SystemConfig.ServerDomain = "https://panel.example.com"
		d.Shared.Subscriptions = nil
		for _, id := range feeds {
			d.Shared.Subscriptions = append(d.Shared.Subscriptions, model.Subscription{ID: id, Name: "feed-" + id, URL: "https://example.com/" + id, Interval: new(model.Int(0))})
		}
		d.Shared.Aggregations = []model.Aggregation{
			{ID: "a1", Name: "aggregate-one", Subscriptions: []string{"member", "covered"}},
			{ID: "a2", Name: "aggregate-two", Subscriptions: []string{"s2"}},
		}
		d.Shared.RuleLibrary = append(d.Shared.RuleLibrary, model.RuleLibraryItem{ID: "nets", Name: "nets", SourceType: new("content"), Content: new("192.0.2.0/24"), Behavior: new("ipcidr"), Format: new("text")})
		for _, p := range d.Profiles {
			p.ProxyGroups = []model.ProxyGroup{{ID: "group", Name: "Selected", Type: "select", Subscriptions: new([]string{"s1", "covered"}), Aggregations: new([]string{"a1"})},
				{ID: "inactive", Name: "Inactive", Type: "select", Enabled: new(false), Subscriptions: new([]string{"inactive"})}}
			if p.Key() == "p2" {
				p.ProxyGroups = []model.ProxyGroup{{ID: "group", Name: "Selected", Type: "select", Subscriptions: new([]string{"s2"}), Aggregations: new([]string{"a2"})}}
			}
			p.MosDNS.DirectRulesets, p.MosDNS.ProxyRulesets = nil, nil
			p.MosDNS.DirectRules, p.MosDNS.ProxyRules = nil, nil
			p.RuleConfigs = []model.RuleConfig{{ID: "selected", ItemType: "ruleset", LibraryRuleID: "nets", Policy: new("DIRECT")}}
			if err := p.Mihomo.LinuxGateway.UnmarshalJSON([]byte(`{"enabled":true,"rule_set_ids":["selected"]}`)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range feeds {
		nodes := []model.Node{{ID: "node-" + id, Name: "node-" + id + "-" + profileMainToken, Type: "http", Server: "192.0.2.1", Port: new(model.Int(8080))}}
		if _, err := substore.SaveCache(ctx, app.Repo, id, nodes, &substore.CacheMetadata{URL: new("https://example.com/" + id)}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProfileTokenDownloads(t *testing.T) {
	app := newProductionApp(t)
	app.Runtime.RunStartup(t.Context())
	t.Cleanup(func() { app.Runtime.Stop(5 * time.Second) })
	mihomoenv.OverrideForTest(t, app.Repo, app.SubStore, app.Provider)
	previous := auth.Configure(auth.Config{AdminUsername: "synthetic-admin", AdminPassword: "synthetic-password"})
	t.Cleanup(func() { auth.Configure(previous) })
	seedTokenDownloads(t, app)
	jwt, err := auth.GenerateToken("synthetic-admin")
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "requests.log")
	logger, err := logx.Setup(logx.Config{File: logPath, Level: logx.Debug})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { logger.Close() })
	var accessLog bytes.Buffer
	edge := &httpx.Edge{API: app.HTTP, AccessLog: &accessLog}
	request := func(method, path, token, bearer string, internal bool) *httptest.ResponseRecorder {
		u, err := url.Parse(path)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			q := u.Query()
			q.Set("token", token)
			u.RawQuery = q.Encode()
		}
		req := httptest.NewRequest(method, u.String(), nil)
		req.Header.Set("If-None-Match", `"synthetic-other-credential"`)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if internal {
			req.Header.Set(httpx.InternalCallHeader, httpx.InternalCallToken())
		}
		reply := httptest.NewRecorder()
		edge.ServeHTTP(reply, req)
		return reply
	}
	manage := func(method, id string) string {
		reply := request(method, "/api/profiles/"+id+"/access-token", "", jwt, false)
		var out struct {
			Token string `json:"access_token"`
		}
		if reply.Code != 200 || json.Unmarshal(reply.Body.Bytes(), &out) != nil {
			t.Fatal("token management", reply.Code, reply.Body.String())
		}
		return out.Token
	}
	engines := []string{"mihomo", "surge", "loon", "mosdns", "oxidns"}
	previousOutput := make(map[string]string)
	for _, engine := range engines {
		got := request("GET", "/api/config/default/"+engine, profileMainToken, "", false)
		if got.Code != 200 {
			t.Fatalf("baseline %s: %d", engine, got.Code)
		}
		previousOutput[engine] = got.Body.String()
	}
	publishBefore, _, err := app.Repo.PublishConfig(t.Context(), "default", true)
	if err != nil {
		t.Fatal(err)
	}
	before, err := json.Marshal(publishBefore)
	if err != nil {
		t.Fatal(err)
	}
	// Compare actual emitted URLs with the permissions asserted by the matrix.
	clients := previousOutput["mihomo"] + previousOutput["surge"] + previousOutput["loon"]
	for _, row := range []struct {
		url     string
		allowed bool
	}{
		{"/subscriptions/s1/proxies", true}, {"/subscriptions/s2/proxies", false}, {"/subscriptions/covered/proxies", true},
		{"/subscriptions/member/proxies", false}, {"/subscriptions/inactive/proxies", false},
		{"/aggregations/a1/provider", true}, {"/aggregations/a2/provider", false},
	} {
		if strings.Contains(clients, row.url) != row.allowed {
			t.Errorf("provider URL selection %s, want %t", row.url, row.allowed)
		}
	}
	rotated := manage("POST", "default")
	p1 := manage("POST", "default")
	cleared := manage("POST", "p2")
	manage("DELETE", "p2")
	p2 := manage("POST", "p2")
	published, _, err := app.Repo.PublishConfig(t.Context(), "default", true)
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(published)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("token management changed Agent publish input", err)
	}
	settings, err := app.Repo.SystemConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	type target struct {
		path, owner string
		legacy      bool
	}
	var targets []target
	for _, engine := range []string{"mihomo", "surge", "loon", "loon/demo.lcf", "mosdns", "oxidns"} {
		targets = append(targets, target{"/api/config/default/" + engine, p1, false}, target{"/api/config/p2/" + engine, p2, false})
		if !strings.Contains(engine, "/") {
			targets = append(targets, target{"/api/config/" + engine, p1, false})
		}
	}
	for _, prefix := range []string{"/api/profiles/default", "/api", "/api/profiles/p2"} {
		owner, feed, agg := p1, "s1", "a1"
		if prefix == "/api/profiles/p2" {
			owner, feed, agg = p2, "s2", "a2"
		}
		for _, id := range []string{"s1", "s2", "member", "covered", "inactive"} {
			allowed := ""
			if id == feed || (owner == p1 && id == "covered") {
				allowed = owner
			}
			targets = append(targets, target{prefix + "/subscriptions/" + id + "/proxies", allowed, prefix == "/api"})
		}
		for _, id := range []string{"a1", "a2"} {
			allowed := ""
			if id == agg {
				allowed = owner
			}
			targets = append(targets, target{prefix + "/aggregations/" + id + "/provider", allowed, prefix == "/api"})
		}
	}
	targets = append(targets, target{"/api/subscriptions/proxies", "", true}, target{"/api/subscriptions/s2/proxies?profile=p2", p2, true})
	for _, suffix := range []string{"/rules/selected", "/source/selected"} {
		targets = append(targets, target{"/api/profiles/default/linux-gateway" + suffix, p1, false}, target{"/api/profiles/p2/linux-gateway" + suffix, p2, false}, target{"/api/custom-config/linux-gateway" + suffix, p1, false})
	}
	credentials := []struct{ name, token string }{{"无", ""}, {"主", profileMainToken}, {"P1", p1}, {"P2", p2}, {"规则代理", settings.RuleProxyToken}, {"轮换前", rotated}, {"清除前", cleared}}
	for _, row := range targets {
		t.Run(row.path, func(t *testing.T) {
			invalid := request("GET", row.path, "synthetic-invalid", "", false)
			if invalid.Code != 401 {
				t.Fatal("invalid credential", invalid.Code)
			}
			for _, credential := range credentials {
				token := credential.token
				want := 401
				if !row.legacy && (token == profileMainToken || token != "" && token == row.owner) {
					want = 200
				}
				got := request("GET", row.path, token, "", false)
				if got.Code != want {
					t.Fatalf("credential %s: status %d, want %d; %.420s", credential.name, got.Code, want, got.Body.String())
				}
				if want == 401 && !bytes.Equal(got.Body.Bytes(), invalid.Body.Bytes()) {
					t.Fatal("denial body differs from invalid credential")
				}
				if token == p1 || token == p2 {
					if want == 401 && got.Header().Get("X-ConfigFlow-Profile") != "" {
						t.Fatal("scoped denial disclosed the profile")
					}
					if strings.Contains(got.Body.String(), "token="+profileMainToken) {
						t.Fatal("scoped response contains a main-token link")
					}
				}
			}
		})
	}
	// The 404 body is the exact production response from 6b8fa9f9b.
	const notFound = `{"message":"Profile not found: missing","success":false}`
	const denied = `{"message":"Invalid or missing authentication","success":false}`
	for _, tc := range []struct {
		name, token, bearer string
		internal            bool
		status              int
		body                string
	}{
		{"anonymous", "", "", false, 404, notFound},
		{"invalid", "synthetic-invalid", "", false, 404, notFound},
		{"main", profileMainToken, "", false, 404, notFound},
		{"login", "", jwt, false, 404, notFound},
		{"internal", "", "", true, 404, notFound},
		{"rule proxy", settings.RuleProxyToken, "", false, 404, notFound},
		{"rotated", rotated, "", false, 404, notFound},
		{"cleared", cleared, "", false, 404, notFound},
		{"P1", p1, "", false, 401, denied},
		{"P2", p2, "", false, 401, denied},
	} {
		t.Run("missing profile/"+tc.name, func(t *testing.T) {
			for _, path := range []string{
				"/api/config/missing/surge", "/api/profiles/missing/linux-gateway/source/selected",
				"/api/profiles/missing/subscriptions/s1/proxies", "/api/profiles/missing/aggregations/a1/provider",
			} {
				got := request("GET", path, tc.token, tc.bearer, tc.internal)
				if got.Code != tc.status || got.Body.String() != tc.body || got.Header().Get("X-ConfigFlow-Profile") != "" {
					t.Errorf("%s: got %d %q (profile %q), want %d %q without a profile header", path, got.Code, got.Body.String(), got.Header().Get("X-ConfigFlow-Profile"), tc.status, tc.body)
				}
			}
		})
	}
	for _, path := range []string{"/api/profiles/default/subscriptions/missing/proxies", "/api/profiles/default/aggregations/missing/provider"} {
		got := request("GET", path, p1, "", false)
		invalid := request("GET", path, "synthetic-invalid", "", false)
		if got.Code != 401 || invalid.Code != 401 || got.Body.String() != invalid.Body.String() {
			t.Errorf("missing resource: %s: %d / %d", path, got.Code, invalid.Code)
		}
		if invalid.Header().Get("X-ConfigFlow-Profile") != "default" || got.Header().Get("X-ConfigFlow-Profile") != "" {
			t.Errorf("missing resource: %s: invalid and scoped credentials received unexpected profile headers", path)
		}
		if got := request("GET", path, profileMainToken, "", false); got.Code != 404 {
			t.Errorf("main token: %s: %d", path, got.Code)
		}
	}
	for _, path := range []string{"/mcp", "/api/config/export", "/api/agents", "/api/profiles/p2/access-token"} {
		method := "GET"
		if path == "/mcp" {
			method = "POST"
		}
		for _, pair := range [][2]string{{p1, ""}, {"", p1}} {
			if got := request(method, path, pair[0], pair[1], false); got.Code != 401 {
				t.Errorf("management accepted scoped token: %s %d", path, got.Code)
			}
		}
	}
	// A valid login/internal call takes precedence over a profile token.
	for _, engine := range engines {
		path := "/api/config/default/" + engine
		main := request("GET", path, profileMainToken, "", false)
		if main.Body.String() != previousOutput[engine] {
			t.Errorf("%s changed after setting a profile credential", engine)
		}
		for _, input := range []struct {
			token, bearer string
			internal      bool
		}{{p1, "", false}, {p2, jwt, false}, {p2, "", true}, {p1, "", false}, {profileMainToken, "", false}} {
			got := request("GET", path, input.token, input.bearer, input.internal)
			if got.Code != 200 {
				t.Errorf("%s content: %d", engine, got.Code)
				continue
			}
			if input.token != profileMainToken && (got.Header().Get("Cache-Control") != "no-store" || got.Header().Get("ETag") != "") {
				t.Errorf("%s shared URL could cache another credential", engine)
			}
			if input.token != p1 {
				if got.Body.String() != main.Body.String() {
					t.Errorf("%s unrestricted output changed", engine)
				}
			} else if strings.Contains(main.Body.String(), "token="+profileMainToken) && !strings.Contains(got.Body.String(), "token="+p1) {
				t.Errorf("%s lost scoped links", engine)
			}
		}
	}
	for _, part := range []string{"subscriptions/s1/proxies", "aggregations/a1/provider"} {
		for _, format := range []string{"mihomo", "surge", "loon"} {
			path := "/api/profiles/default/" + part + "?format=" + format
			for _, token := range []string{p1, profileMainToken, p1, profileMainToken} {
				got := request("GET", path, token, "", false)
				if got.Code != 200 || !strings.Contains(got.Body.String(), "node-") || !strings.Contains(got.Body.String(), "-"+profileMainToken) ||
					(token == p1 && strings.Contains(got.Body.String(), "token="+profileMainToken)) {
					t.Errorf("%s: %d %.300s", path, got.Code, got.Body.String())
				}
			}
		}
	}
	auth.Configure(auth.Config{})
	if _, err := app.Repo.SetDefaultProfile(t.Context(), "p2"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/config/surge", "/api/subscriptions/s2/proxies", "/api/aggregations/a2/provider"} {
		if got := request("GET", path, p2, "", false); got.Code != 200 {
			t.Errorf("new default %s: %d", path, got.Code)
		}
		got := request("GET", path, p1, "", false)
		if got.Code != 401 || got.Body.String() != request("GET", path, "synthetic-invalid", "", false).Body.String() {
			t.Errorf("previous default %s: %d", path, got.Code)
		}
	}
	if _, err := app.Repo.SetDefaultProfile(t.Context(), "default"); err != nil {
		t.Fatal(err)
	}
	// Without the login gate, legacy URLs use the resolved profile and the
	// same scope checks as explicit provider URLs.
	for _, row := range []struct{ path, owner string }{
		{"/api/subscriptions/proxies", ""},
		{"/api/subscriptions/s1/proxies", p1}, {"/api/subscriptions/s2/proxies", ""},
		{"/api/aggregations/a1/provider", p1}, {"/api/aggregations/a2/provider", ""},
		{"/api/subscriptions/s2/proxies?profile=p2", p2}, {"/api/aggregations/a2/provider?profile=p2", p2},
		{"/api/config/p2/surge", p2},
	} {
		t.Run("login-disabled"+row.path, func(t *testing.T) {
			invalid := request("GET", row.path, "synthetic-invalid", "", false)
			for _, credential := range credentials {
				want := 401
				if credential.token == profileMainToken || credential.token != "" && credential.token == row.owner {
					want = 200
				}
				got := request("GET", row.path, credential.token, "", false)
				if got.Code != want || (want == 401 && !bytes.Equal(got.Body.Bytes(), invalid.Body.Bytes())) {
					t.Errorf("%s: status %d, want %d with matching body on denial", credential.name, got.Code, want)
				}
			}
		})
	}
	if err := app.Repo.UpdateSystem(t.Context(), func(_ context.Context, system *model.System) error { system.SystemConfig.ConfigToken = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"", p1, "synthetic-invalid"} {
		if got := request("GET", "/api/config/p2/surge", token, "", false); got.Code != 200 || strings.Contains(got.Body.String(), p1) {
			t.Errorf("open downloads: %d", got.Code)
		}
	}
	logs, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(accessLog.String(), "/api/") {
		t.Fatal("missing HTTP access log")
	}
	for _, token := range []string{profileMainToken, p1, p2, cleared, rotated} {
		if bytes.Contains(logs, []byte(token)) || bytes.Contains(accessLog.Bytes(), []byte(token)) {
			t.Fatal("request log contains access token")
		}
	}
}

func TestProfileTokenMihomoTemplateQueries(t *testing.T) {
	app := newProductionApp(t)
	mihomoenv.OverrideForTest(t, app.Repo, app.SubStore, app.Provider)
	const scoped = "synthetic-profile-token"
	err := app.Repo.Update(t.Context(), func(_ context.Context, d *model.Document) error {
		d.System.SystemConfig.ConfigToken = "123456"
		d.System.SystemConfig.ProfileTokens.Set("default", scoped)
		var nodes []model.Node
		if err := json.Unmarshal([]byte(`[
			{"id":"pw","name":"pw","type":"trojan","server":"192.0.2.1","port":443,"params":{"password":"synthetic-123456-password"}},
			{"id":"uid","name":"uid","type":"vmess","server":"192.0.2.2","port":443,"params":{"uuid":"12345678-1234-4123-8123-123456789012","cipher":"auto","alterId":0}}
		]`), &nodes); err != nil {
			return err
		}
		d.Shared.Nodes = append(d.Shared.Nodes, nodes...)
		p := d.Profiles[0]
		p.ProxyGroups = append(p.ProxyGroups, model.ProxyGroup{ID: "manual", Name: "Manual", Type: "select", ManualNodes: new([]string{"pw", "uid"})})
		p.Mihomo.CustomConfig = `external-ui-url: https://example.com/ui?token=123456
geox-url:
  geoip: https://example.com/ip?format=data&token=123456
  geosite: https://example.com/domain?token=1234567
`
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, token string }{{"main", "123456"}, {"profile", scoped}} {
		t.Run(tc.name, func(t *testing.T) {
			reply := httptest.NewRecorder()
			app.HTTP.ServeHTTP(reply, httptest.NewRequest("GET", "/api/config/default/mihomo?token="+tc.token, nil))
			if reply.Code != 200 {
				t.Fatalf("download: %d %s", reply.Code, reply.Body.String())
			}
			for _, field := range []string{"synthetic-123456-password", "12345678-1234-4123-8123-123456789012",
				"https://example.com/ui?token=" + tc.token, "https://example.com/ip?format=data&token=" + tc.token, "https://example.com/domain?token=1234567"} {
				if !strings.Contains(reply.Body.String(), field) {
					t.Errorf("generated configuration missing %q", field)
				}
			}
		})
	}
}
