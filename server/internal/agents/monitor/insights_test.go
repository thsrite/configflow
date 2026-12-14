package monitor

import (
	"strings"
	"testing"
)

func TestReadInsights(t *testing.T) {
	m := clientsManager(t)
	setAgentField(m.agent("oxi"), "version", InsightsAgentVersion)
	params := func(view string) [][2]string {
		return args("recorder", "records", "since_ms", "1000", "until_ms", "2999", "view", view)
	}
	base := func() map[string]any {
		return map[string]any{"ok": true, "recorder": "records", "sample_size": 3, "sample_limit": 10000,
			"sample_truncated": false, "sample_since_ms": 1010, "sample_until_ms": 1030, "secret": "private"}
	}
	t.Run("matcher repeated on same query", func(t *testing.T) {
		body := base()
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
			body := base()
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
