package substore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"configflow/internal/convert"
	"configflow/internal/yamlx"
)

const testSentinelLine = "__cf_sentinel__=http,127.0.0.1,80\n"

type testStepClock struct {
	mu  sync.Mutex
	now float64
}

func (c *testStepClock) Now() time.Time { return time.Unix(int64(c.Monotonic()), 0).UTC() }
func (c *testStepClock) Monotonic() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}
func (c *testStepClock) Sleep(time.Duration) {}
func (c *testStepClock) Advance(seconds float64) {
	c.mu.Lock()
	c.now += seconds
	c.mu.Unlock()
}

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
		// Simulate Sub-Store Surge output: emits SS (__cf_n_0__) and sentinel, omits VLESS (__cf_n_1__).
		if !strings.Contains(yamlBody, "__cf_n_0__") || !strings.Contains(yamlBody, "__cf_n_1__") || !strings.Contains(yamlBody, clientSentinelName) {
			t.Fatalf("unexpected yamlBody:\n%s", yamlBody)
		}
		return "__cf_n_0__=ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password=\"pw\",obfs=tls,udp-relay=true\n" + testSentinelLine, nil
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
		return testSentinelLine, nil
	})
	got3, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", c2)
	if err != nil || got3 != want {
		t.Fatalf("disk cache reload: got %q (err=%v), want %q", got3, err, want)
	}
	if calls2.Load() != 0 {
		t.Fatalf("expected 0 calls after disk cache reload, got %d", calls2.Load())
	}
	if !c2.HasActiveClientRenderTargets() {
		t.Fatal("expected disk cache reload to preserve active targets")
	}

	// Fresh Client with bumped Sub-Store version invalidates old entries and re-renders.
	var calls3 atomic.Int32
	c3 := newTestClientForRender(t, dataDir, "2.20.0", func(_ context.Context, target, yamlBody string) (string, error) {
		calls3.Add(1)
		return "__cf_n_0__=ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password=\"pw\",v220=true\n" + testSentinelLine, nil
	})
	got4, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", c3)
	if err != nil || !strings.Contains(got4, "v220=true") {
		t.Fatalf("version bump re-render: got %q (err=%v)", got4, err)
	}
	if calls3.Load() != 1 {
		t.Fatalf("expected 1 call on version bump, got %d", calls3.Load())
	}
}

func TestClientRenderNodesFallbackOnMalformedAndTruncatedResponses(t *testing.T) {
	dataDir := t.TempDir()
	badResponses := []string{
		"",                                                               // empty without sentinel
		"<html><head><title>502</title></head></html>",                   // HTML error
		"proxies: []",                                                    // Clash YAML
		`{"status":"failed","error":"boom"}`,                             // JSON error
		"unexpected plain text error",                                    // plain text error
		"# error comment only\n// another comment\n",                     // comments without sentinel
		"__cf_n_0__=shadowsocks,1.2.3.4,443,aes-128-gcm,\"pw\"\n",        // truncated cleanly at line boundary (no sentinel!)
		"__cf_n_0__=shadowsocks,1.2.3.4,443,aes-128-gcm,\"pw\"\ngarbage\n" + testSentinelLine,
		"__cf_n_0__=shadowsocks,1.2.3.4,443,aes-128-gcm,\"pw\"\n__cf_n_0__=dup\n" + testSentinelLine,
		"__cf_n_0__=\n" + testSentinelLine,
		testSentinelLine + "__cf_n_0__=shadowsocks,1.2.3.4,443,aes-128-gcm,\"pw\"\n", // line after sentinel
	}
	var calls atomic.Int32
	c := newTestClientForRender(t, dataDir, "2.19.1", func(_ context.Context, target, yamlBody string) (string, error) {
		n := int(calls.Add(1))
		if n <= len(badResponses) {
			return badResponses[n-1], nil
		}
		return "__cf_n_0__=shadowsocks,1.2.3.4,443,aes-128-gcm,\"pw\",udp=true\n" + testSentinelLine, nil
	})
	c.renderFailCooldown = 0 // test immediate retry for every malformed response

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
	if c.HasActiveClientRenderTargets() {
		t.Fatal("failed renders must not record active prewarm targets")
	}

	// Next call retries Sub-Store with valid sentinel and succeeds.
	got2, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "loon", c)
	if err != nil {
		t.Fatal(err)
	}
	wantSubStore := `Node A = shadowsocks,1.2.3.4,443,aes-128-gcm,"pw",udp=true`
	if got2 != wantSubStore {
		t.Fatalf("Sub-Store recovery:\n got: %q\nwant: %q", got2, wantSubStore)
	}
	if !c.HasActiveClientRenderTargets() {
		t.Fatal("expected active target recorded after successful render")
	}
}

func TestClientRenderNodesControlCharBypassAndLargeIntegerPrecision(t *testing.T) {
	dataDir := t.TempDir()
	var seenBodies []string
	c := newTestClientForRender(t, dataDir, "2.19.1", func(_ context.Context, target, yamlBody string) (string, error) {
		seenBodies = append(seenBodies, yamlBody)
		return "__cf_n_0__=ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password=\"9007199254740992\"\n" +
			"__cf_n_1__=ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password=\"9007199254740993\"\n" + testSentinelLine, nil
	})

	proxies := parseYAMLProxiesForTest(t, `proxies:
  - name: "BigInt A"
    type: ss
    server: 1.2.3.4
    port: 443
    cipher: aes-128-gcm
    password: 9007199254740992
  - name: "BigInt B"
    type: ss
    server: 1.2.3.4
    port: 443
    cipher: aes-128-gcm
    password: 9007199254740993
  - name: "Dirty"
    type: ss
    server: 1.2.3.4
    port: 443
    cipher: aes-128-gcm
    password: "pw\ninjected"
`)

	got, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", c)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(got, "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d:\n%s", len(lines), got)
	}
	if !strings.Contains(lines[0], "9007199254740992") || !strings.Contains(lines[1], "9007199254740993") {
		t.Fatalf("large integers collided or lost precision:\n%s", got)
	}
	// Dirty node must bypass Sub-Store and be safely sanitized by Go SurgeNode.
	if lines[2] != "Dirty = ss, 1.2.3.4, 443, encrypt-method=aes-128-gcm, password=pw injected" {
		t.Fatalf("dirty node fallback mismatch: %q", lines[2])
	}
	if len(seenBodies) != 1 || strings.Contains(seenBodies[0], "injected") {
		t.Fatalf("dirty node should not have been sent to Sub-Store:\n%v", seenBodies)
	}
}

func TestClientRenderNodesFailureCooldownAndMidFlightCancellation(t *testing.T) {
	dataDir := t.TempDir()
	proxies := parseYAMLProxiesForTest(t, `proxies:
  - name: "Node A"
    type: ss
    server: 1.2.3.4
    port: 443
    cipher: aes-128-gcm
    password: pw
`)

	// Part 1: Mid-flight caller cancellation must NOT trigger global failure cooldown.
	var cancelCalls atomic.Int32
	cCancel := newTestClientForRender(t, t.TempDir(), "2.19.1", func(ctx context.Context, target, yamlBody string) (string, error) {
		if cancelCalls.Add(1) == 1 {
			<-ctx.Done()
			return "", ctx.Err()
		}
		return "__cf_n_0__=ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password=\"pw\",healthy=true\n" + testSentinelLine, nil
	})
	reqCtx, cancelReq := context.WithCancel(context.Background())
	go func() {
		time.Sleep(15 * time.Millisecond)
		cancelReq()
	}()
	if _, err := convert.ClientProxyTextWithRenderer(reqCtx, proxies, ProxyNodes, "surge", cCancel); err != nil {
		t.Fatal(err)
	}
	// Immediate next request with healthy ctx must NOT be suppressed by cooldown.
	gotHealthy, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", cCancel)
	if err != nil || !strings.Contains(gotHealthy, "healthy=true") {
		t.Fatalf("caller cancel triggered global cooldown! got %q (err=%v)", gotHealthy, err)
	}

	// Part 2: Genuine Sub-Store outage triggers cooldown and stops concurrent stampede.
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	c := newTestClientForRender(t, dataDir, "2.19.1", func(_ context.Context, target, yamlBody string) (string, error) {
		if calls.Add(1) == 1 {
			started <- struct{}{}
			<-release
		}
		return "", errors.New("sub-store unavailable")
	})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", c)
	}()
	<-started

	// Pre-canceled caller must not block behind renderSem.
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan string, 1)
	go func() {
		out, _ := convert.ClientProxyTextWithRenderer(canceledCtx, proxies, ProxyNodes, "surge", c)
		done <- out
	}()
	select {
	case out := <-done:
		if !strings.Contains(out, "Node A = ss,") {
			t.Fatalf("expected Go fallback on canceled ctx, got %q", out)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled caller blocked on renderSem")
	}

	var waiters sync.WaitGroup
	for range 4 {
		waiters.Add(1)
		go func() {
			defer waiters.Done()
			out, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", c)
			if err != nil || !strings.Contains(out, "Node A = ss,") {
				t.Errorf("expected Go fallback, got %q (err=%v)", out, err)
			}
		}()
	}
	close(release)
	wg.Wait()
	waiters.Wait()

	if gotCalls := calls.Load(); gotCalls != 1 {
		t.Fatalf("expected failure cooldown to prevent stampede (1 call), got %d", gotCalls)
	}
}

func TestClientRenderNodesChunkingAndLRUEviction(t *testing.T) {
	dataDir := t.TempDir()
	var batchCalls atomic.Int32
	c := newTestClientForRender(t, dataDir, "2.19.1", func(_ context.Context, target, yamlBody string) (string, error) {
		batchCalls.Add(1)
		var lines []string
		for i := 0; i < 10; i++ {
			placeholder := fmt.Sprintf("__cf_n_%d__", i)
			if strings.Contains(yamlBody, placeholder) {
				lines = append(lines, fmt.Sprintf("%s=ss,1.2.3.%d,443,encrypt-method=aes-128-gcm,password=\"pw\"", placeholder, i))
			}
		}
		return strings.Join(lines, "\n") + "\n" + testSentinelLine, nil
	})
	c.renderBatchSize = 2
	c.renderLimit = 3

	proxies := parseYAMLProxiesForTest(t, `proxies:
  - {name: N0, type: ss, server: 1.2.3.0, port: 443, cipher: aes-128-gcm, password: pw}
  - {name: N1, type: ss, server: 1.2.3.1, port: 443, cipher: aes-128-gcm, password: pw}
  - {name: N2, type: ss, server: 1.2.3.2, port: 443, cipher: aes-128-gcm, password: pw}
  - {name: N3, type: ss, server: 1.2.3.3, port: 443, cipher: aes-128-gcm, password: pw}
  - {name: N4, type: ss, server: 1.2.3.4, port: 443, cipher: aes-128-gcm, password: pw}
`)

	got, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "surge", c)
	if err != nil {
		t.Fatal(err)
	}
	if len(strings.Split(got, "\n")) != 5 {
		t.Fatalf("expected 5 lines across chunks, got:\n%s", got)
	}
	if batchCalls.Load() != 3 {
		t.Fatalf("expected 3 chunked calls (2+2+1), got %d", batchCalls.Load())
	}
	c.renderMu.Lock()
	size := c.renderCache.len()
	c.renderMu.Unlock()
	if size != 3 {
		t.Fatalf("expected LRU cache capped at 3, got %d", size)
	}
}

func TestClientRenderNodesPrewarmRespectsActiveTargets(t *testing.T) {
	dataDir := t.TempDir()
	var renderedTargets []string
	c := newTestClientForRender(t, dataDir, "2.19.1", func(_ context.Context, target, yamlBody string) (string, error) {
		renderedTargets = append(renderedTargets, target)
		if target == "Surge" {
			return "__cf_n_0__=ss,1.2.3.4,443,encrypt-method=aes-128-gcm,password=\"pw\"\n" + testSentinelLine, nil
		}
		return "__cf_n_0__=shadowsocks,1.2.3.4,443,aes-128-gcm,\"pw\"\n" + testSentinelLine, nil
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

func TestClientRenderNodesHTTPBatchAndExternalVersionTTL(t *testing.T) {
	var created, deleted, downloaded atomic.Int32
	var verMu sync.Mutex
	extVersion := "2.19.1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verMu.Lock()
		v := extVersion
		verMu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/utils/env":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"success","data":{"version":"` + v + `"}}`))
		case r.Method == "POST" && r.URL.Path == "/api/subs":
			var body struct {
				Name    string `json:"name"`
				Source  string `json:"source"`
				Content string `json:"content"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Source != "local" || !strings.Contains(body.Content, "__cf_n_0__") || !strings.Contains(body.Content, clientSentinelName) {
				w.WriteHeader(400)
				return
			}
			created.Add(1)
			w.WriteHeader(201)
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/download/") && strings.HasSuffix(r.URL.Path, "/Loon"):
			downloaded.Add(1)
			_, _ = w.Write([]byte("__cf_n_0__=vless,1.2.3.4,443,\"uuid\",transport=tcp,over-tls=true,udp=true,ver=" + v + "\n" + testSentinelLine))
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/sub/"):
			deleted.Add(1)
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	clk := &testStepClock{now: 1000}
	newExtClient := func() *Client {
		env := &Env{
			LookupEnv: func(k string) (string, bool) {
				if k == "SUB_STORE_URL" {
					return srv.URL, true
				}
				return "", false
			},
			DataDir:   func() string { return dataDir },
			HTTP:      RequestsClient{},
			Clock:     clk,
			RandomHex: func() string { return "a1b2c3d4" },
		}
		rt := NewRuntime(env, filepath.Join(dataDir, "sub-store", "runtime"), 60)
		return NewClient(env, rt)
	}

	proxies := parseYAMLProxiesForTest(t, `proxies:
  - name: "VLESS Reality"
    type: vless
    server: 1.2.3.4
    port: 443
    uuid: uuid
    tls: true
`)

	c1 := newExtClient()
	got, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "loon", c1)
	if err != nil {
		t.Fatal(err)
	}
	want := `VLESS Reality = vless,1.2.3.4,443,"uuid",transport=tcp,over-tls=true,udp=true,ver=2.19.1`
	if got != want {
		t.Fatalf("HTTP batch render:\n got: %q\nwant: %q", got, want)
	}
	if created.Load() != 1 || downloaded.Load() != 1 || deleted.Load() != 1 {
		t.Fatalf("expected 1 create/download/delete, got %d/%d/%d", created.Load(), downloaded.Load(), deleted.Load())
	}

	// Fresh external Client with SAME running version must reuse disk cache with 0 downloads!
	cRestart := newExtClient()
	gotRestart, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "loon", cRestart)
	if err != nil || gotRestart != want {
		t.Fatalf("external restart disk reuse: got %q (err=%v), want %q", gotRestart, err, want)
	}
	if downloaded.Load() != 1 {
		t.Fatalf("expected disk cache hit on external restart (still 1 download), got %d", downloaded.Load())
	}

	// Same Client after 5-minute TTL expires while ALL nodes are cached: must detect
	// external Sub-Store upgrade to 2.20.0 and re-render!
	verMu.Lock()
	extVersion = "2.20.0"
	verMu.Unlock()
	clk.Advance(clientRenderExtVersionTTL + 1)

	gotUpgraded, err := convert.ClientProxyTextWithRenderer(context.Background(), proxies, ProxyNodes, "loon", cRestart)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotUpgraded, "ver=2.20.0") || downloaded.Load() != 2 {
		t.Fatalf("expected TTL expiry on hit path to detect external upgrade, got %q (downloads=%d)", gotUpgraded, downloaded.Load())
	}
}
