package auth_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"configflow/internal/auth"
	"configflow/internal/authstore"
	"configflow/internal/httpx/httpxtest"
)

func panelStore(t *testing.T) *authstore.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "configflow.sqlite3")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := authstore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.UsePanelAccounts(t.Context(), store); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = auth.UsePanelAccounts(context.Background(), nil)
		store.Close()
	})
	return store
}

func token(t *testing.T, res *httpxtest.Result) string {
	t.Helper()
	var body struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(res.Body, &body); err != nil || body.Token == "" {
		t.Fatalf("no token in %s", res.Body)
	}
	return body.Token
}

func TestPanelAccountLifecycle(t *testing.T) {
	srv := httpxtest.New(t, httpxtest.Options{SecretKey: "account-test-secret"})
	store := panelStore(t)
	srv.Get("/api/auth/status").WantStatus(200).WantJSON(map[string]any{"authEnabled": false, "accountSource": "none"})

	// First account: no login exists yet, so no current password is asked.
	srv.Put("/api/auth/account", httpxtest.JSON(map[string]any{"username": "admin", "password": "short"})).WantStatus(400)
	first := token(t, srv.Put("/api/auth/account", httpxtest.JSON(map[string]any{"username": "admin", "password": "first-password"})).WantStatus(200))
	srv.Get("/api/auth/status").WantJSON(map[string]any{"authEnabled": true, "accountSource": "panel"})
	if stored, _ := store.Account(t.Context()); stored.Username != "admin" || stored.PasswordHash == "first-password" {
		t.Fatalf("stored %+v", stored)
	}
	srv.Get("/api/auth/verify", httpxtest.Bearer(first)).WantStatus(200)
	srv.Post("/api/auth/login", httpxtest.JSON(map[string]any{"username": "admin", "password": "first-password"})).WantStatus(200)

	// Changing needs a session and the current password.
	change := map[string]any{"current_password": "first-password", "username": "owner", "password": "second-password"}
	srv.Put("/api/auth/account", httpxtest.JSON(change)).WantStatus(401)
	srv.Put("/api/auth/account", httpxtest.Bearer(first), httpxtest.JSON(map[string]any{"current_password": "wrong", "username": "owner", "password": "second-password"})).WantStatus(403)
	second := token(t, srv.Put("/api/auth/account", httpxtest.Bearer(first), httpxtest.JSON(change)).WantStatus(200))
	srv.Get("/api/auth/verify", httpxtest.Bearer(first)).WantStatus(401)
	srv.Get("/api/auth/verify", httpxtest.Bearer(second)).WantStatus(200)
	srv.Post("/api/auth/login", httpxtest.JSON(map[string]any{"username": "admin", "password": "first-password"})).WantStatus(401)

	// Turning login off also needs the current password.
	srv.Delete("/api/auth/account", httpxtest.Bearer(second), httpxtest.JSON(map[string]any{"current_password": "wrong"})).WantStatus(403)
	srv.Delete("/api/auth/account", httpxtest.Bearer(second), httpxtest.JSON(map[string]any{"current_password": "second-password"})).WantStatus(200)
	srv.Get("/api/auth/status").WantJSON(map[string]any{"authEnabled": false, "accountSource": "none"})
}

func TestEnvironmentAccountCannotBeChangedHere(t *testing.T) {
	srv := httpxtest.New(t, httpxtest.Options{Auth: true, Username: "env-admin", Password: "env-password", SecretKey: "account-test-secret"})
	panelStore(t)
	session := token(t, srv.Post("/api/auth/login", httpxtest.JSON(map[string]any{"username": "env-admin", "password": "env-password"})).WantStatus(200))
	srv.Get("/api/auth/status").WantJSON(map[string]any{"authEnabled": true, "accountSource": "env"})
	srv.Put("/api/auth/account", httpxtest.Bearer(session), httpxtest.JSON(map[string]any{"current_password": "env-password", "username": "x", "password": "12345678"})).WantStatus(409)
	srv.Delete("/api/auth/account", httpxtest.Bearer(session), httpxtest.JSON(map[string]any{"current_password": "env-password"})).WantStatus(409)
}
