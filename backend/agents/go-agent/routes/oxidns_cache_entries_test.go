package routes

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOxiDNSCacheEntryOperations(t *testing.T) {
	tests := []struct {
		name, path, body, method, target, payload string
		status                                    int
		reply                                     string
		want                                      int
		contains                                  string
	}{
		{"legacy IP", cacheEntriesPath, `{"tag":"probe","filter":{"answer_ip":"192.0.2.2"}}`, "", "", "", 200, "", 409, "CACHE_ENTRIES_UNSUPPORTED"},
		{"legacy batch", cacheDeletePath, `{"tag":"probe","ids":["a","b"]}`, "", "", "", 200, "", 409, "CACHE_ENTRIES_UNSUPPORTED"},
		{"legacy filter", cacheDeletePath, `{"tag":"probe","filter":{"qname":"example"}}`, "", "", "", 200, "", 409, "CACHE_ENTRIES_UNSUPPORTED"},
		{"page", cacheEntriesPath, `{"tag":"probe","cursor":"50","filter":{"qname":"example","answer_ip":"2001:db8::1"}}`, "GET", "/entries?answer_ip=2001%3Adb8%3A%3A1&cursor=50&limit=50&qname=example", "", 200,
			`{"ok":true,"entries":[{"id":"a-1","domain":"example.test","record_type":"AAAA","rcode":"NOERROR","remaining_ttl":42,"stale":false,"answers_json":[{"rr_type":"AAAA","payload_text":"2001:db8::1","payload":"secret"}],"secret":"secret"}],"total_entries":101,"next_cursor":"100"}`, 200, `"payload_text":"2001:db8::1"`},
		{"single", cacheDeletePath, `{"tag":"probe","ids":["a_1"]}`, "DELETE", "/entries/a_1", "", 200, `{"ok":true,"deleted":true,"detail":"secret"}`, 200, `"deleted_entries":1`},
		{"gone", cacheDeletePath, `{"tag":"probe","ids":["a_1"]}`, "DELETE", "/entries/a_1", "", 404, `{"code":"cache_entry_not_found"}`, 409, "CACHE_ENTRY_GONE"},
		{"batch", cacheDeletePath, `{"tag":"probe","ids":["a","b"]}`, "POST", "/entries/delete", `{"ids":["a","b"]}`, 200, `{"ok":true,"deleted_entries":1}`, 200, `"deleted_entries":1`},
		{"filter", cacheDeletePath, `{"tag":"probe","filter":{"answer_ip":"192.0.2.2","qname":"example"}}`, "POST", "/entries/delete", `{"filter":{"qname":"example","answer_ip":"192.0.2.2"}}`, 200, `{"ok":true,"deleted_entries":501}`, 200, `"deleted_entries":501`},
		{"old core", cacheEntriesPath, `{"tag":"probe"}`, "GET", "/entries?limit=50", "", 404, "secret", 409, "CACHE_ENTRIES_UNSUPPORTED"},
		{"invalid page", cacheEntriesPath, `{"tag":"probe"}`, "GET", "/entries?limit=50", "", 200, `{"ok":true,"entries":[],"total_entries":2,"next_cursor":"../secret"}`, 502, "INVALID_RESPONSE"},
		{"invalid result", cacheDeletePath, `{"tag":"probe","ids":["a"]}`, "DELETE", "/entries/a", "", 200, `{"ok":true,"deleted":false}`, 502, "INVALID_RESPONSE"},
		{"oversize", cacheEntriesPath, `{"tag":"probe"}`, "GET", "/entries?limit=50", "", 200, strings.Repeat(" ", oxMonitorJSONLimit+1), 502, "INVALID_RESPONSE"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && r.RequestURI == "/api/health" {
					if strings.HasPrefix(tc.name, "legacy") {
						io.WriteString(w, oxMonitorTestHealth)
					} else {
						io.WriteString(w, strings.Replace(oxMonitorTestHealth, "1.6.1", "1.7.1", 1))
					}
					return
				}
				payload, _ := io.ReadAll(r.Body)
				if r.Method != tc.method || r.RequestURI != "/api/plugins/probe"+tc.target || string(payload) != tc.payload {
					t.Errorf("unexpected core call: %s %s %s", r.Method, r.RequestURI, payload)
				}
				if user, password, ok := r.BasicAuth(); !ok || user != "tester" || password != "secret" || r.Header.Get("Cookie") != "" {
					t.Error("incorrect core authentication")
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.reply)
			}))
			t.Cleanup(core.Close)
			cfg := &Config{ServiceType: "oxidns", Token: "agent-secret", ConfigPath: filepath.Join(t.TempDir(), "config.yaml")}
			config := fmt.Sprintf("api:\n  http:\n    listen: %s\n    auth: {type: basic, username: tester, password: secret}\nplugins:\n%s", strings.TrimPrefix(core.URL, "http://"), oxCacheTestPlugins)
			if err := os.WriteFile(cfg.ConfigPath, []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			RegisterRoutes(mux, cfg)
			w := httptest.NewRecorder()
			r := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer "+cfg.Token)
			r.Header.Set("Cookie", "secret")
			mux.ServeHTTP(w, r)
			if w.Code != tc.want || !strings.Contains(w.Body.String(), tc.contains) || strings.Contains(w.Body.String(), "secret") || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("unexpected reply: %d %s", w.Code, w.Body)
			}
		})
	}
}

func TestOxiDNSCacheEntryRejectsUnsafeSelection(t *testing.T) {
	f := newOxCacheFixture(t, oxCacheTestPlugins, nil)
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", cacheDeletePath, "", 405},
		{"POST", cacheEntriesPath + "?x=1", `{"tag":"probe"}`, 400},
		{"POST", cacheEntriesPath, `{"tag":"probe","ids":["abc"]}`, 400},
		{"POST", cacheEntriesPath, `{"tag":"records"}`, 409},
		{"POST", cacheDeletePath, `{"tag":"probe","ids":["../flush"]}`, 400},
		{"POST", cacheDeletePath, `{"tag":"probe","ids":["a","a"]}`, 400},
		{"POST", cacheDeletePath, `{"tag":"probe","filter":{}}`, 400},
		{"POST", cacheDeletePath, `{"tag":"probe","filter":{"qname":"example","answer_ip":null}}`, 400},
		{"POST", cacheDeletePath, `{"tag":"probe","filter":{"qname":"","answer_ip":"192.0.2.1"}}`, 400},
		{"POST", cacheDeletePath, `{"tag":"probe","filter":{"qname":"."}}`, 400},
		{"POST", cacheDeletePath, `{"tag":"probe","filter":{"answer_ip":"192.0.2"}}`, 400},
		{"POST", cacheDeletePath, `{"tag":"probe","filter":{"qname":"ok"},"ids":["a"]}`, 400},
		{"POST", cacheDeletePath, `{"tag":"probe","ids":["a"],"url":"secret"}`, 400},
		{"POST", cacheDeletePath, `{"tag":"probe","tag":"main_cache","ids":["a"]}`, 400},
	} {
		if w := f.request(tc.method, tc.path, tc.body); w.Code != tc.status {
			t.Errorf("%s %s: %d %s", tc.path, tc.body, w.Code, w.Body)
		}
	}
	release, err := AcquireServiceOperation(f.cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if w := f.request("POST", cacheDeletePath, `{"tag":"probe","ids":["abc"]}`); w.Code != 409 || !strings.Contains(w.Body.String(), "SERVICE_BUSY") {
		t.Fatal(w.Body)
	}
	if len(f.coreCalls()) != 0 {
		t.Fatal(f.coreCalls())
	}
}
