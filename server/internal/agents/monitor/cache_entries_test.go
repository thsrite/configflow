package monitor

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCacheEntryBridge(t *testing.T) {
	m, client := cacheManager(t, map[string][]any{"dns": {"version", InsightsAgentVersion}})
	client.add(
		rawResponse(200, `{"ok":true,"entries":[{"id":"a-1","domain":"example.test","record_type":"A","rcode":"NOERROR","remaining_ttl":12,"stale":false,"answers_json":[{"rr_type":"A","payload_text":"192.0.2.1","secret":"secret"}]}],"next_cursor":"1","total_entries":2,"secret":"secret"}`),
		rawResponse(200, `{"ok":true,"deleted_entries":0,"secret":"secret"}`),
	)
	for i, tc := range []struct{ body, suffix, expect string }{
		{`{"tag":"probe","filter":{"qname":"example","answer_ip":"192.0.2.1"}}`, "", "192.0.2.1"},
		{`{"tag":"probe","ids":["a-1"]}`, "/delete", `"deleted_entries":0`},
	} {
		data, err := CallCacheEntries(t.Context(), m, "dns", i == 1, []byte(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(data)
		if err != nil || strings.Contains(string(b), "secret") || !strings.Contains(string(b), tc.expect) {
			t.Fatalf("%s %v", b, err)
		}
		c := client.calls[i]
		if c.url != "http://127.0.0.1:8082/api/oxidns/cache/entries"+tc.suffix || c.req.Method != "POST" || !c.req.NoProxy || !c.req.NoRedirects || c.header["Authorization"] != "Bearer dns-secret" || string(c.req.Body) != tc.body {
			t.Fatal(c)
		}
	}
}

func TestCacheEntryRejected(t *testing.T) {
	m, client := cacheManager(t, map[string][]any{"dns": {"version", InsightsAgentVersion}})
	for _, body := range []string{
		`{"tag":"probe"}`, `{"tag":"../probe","ids":["a"]}`, `{"tag":"probe","ids":["/"]}`,
		`{"tag":"probe","filter":{"answer_ip":"::1%zone"}}`, `{"tag":"probe","filter":{"qname":"  "}}`,
		`{"tag":"probe","ids":[],"filter":{"qname":"a"}}`, `{"tag":"probe","ids":["a"],"cursor":"2"}`,
		`{"tag":"probe","filter":{"qname":"a","url":"x"}}`, `{"tag":"probe","ids":["a"],"ids":["b"]}`,
	} {
		_, err := CallCacheEntries(t.Context(), m, "dns", true, []byte(body))
		wantMonitorError(t, err, "CACHE_SELECTION_INVALID", 400)
	}
	body := []byte(`{"tag":"probe"}`)
	_, err := CallCacheEntries(t.Context(), m, "other", false, body)
	wantMonitorError(t, err, "UPGRADE_REQUIRED", 409)
	if client.count() != 0 {
		t.Fatal(client.calls)
	}
	client.add(rawResponse(404, "unknown route"), rawResponse(409, `{"code":"CACHE_ENTRIES_UNSUPPORTED","message":"secret"}`), rawResponse(200, `{"ok":true,"entries":[],"next_cursor":"0","total_entries":2}`), rawResponse(200, `{"ok":true,"deleted_entries":2}`))
	for _, code := range []string{"UPGRADE_REQUIRED", "CACHE_ENTRIES_UNSUPPORTED", "INVALID_RESPONSE"} {
		_, err := CallCacheEntries(t.Context(), m, "dns", false, body)
		wantMonitorError(t, err, code, 0)
	}
	_, err = CallCacheEntries(t.Context(), m, "dns", true, []byte(`{"tag":"probe","ids":["a"]}`))
	wantMonitorError(t, err, "INVALID_RESPONSE", 502)
}
