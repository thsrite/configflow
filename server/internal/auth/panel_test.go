package auth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"configflow/internal/authstore"
)

type memoryAccounts struct{ account authstore.Account }

func (m *memoryAccounts) Account(context.Context) (authstore.Account, error) { return m.account, nil }
func (m *memoryAccounts) SetAccount(_ context.Context, username, hash string) (authstore.Account, error) {
	m.account = authstore.Account{Username: username, PasswordHash: hash, SessionVersion: m.account.SessionVersion + 1}
	return m.account, nil
}
func (m *memoryAccounts) ClearAccount(context.Context) error {
	m.account = authstore.Account{SessionVersion: m.account.SessionVersion + 1}
	return nil
}

func usePanel(t *testing.T, config Config) *memoryAccounts {
	t.Helper()
	previous := Configure(config)
	store := &memoryAccounts{}
	if err := UsePanelAccounts(t.Context(), store); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = UsePanelAccounts(context.Background(), nil)
		Configure(previous)
	})
	return store
}

func TestPasswordHash(t *testing.T) {
	hash, err := HashPassword("correct horse")
	if err != nil || !strings.HasPrefix(hash, "pbkdf2-sha256$600000$") || strings.Contains(hash, "correct") {
		t.Fatalf("hash %q %v", hash, err)
	}
	other, _ := HashPassword("correct horse")
	if other == hash {
		t.Fatal("salt not random")
	}
	for password, want := range map[string]bool{"correct horse": true, "correct horse ": false, "": false} {
		if CheckPassword(password, hash) != want {
			t.Errorf("CheckPassword(%q) != %v", password, want)
		}
	}
	for _, broken := range []string{"", "plain", "pbkdf2-sha256$x$a$b", "md5$1$a$b"} {
		if CheckPassword("correct horse", broken) {
			t.Errorf("accepted %q", broken)
		}
	}
}

func TestValidateAccount(t *testing.T) {
	tests := []struct{ username, password, want string }{
		{"admin", "12345678", ""},
		{"", "12345678", msgUsernameLength},
		{"ad min", "12345678", msgUsernameSpace},
		{"admin", "1234567", msgPasswordLength},
		{strings.Repeat("a", 65), "12345678", msgUsernameLength},
		{"管理员", strings.Repeat("密", 128), ""},
	}
	for _, test := range tests {
		if got := ValidateAccount(test.username, test.password); got != test.want {
			t.Errorf("%q/%d: %q, want %q", test.username, len(test.password), got, test.want)
		}
	}
}

func TestPanelAccountEnablesLoginAndEndsOldSessions(t *testing.T) {
	store := usePanel(t, Config{SecretKey: "panel-test-secret"})
	if Source() != SourceNone || IsAuthEnabled() {
		t.Fatal("login enabled without an account")
	}
	if _, err := SavePanelAccount(t.Context(), "admin", "first-password"); err != nil {
		t.Fatal(err)
	}
	if Source() != SourcePanel || !CheckCredentials("admin", "first-password") || CheckCredentials("admin", "other") || CheckCredentials("Admin", "first-password") {
		t.Fatal("panel credentials not checked")
	}
	if strings.Contains(store.account.PasswordHash, "first-password") {
		t.Fatal("password stored in clear")
	}
	token, err := GenerateToken("admin")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := VerifyToken(token); v.Failed() {
		t.Fatal("current session rejected")
	}
	if _, err := SavePanelAccount(t.Context(), "admin", "second-password"); err != nil {
		t.Fatal(err)
	}
	if v, _ := VerifyToken(token); !v.Failed() || v.Error != "expired" {
		t.Fatal("session of the old password still accepted")
	}
	if err := ClearPanelAccount(t.Context()); err != nil {
		t.Fatal(err)
	}
	if IsAuthEnabled() {
		t.Fatal("login still on after clearing the account")
	}
}

func TestEnvironmentAccountTakesPrecedence(t *testing.T) {
	store := usePanel(t, Config{AdminUsername: "env-admin", AdminPassword: "env-password", SecretKey: "panel-test-secret"})
	hash, _ := HashPassword("panel-password")
	store.account = authstore.Account{Username: "panel-admin", PasswordHash: hash, SessionVersion: 1}
	SetPanelAccount(store.account)
	if Source() != SourceEnv || !CheckCredentials("env-admin", "env-password") || CheckCredentials("panel-admin", "panel-password") {
		t.Fatal("environment account does not take precedence")
	}
	if _, err := SavePanelAccount(t.Context(), "x", "12345678"); !errors.Is(err, ErrEnvManaged) {
		t.Fatalf("panel account changed under environment login: %v", err)
	}
	if err := ClearPanelAccount(t.Context()); !errors.Is(err, ErrEnvManaged) {
		t.Fatalf("panel account cleared under environment login: %v", err)
	}
}
