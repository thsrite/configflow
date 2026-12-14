package agents_test

import (
	"testing"

	"configflow/internal/httpx/httpxtest"
)

func TestCacheEntryRoutes(t *testing.T) {
	s, fake, admin := panelServer(t, "1.8.36-go")
	for _, suffix := range []string{"", "/delete"} {
		path := "/api/agents/dns/oxidns/cache/entries" + suffix
		body := httpxtest.JSON(map[string]any{"tag": "probe", "filter": map[string]any{"qname": "example"}})
		s.Post(path, body).WantStatus(401)
		s.Post(path, body, httpxtest.Bearer(dnsToken)).WantStatus(401)
		s.Get(path, admin).WantStatus(405)
		s.Post(path+"?url=wrong", body, admin).WantStatus(400)
		s.Post(path, httpxtest.Body([]byte("{}"), "text/plain"), admin).WantStatus(400)
		r := s.Post(path, body, admin).WantStatus(409)
		if r.Header.Get("Cache-Control") != "no-store" || !r.Contains("UPGRADE_REQUIRED") {
			t.Fatal("missing upgrade hint")
		}
	}
	if len(fake.calls()) != 0 {
		t.Fatal(fake.calls())
	}
}
