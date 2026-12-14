package monitor

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRecordFilters(t *testing.T) {
	m := clientsManager(t)
	c := install(m, jsonResponse(map[string]any{"ok": true, "records": []any{}}, 200))
	for _, params := range [][][2]string{
		args("qname", "example", "qname_exact", "example"), args("client_ip", "::1", "client_ip_contains", ":"),
		args("client_ip_contains", "a/b"), args("rcode_bucket", "missing"), args("rcode_bucket", "_ERROR", "rcode", "NOERROR"),
	} {
		_, err := ReadQueries(ctx, m, "oxi", params)
		wantMonitorError(t, err, "INVALID_QUERY", 400)
	}
	params := args("client_ip_contains", "192.0.", "qname_exact", "demo.test", "rcode_bucket", "_unknown", "since_ms", "12", "until_ms", "864000123")
	_, err := ReadQueries(ctx, m, "oxi", params)
	e := wantMonitorError(t, err, "UPGRADE_REQUIRED", 409)
	if !strings.Contains(e.Message, InsightsAgentVersion) || len(c.calls) != 0 {
		t.Fatal(e, c.calls)
	}
	setAgentField(m.agent("oxi"), "version", InsightsAgentVersion)
	if _, err = ReadQueries(ctx, m, "oxi", params); err != nil {
		t.Fatal(err)
	}
	q := c.calls[0].query
	if q.Get("client_ip_contains") != "192.0." || q.Get("qname_exact") != "demo.test." || q.Get("rcode_bucket") != "_UNKNOWN" || q.Get("until_ms") != "864000123" {
		t.Fatal(q)
	}
}

func TestRecordEDNSDetails(t *testing.T) {
	row := baseRow()
	row["steps"] = []any{}
	row["req_edns_json"] = map[string]any{"options": []any{map[string]any{"code": 8, "name": "Subnet", "payload": "private"}}}
	row["resp_edns_json"] = map[string]any{"options": []any{map[string]any{"code": 65001, "name": "Unknown(65001)", "payload": "private"}}}
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	for _, detail := range []bool{false, true} {
		got, err := queryRecord(raw, detail)
		if err != nil || strings.Contains(string(got), "private") || strings.Contains(string(got), "Subnet") != detail || strings.Contains(string(got), "Unknown(65001)") != detail {
			t.Fatalf("%s: %v", got, err)
		}
	}
}
