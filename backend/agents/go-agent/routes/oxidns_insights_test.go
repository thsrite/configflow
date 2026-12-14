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
