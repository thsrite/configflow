package routes

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOxInsights(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/api/plugins/log/stats/timeseries?bucket=auto&buckets=64&since_ms=0&until_ms=86400000":
			fmt.Fprint(w, `{"ok":true,"bucket_ms":1800000,"sample_size":0,"sample_limit":10000,"sample_truncated":false,"points":[]}`)
		case "/api/plugins/log/stats/plugins?kind=matcher&since_ms=0&until_ms=86400000":
			fmt.Fprint(w, `{"ok":true,"query_total":3,"sample_limit":10000,"sample_truncated":false,"sample_since_ms":1,"sample_until_ms":2,"token":"private","stats":[{"kind":"matcher","tag":"a","checked":4,"matched":1,"query_total":2,"extra":"private"}]}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(400)
		}
	}))
	defer core.Close()
	cfg := oxMonitorTestConfig(t, core.URL, "- {tag: log, type: query_recorder}\n")
	const base = "/api/oxidns/insights?recorder=log&since_ms=0&"
	for _, query := range []string{"view=timeline", "view=timeline&until_ms=0", "until_ms=86400001&view=timeline", "until_ms=10&view=other", "until_ms=10&view=matchers&kind=all", "until_ms=10&view=timeline&view=timeline"} {
		oxMonitorTestError(t, oxMonitorTestRequest(cfg, "GET", base+query), 400, "INVALID_QUERY")
	}
	for _, view := range []string{"timeline", "matchers"} {
		res := oxMonitorTestRequest(cfg, "GET", base+"until_ms=86400000&view="+view)
		if res.Code != 200 || !strings.Contains(res.Body.String(), `"recorder":"log"`) || strings.Contains(res.Body.String(), "private") || view == "matchers" && !strings.Contains(res.Body.String(), `"sample_size":3`) {
			t.Fatalf("bad %s response: %s", view, res.Body)
		}
	}
}

func TestOxRecorderDistributions(t *testing.T) {
	const path = "/api/oxidns/insights?recorder=log&since_ms=1&until_ms=5000&view="
	const sample = `{"ok":true,"sample_size":3,"sample_limit":10000,"sample_since_ms":2,"sample_until_ms":3,"sample_truncated":false,"extra":"private",`
	const clients = `"rows":[{"key":"127.0.0.1","count":2,"share":0.5,"extra":"private"}]}`
	const domains = `"rows":[{"key":"foo.test.","count":4,"extra":"private"}]}`
	const latency = `"avg_ms":4,"p50_ms":3,"p95_ms":9,"p99_ms":9,"max_ms":9,
		"histogram":[{"lt_ms":10,"count":3,"extra":"private"},{"lt_ms":20,"count":0},{"lt_ms":50,"count":0},{"lt_ms":100,"count":0},{"lt_ms":300,"count":0},{"lt_ms":1000,"count":0},{"lt_ms":null,"count":0}],
		"slow_top":[{"qname":"foo.test.","count":3,"avg_ms":4,"max_ms":9,"extra":"private"}]}`
	for _, tc := range []struct {
		name, view, params, body, want string
	}{
		{"clients bounded", "top_clients", "limit=100&since_ms=1&until_ms=5000", sample + clients, `"share":0.666`},
		{"domain questions", "top_qnames", "limit=100&since_ms=1&until_ms=5000", sample + domains, `"share":1.333`},
		{"qtype", "qtype", "since_ms=1&until_ms=5000", sample + `"rows":[{"key":"AAAA","count":3}]}`, `"key":"AAAA"`},
		{"rcode", "rcode", "since_ms=1&until_ms=5000", sample + `"rows":[{"key":"_ERROR","count":3}]}`, `"key":"_ERROR"`},
		{"latency", "latency", "since_ms=1&slow_limit=100&until_ms=5000", sample + latency, `"qname":"foo.test."`},
		{"missing stats route", "qtype", "since_ms=1&until_ms=5000", "", "INSIGHTS_UNAVAILABLE"},
		{"old core", "qtype", "since_ms=1&until_ms=5000", `{"ok":true,"sample_size":0,"rows":[]}`, "INSIGHTS_UNAVAILABLE"},
		{"invalid sample", "qtype", "since_ms=1&until_ms=5000", strings.Replace(sample+domains, "false", "true", 1), "INVALID_RESPONSE"},
		{"nested latency", "latency", "since_ms=1&slow_limit=100&until_ms=5000", strings.Replace(sample+latency, `"foo.test."`, `{"extra":"private"}`, 1), "INVALID_RESPONSE"},
		{"scalar leakage", "latency", "since_ms=1&slow_limit=100&until_ms=5000", strings.Replace(sample+latency, `"p95_ms":9`, `"p95_ms":"private"`, 1), "INVALID_RESPONSE"},
		{"error document", "rcode", "since_ms=1&until_ms=5000", `{"ok":false,"detail":"private"}`, "INVALID_RESPONSE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RequestURI() != "/api/plugins/log/stats/"+tc.view+"?"+tc.params {
					t.Errorf("wrong core request %s", r.URL)
				}
				if tc.body == "" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprint(w, tc.body)
			}))
			defer core.Close()
			cfg := oxMonitorTestConfig(t, core.URL, "- {tag: log, type: query_recorder}\n")
			res := oxMonitorTestRequest(cfg, "GET", path+tc.view)
			if strings.Contains(res.Body.String(), "private") {
				t.Fatal("exposed extra fields")
			}
			switch tc.want {
			case "INVALID_RESPONSE":
				oxMonitorTestError(t, res, 502, tc.want)
			case "INSIGHTS_UNAVAILABLE":
				oxMonitorTestError(t, res, 409, tc.want)
			default:
				if res.Code != 200 || !strings.Contains(res.Body.String(), tc.want) {
					t.Fatalf("bad response: %s", res.Body)
				}
			}
		})
	}
	for _, view := range []string{"latency&slow_limit=200", "top_qnames&limit=10", "qtype&view=rcode", "../records", "timeseries", "plugins"} {
		if _, _, _, err := oxMonitorParseInsights(strings.Split(path, "?")[1] + view); err == nil {
			t.Fatalf("accepted %s", view)
		}
	}
}
