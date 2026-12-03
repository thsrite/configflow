package profiles

import (
	"strings"
	"testing"

	"configflow/internal/httpx/httpxtest"
	"configflow/internal/redact"
)

func TestProfileTokenLifecycle(t *testing.T) {
	s := profileApp(t)
	const path = "/api/profiles/default/access-token"
	for _, method := range []string{"GET", "POST", "DELETE"} {
		s.Do(method, "/api/profiles/missing/access-token").WantStatus(404)
	}
	empty := map[string]any{"access_token": ""}
	s.Get(path).WantJSON(empty)
	first := s.Post(path, httpxtest.JSON(map[string]string{"access_token": "synthetic-input"})).WantStatus(200).JSON().(map[string]any)["access_token"].(string)
	next := s.Post(path).WantStatus(200).JSON().(map[string]any)["access_token"].(string)
	if len(first) != 32 || len(next) != 32 || first == next {
		t.Fatal("expected two generated credentials")
	}
	s.Get(path).WantJSON(map[string]any{"access_token": next})
	s.Post("/api/profiles/default/clone", httpxtest.JSON(map[string]string{"id": "copy", "name": "副本"})).WantStatus(201)
	s.Get("/api/profiles/copy/access-token").WantJSON(empty)
	s.Put("/api/profiles/default", httpxtest.JSON(map[string]string{"description": next})).WantStatus(200)
	for _, path := range []string{"/api/profiles", "/api/profiles/default", "/api/profiles/default/export"} {
		if s.Get(path).WantStatus(200).Contains(next) {
			t.Fatalf("%s exposed credential", path)
		}
	}
	text, err := redact.RedactSecretsInText(s.Context(), s.Repo, "share link ?token="+next)
	if err != nil || strings.Contains(text, next) {
		t.Fatalf("log not redacted: %v", err)
	}
	s.Post("/api/profiles/copy/access-token").WantStatus(200)
	s.Delete("/api/profiles/copy").WantStatus(204)
	s.Delete(path).WantStatus(200)
	s.Get(path).WantJSON(empty)
	if strings.Contains(state(t, s), "profile_tokens") {
		t.Fatal("empty token table remained after delete and clear")
	}
}
