package auth_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"configflow/internal/httpx"
	"configflow/internal/httpx/httpxtest"
	"configflow/internal/testjson"
)

func TestLoginBindingKeepsCredentialErrors(t *testing.T) {
	srv := httpxtest.New(t, httpxtest.Options{Auth: true, Username: "user", Password: "pw", SecretKey: "test-secret"})
	for i, body := range []string{`{}`, `{"username":true,"password":"pw"}`, `{"username":"user","password":123}`, `{"username":[],"password":{}}`, `{"Username":"user","password":"pw"}`, `{"username":"user","Password":"pw"}`} {
		// One client per wrong attempt: this test is about binding, not the
		// login rate limit.
		srv.Post("/api/auth/login", httpxtest.Body([]byte(body), "application/json"), httpxtest.Header("X-Real-IP", fmt.Sprintf("192.0.2.%d", i+10))).WantStatus(401)
	}
	for _, ct := range []string{"application/json", "application/json; charset=utf-8"} {
		srv.Post("/api/auth/login", httpxtest.Body([]byte(`{"username":"user","password":"pw"}`), ct)).WantStatus(200)
	}
	wantBadRequest := map[string]any{"success": false, "message": httpx.DescBadRequest}
	for _, body := range []string{"", `{"username":`, "{} {}", "[]", "null", "true"} {
		res := srv.Post("/api/auth/login", httpxtest.Body([]byte(body), "application/json")).WantStatus(400)
		if diff := testjson.Diff(wantBadRequest, json.RawMessage(res.Body)); diff != "" {
			t.Fatalf("body %q:\n%s", body, diff)
		}
	}
	srv.Post("/api/auth/login", httpxtest.Body([]byte(`{}`), "text/plain")).WantStatus(415)
}

func TestLoginRateLimitPerClient(t *testing.T) {
	srv := httpxtest.New(t, httpxtest.Options{Auth: true, Username: "user", Password: "pw", SecretKey: "test-secret"})
	wrong := httpxtest.JSON(map[string]any{"username": "user", "password": "wrong"})
	right := httpxtest.JSON(map[string]any{"username": "user", "password": "pw"})
	attacker, other := httpxtest.Header("X-Real-IP", "192.0.2.50"), httpxtest.Header("X-Real-IP", "192.0.2.51")
	for range 5 {
		srv.Post("/api/auth/login", wrong, attacker).WantStatus(401)
	}
	// Locked: even the right password is refused until the lock ends.
	srv.Post("/api/auth/login", right, attacker).WantStatus(429)
	// Another client is not affected, and a success clears its count.
	for range 4 {
		srv.Post("/api/auth/login", wrong, other).WantStatus(401)
	}
	srv.Post("/api/auth/login", right, other).WantStatus(200)
	for range 4 {
		srv.Post("/api/auth/login", wrong, other).WantStatus(401)
	}
	srv.Post("/api/auth/login", right, other).WantStatus(200)
}
