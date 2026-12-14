package monitor

import (
	"fmt"
	"strings"
	"testing"
)

func TestReadInsights(t *testing.T) {
	m := clientsManager(t)
	setAgentField(m.agent("oxi"), "version", InsightsAgentVersion)
	params := func(view string) [][2]string {
		return args("recorder", "records", "since_ms", "1000", "until_ms", "2999", "view", view)
	}
	t.Run("matcher repeated on same query", func(t *testing.T) {
		body := insightSample()
		body["stats"] = []any{map[string]any{"kind": "matcher", "tag": "ads", "checked": 4, "matched": 3, "query_total": 2, "extra": "private"}}
		c := install(m, jsonResponse(body, 200))
		result, err := ReadInsights(ctx, m, "oxi", params("matchers"))
		if err != nil || result.Stats == nil || (*result.Stats)[0].QueryTotal != 2 || strings.Contains(string(mustMarshal(t, result)), "private") {
			t.Fatalf("%+v: %v", result, err)
		}
		if !strings.HasSuffix(c.calls[0].url, "/api/oxidns/insights") || !strings.HasSuffix(c.calls[0].rawQ, "&view=matchers") {
			t.Fatal("wrong endpoint")
		}
	})
	for _, tc := range []struct {
		name  string
		key   string
		value any
	}{
		{"valid", "total", 3}, {"overlap", "error_count", 3}, {"bad bucket", "bucket_ms", 1010},
		{"missing count", "servfail_count", nil}, {"wrong sum", "total", 4}, {"bad average", "avg_ms", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := insightSample()
			point := map[string]any{"bucket_ms": 1000, "total": 3, "error_count": 1, "servfail_count": 1, "no_response_count": 1, "partial": false, "avg_ms": 1.5, "p95_ms": 2}
			point[tc.key] = tc.value
			body["bucket_ms"], body["points"] = 1000, []any{point}
			install(m, jsonResponse(body, 200))
			result, err := ReadInsights(ctx, m, "oxi", params("timeline"))
			if (err == nil) != (tc.name == "valid") {
				t.Fatalf("%+v: %v", result, err)
			}
		})
	}
	for _, input := range [][][2]string{nil, params("unknown"), args("recorder", "records", "since_ms", "0", "until_ms", "86400001", "view", "matchers")} {
		if _, err := ReadInsights(ctx, nil, "oxi", input); err == nil {
			t.Fatalf("accepted %v", input)
		}
	}
}

func extendedParams(view string) [][2]string {
	return args("recorder", "records", "since_ms", "0", "until_ms", "86400000", "view", view)
}

func insightSample() map[string]any {
	return map[string]any{"ok": true, "recorder": "records", "sample_size": 3, "sample_limit": 10000,
		"sample_truncated": false, "sample_since_ms": 1010, "sample_until_ms": 1030, "extra": "private"}
}

func TestExtendedInsightsVersionsAndBounds(t *testing.T) {
	m := clientsManager(t)
	setAgentField(m.agent("oxi"), "version", InsightsAgentVersion)
	c := install(m, jsonResponse(map[string]any{"ok": true}, 200))
	for _, view := range []string{"qtype", "rcode", "top_clients", "top_qnames", "latency"} {
		_, err := ReadInsights(ctx, m, "oxi", extendedParams(view))
		e := wantMonitorError(t, err, "UPGRADE_REQUIRED", 409)
		if !strings.Contains(e.Message, ExtendedInsightsAgentVersion) || len(c.calls) != 0 {
			t.Fatal(e, c.calls)
		}
	}
	for _, input := range [][][2]string{
		append(extendedParams("top_clients"), [2]string{"limit", "10"}),
		append(extendedParams("latency"), [2]string{"slow_limit", "300"}),
		args("recorder", "records", "since_ms", "0", "until_ms", "86400001", "view", "rcode"),
		args("recorder", "records", "since_ms", "1", "until_ms", "1", "view", "qtype"),
	} {
		_, err := ReadInsights(ctx, nil, "oxi", input)
		wantMonitorError(t, err, "INVALID_QUERY", 400)
	}
}

func TestExtendedInsightsRows(t *testing.T) {
	m := clientsManager(t)
	setAgentField(m.agent("oxi"), "version", ExtendedInsightsAgentVersion)
	for _, tc := range []struct {
		name, view, key string
		count           int
		valid           bool
	}{
		{"IP", "top_clients", "2001:db8::1", 3, true},
		{"IP malformed", "top_clients", "abc", 3, false},
		{"incomplete clients", "top_clients", "127.0.0.1", 2, false},
		{"multiple questions", "top_qnames", "foo.test.", 4, true},
		{"question count", "top_qnames", "foo.test.", 65535*3 + 1, false},
		{"unknown type", "qtype", "TYPE65001", 4, true},
		{"bad qtype", "qtype", "invalid?", 2, false},
		{"display text", "rcode", "Non-Existent Domain", 3, true},
		{"error", "rcode", "_ERROR", 3, true},
		{"no response", "rcode", "_NO_RESPONSE", 3, true},
		{"unknown", "rcode", "_UNKNOWN", 3, true},
		{"unsupported bucket", "rcode", "_OTHER", 3, false},
		{"incomplete distribution", "rcode", "No Error", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := insightSample()
			body["rows"] = []any{map[string]any{"key": tc.key, "count": tc.count, "share": 777, "extra": "private"}}
			c := install(m, jsonResponse(body, 200))
			got, err := ReadInsights(ctx, m, "oxi", extendedParams(tc.view))
			if !tc.valid {
				wantMonitorError(t, err, "INVALID_RESPONSE", 502)
				return
			}
			if err != nil || got.Rows == nil || (*got.Rows)[0].Key != tc.key || c.calls[0].query.Get("view") != tc.view {
				t.Fatalf("%+v: %v", got, err)
			}
			raw := string(mustMarshal(t, got))
			if strings.Contains(raw, "private") || strings.Contains(raw, "777") || !strings.Contains(raw, `"share":`) {
				t.Fatal(raw)
			}
		})
	}
}

func TestInsightsClientLimit(t *testing.T) {
	m := clientsManager(t)
	setAgentField(m.agent("oxi"), "version", ExtendedInsightsAgentVersion)
	rows := make([]any, 101)
	for i := range rows {
		rows[i] = map[string]any{"key": fmt.Sprintf("192.0.2.%d", i+1), "count": 3}
	}
	body := insightSample()
	body["sample_size"], body["sample_truncated"] = ClientSampleLimit, true
	for _, n := range []int{100, 101} {
		body["rows"] = rows[:n]
		install(m, jsonResponse(body, 200))
		got, err := ReadInsights(ctx, m, "oxi", extendedParams("top_clients"))
		if n > 100 {
			wantMonitorError(t, err, "INVALID_RESPONSE", 502)
		} else if err != nil || !got.SampleTruncated || len(*got.Rows) != 100 {
			t.Fatalf("%+v: %v", got, err)
		}
	}
}

func TestLatencyInsights(t *testing.T) {
	m := clientsManager(t)
	setAgentField(m.agent("oxi"), "version", ExtendedInsightsAgentVersion)
	for _, tc := range []struct {
		name, key string
		value     any
	}{
		{"valid", "p50_ms", 3}, {"missing", "p99_ms", nil}, {"unordered", "p50_ms", 10}, {"negative", "avg_ms", -1},
		{"max below average", "avg_ms", 10}, {"invalid histogram", "histogram", []any{}}, {"bad total", "sample_size", 2},
		{"malformed slow row", "slow_top", []any{map[string]any{"qname": "foo.test.", "count": 1, "avg_ms": 1, "max_ms": 11}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := insightSample()
			body["avg_ms"], body["p50_ms"], body["p95_ms"], body["p99_ms"], body["max_ms"] = 4, 3, 9, 9, 9
			histogram := []any{map[string]any{"lt_ms": 10, "count": 3, "extra": "private"}}
			for _, bound := range []any{20, 50, 100, 300, 1000, nil} {
				histogram = append(histogram, map[string]any{"lt_ms": bound, "count": 0})
			}
			body["histogram"] = histogram
			body["slow_top"] = []any{map[string]any{"qname": "foo.test.", "count": 3, "avg_ms": 4, "max_ms": 9, "extra": "private"}}
			body[tc.key] = tc.value
			install(m, jsonResponse(body, 200))
			got, err := ReadInsights(ctx, m, "oxi", extendedParams("latency"))
			if tc.name != "valid" {
				wantMonitorError(t, err, "INVALID_RESPONSE", 502)
				return
			}
			if err != nil || len(got.Histogram) != 7 || got.Histogram[6].LtMS != nil || got.SlowTop[0].Qname != "foo.test." {
				t.Fatalf("%+v: %v", got, err)
			}
			raw := string(mustMarshal(t, got))
			if strings.Contains(raw, "private") || !strings.Contains(raw, `"p95_ms":9`) || !strings.Contains(raw, `"lt_ms":null`) {
				t.Fatal(raw)
			}
		})
	}
}
