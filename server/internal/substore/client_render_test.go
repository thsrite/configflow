package substore

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"configflow/internal/convert"
	"configflow/internal/yamlx"
)

func parseYAMLProxiesForTest(t *testing.T, raw string) []*yamlx.Node {
	t.Helper()
	proxies, err := ParseProxyNodes(raw)
	if err != nil {
		t.Fatalf("ParseProxyNodes: %v", err)
	}
	return proxies
}

func newTestClientForRender(t *testing.T, dataDir, version string, fn func(ctx context.Context, target, yamlBody string) (string, error)) *Client {
	t.Helper()
	builtinDir := t.TempDir()
	if version != "" {
		if err := os.WriteFile(filepath.Join(builtinDir, SubStoreAsset), []byte("// stub"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(builtinDir, "VERSION"), []byte(version+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := &Env{
		LookupEnv: func(k string) (string, bool) {
			if k == "SUB_STORE_BUILTIN_DIR" {
				return builtinDir, true
			}
			return "", false
		},
		DataDir:   func() string { return dataDir },
		HTTP:      RequestsClient{},
		Clock:     SystemClock,
		RandomHex: func() string { return "deadbeef" },
	}
	c := NewClient(env, nil)
	c.renderBatchFn = fn
	return c
}

func TestClientRenderNodesCachesAcrossRenamesAndUnsupported(t *testing.T) {
	dataDir := t.TempDir()
	var calls atomic.Int32
	c := newTestClientForRender(t, dataDir, "2.19.1", func(_ context.Context, target, yamlBody string) (string, error) {
		calls.Add(1)
		if target != "Surge" {
			t.Fatalf("unexpected target %q", target)
		}
		// Simulate Sub-Store Surge output: emits SS (__cf_n_0__), omits VLESS (__cf_n_1__).
		if !strings.Contains(yamlBody, "__cf_n_0__") || !strings.Contains(yamlBody, "__cf_n_1__") {
			t.Fatalf("unexpected yamlBody:\n%s", yamlBody)
		}
		return "__cf_n_0__=ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password=\"pw\",obfs=tls,udp-relay=true\n", nil
	})

	proxies := parseYAMLProxiesForTest(t, `proxies:
  - name: "HK 01"
    type: ss
    server: 1.2.3.4
    port: 443
    cipher: aes-128-gcm
    password: pw
    udp: true
    plugin: obfs
    plugin-opts:
      mode: tls
  - name: "VLESS 01"
    type: vless
    server: 5.6.7.8
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
`)

	got, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", c)
	if err != nil {
		t.Fatal(err)
	}
	want := `HK 01 = ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password="pw",obfs=tls,udp-relay=true`
	if got != want {
		t.Fatalf("first render:\n got: %q\nwant: %q", got, want)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 batch call, got %d", calls.Load())
	}

	// Rename the SS node (e.g. deduplication) & reorder YAML keys: must hit cache
	// with ZERO Sub-Store calls, and VLESS must stay cached as omitted (not Go fallback).
	renamed := parseYAMLProxiesForTest(t, `proxies:
  - port: 443
    server: 1.2.3.4
    type: ss
    name: "HK=01, Dup\nInjected"
    password: pw
    cipher: aes-128-gcm
    udp: true
    plugin: obfs
    plugin-opts:
      mode: tls
  - name: "VLESS 01 Renamed"
    type: vless
    server: 5.6.7.8
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
`)
	got2, err := convert.ClientProxyTextWithRenderer(context.Background(), renamed, ProxyNodes, "surge", c)
	if err != nil {
		t.Fatal(err)
	}
	want2 := `HK 01  Dup Injected = ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password="pw",obfs=tls,udp-relay=true`
	if got2 != want2 {
		t.Fatalf("cached renamed render:\n got: %q\nwant: %q", got2, want2)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected cache hit (still 1 call), got %d", calls.Load())
	}

	// Fresh Client with same dataDir + version reloads persistent disk cache with 0 calls.
	var calls2 atomic.Int32
	c2 := newTestClientForRender(t, dataDir, "2.19.1", func(_ context.Context, target, yamlBody string) (string, error) {
		calls2.Add(1)
		return "", nil
	})
	got3, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", c2)
	if err != nil || got3 != want {
		t.Fatalf("disk cache reload: got %q (err=%v), want %q", got3, err, want)
	}
	if calls2.Load() != 0 {
		t.Fatalf("expected 0 calls after disk cache reload, got %d", calls2.Load())
	}

	// Fresh Client with bumped Sub-Store version invalidates old entries and re-renders.
	var calls3 atomic.Int32
	c3 := newTestClientForRender(t, dataDir, "2.20.0", func(_ context.Context, target, yamlBody string) (string, error) {
		calls3.Add(1)
		return "__cf_n_0__=ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password=\"pw\",v220=true\n", nil
	})
	got4, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", c3)
	if err != nil || !strings.Contains(got4, "v220=true") {
		t.Fatalf("version bump re-render: got %q (err=%v)", got4, err)
	}
	if calls3.Load() != 1 {
		t.Fatalf("expected 1 call on version bump, got %d", calls3.Load())
	}
}

func TestClientRenderNodesFallbackOnErrorAndHTML(t *testing.T) {
	dataDir := t.TempDir()
	badResponses := []string{
		"<html><head><title>502</title></head></html>",
		"proxies: []",
		`{"status":"failed","error":"boom"}`,
		"unexpected plain text error",
	}
	var calls atomic.Int32
	c := newTestClientForRender(t, dataDir, "2.19.1", func(_ context.Context, target, yamlBody string) (string, error) {
		n := int(calls.Add(1))
		if n <= len(badResponses) {
			return badResponses[n-1], nil
		}
		return "__cf_n_0__=shadowsocks,1.2.3.4,443,aes-128-gcm,\"pw\",udp=true\n", nil
	})

	proxies := parseYAMLProxiesForTest(t, `proxies:
  - name: "Node A"
    type: ss
    server: 1.2.3.4
    port: 443
    cipher: aes-128-gcm
    password: pw
    udp: true
`)

	wantGo := `Node A = Shadowsocks,1.2.3.4,443,aes-128-gcm,"pw",fast-open=false,udp=true`
	for i := range badResponses {
		got, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "loon", c)
		if err != nil {
			t.Fatal(err)
		}
		if got != wantGo {
			t.Fatalf("Go fallback case %d:\n got: %q\nwant: %q", i, got, wantGo)
		}
	}

	// Next call retries Sub-Store and succeeds.
	got2, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "loon", c)
	if err != nil {
		t.Fatal(err)
	}
	wantSubStore := `Node A = shadowsocks,1.2.3.4,443,aes-128-gcm,"pw",udp=true`
	if got2 != wantSubStore {
		t.Fatalf("Sub-Store recovery:\n got: %q\nwant: %q", got2, wantSubStore)
	}
}

func TestClientRenderNodesPrewarmRespectsActiveTargets(t *testing.T) {
	dataDir := t.TempDir()
	var renderedTargets []string
	c := newTestClientForRender(t, dataDir, "2.19.1", func(_ context.Context, target, yamlBody string) (string, error) {
		renderedTargets = append(renderedTargets, target)
		if target == "Surge" {
			return "__cf_n_0__=ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password=\"pw\"\n", nil
		}
		return "__cf_n_0__=shadowsocks,1.2.3.4,443,aes-128-gcm,\"pw\"\n", nil
	})

	proxies := parseYAMLProxiesForTest(t, `proxies:
  - name: "Node 1"
    type: ss
    server: 1.2.3.4
    port: 443
    cipher: aes-128-gcm
    password: pw
`)

	// Pure Mihomo instance (no Surge/Loon requested yet): PrewarmClientNodes is a no-op.
	c.PrewarmClientNodes(context.Background(), proxies)
	if len(renderedTargets) != 0 {
		t.Fatalf("expected no prewarm before any client target used, got %v", renderedTargets)
	}

	// Serve one Surge request -> records "Surge" in active targets.
	if _, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", c); err != nil {
		t.Fatal(err)
	}
	if len(renderedTargets) != 1 || renderedTargets[0] != "Surge" {
		t.Fatalf("unexpected targets after surge request: %v", renderedTargets)
	}

	// New node arrives on refresh -> PrewarmClientNodes warms ONLY "Surge" (not unused "Loon").
	proxies2 := parseYAMLProxiesForTest(t, `proxies:
  - name: "Node 2"
    type: ss
    server: 9.9.9.9
    port: 443
    cipher: aes-128-gcm
    password: pw
`)
	c.PrewarmClientNodes(context.Background(), proxies2)
	if len(renderedTargets) != 2 || renderedTargets[1] != "Surge" {
		t.Fatalf("expected prewarm for Surge only, got %v", renderedTargets)
	}
}

func TestClientRenderNodesHTTPBatchRoundTrip(t *testing.T) {
	var created, deleted, downloaded atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/subs":
			var body struct {
				Name    string `json:"name"`
				Source  string `json:"source"`
				Content string `json:"content"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Source != "local" || !strings.Contains(body.Content, "__cf_n_0__") {
				w.WriteHeader(400)
				return
			}
			created.Add(1)
			w.WriteHeader(201)
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/download/") && strings.HasSuffix(r.URL.Path, "/Loon"):
			downloaded.Add(1)
			_, _ = w.Write([]byte("__cf_n_0__=vless,1.2.3.4,443,\"uuid\",transport=tcp,over-tls=true,udp=true\n"))
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/sub/"):
			deleted.Add(1)
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	env := &Env{
		LookupEnv: func(k string) (string, bool) {
			if k == "SUB_STORE_URL" {
				return srv.URL, true
			}
			return "", false
		},
		DataDir:   func() string { return dataDir },
		HTTP:      RequestsClient{},
		Clock:     SystemClock,
		RandomHex: func() string { return "a1b2c3d4" },
	}
	rt := NewRuntime(env, filepath.Join(dataDir, "sub-store", "runtime"), 60)
	c := NewClient(env, rt)

	proxies := parseYAMLProxiesForTest(t, `proxies:
  - name: "VLESS Reality"
    type: vless
    server: 1.2.3.4
    port: 443
    uuid: uuid
    tls: true
`)
	got, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "loon", c)
	if err != nil {
		t.Fatal(err)
	}
	want := `VLESS Reality = vless,1.2.3.4,443,"uuid",transport=tcp,over-tls=true,udp=true`
	if got != want {
		t.Fatalf("HTTP batch render:\n got: %q\nwant: %q", got, want)
	}
	if created.Load() != 1 || downloaded.Load() != 1 || deleted.Load() != 1 {
		t.Fatalf("expected 1 create/download/delete, got %d/%d/%d", created.Load(), downloaded.Load(), deleted.Load())
	}
}
