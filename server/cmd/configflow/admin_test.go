package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"configflow/internal/auth"
	"configflow/internal/authstore"
	"configflow/internal/store"
)

func adminDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, store.Filename), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATA_DIR", dir)
	t.Setenv("ADMIN_USERNAME", "")
	t.Setenv("ADMIN_PASSWORD", "")
	return dir
}

func storedAccount(t *testing.T, dir string) authstore.Account {
	t.Helper()
	s, err := authstore.Open(filepath.Join(dir, store.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.Account(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAdminResetPassword(t *testing.T) {
	dir := adminDataDir(t)
	var out, errs bytes.Buffer
	if code := runAdmin([]string{"reset-password", "--password-stdin", "--username", "owner"}, strings.NewReader("typed-password\n"), &out, &errs); code != 0 {
		t.Fatalf("code %d: %s", code, errs.String())
	}
	a := storedAccount(t, dir)
	if a.Username != "owner" || !auth.CheckPassword("typed-password", a.PasswordHash) || strings.Contains(out.String(), "typed-password") {
		t.Fatalf("account %+v, output %q", a, out.String())
	}

	// Without a password, one is generated and shown once; the name is kept.
	out.Reset()
	if code := runAdmin([]string{"reset-password"}, strings.NewReader(""), &out, &errs); code != 0 {
		t.Fatalf("code %d: %s", code, errs.String())
	}
	_, generated, _ := strings.Cut(out.String(), "新密码：")
	generated, _, _ = strings.Cut(generated, "\n")
	a = storedAccount(t, dir)
	if a.Username != "owner" || len(generated) != 16 || !auth.CheckPassword(generated, a.PasswordHash) || a.SessionVersion != 2 {
		t.Fatalf("account %+v, generated %q", a, generated)
	}

	if code := runAdmin([]string{"reset-password", "--disable"}, nil, &out, &errs); code != 0 || storedAccount(t, dir).Set() {
		t.Fatalf("disable failed: %d %s", code, errs.String())
	}
}

func TestAdminResetPasswordRefusesEnvironmentLoginAndBadInput(t *testing.T) {
	dir := adminDataDir(t)
	var out, errs bytes.Buffer
	if code := runAdmin([]string{"reset-password", "--password-stdin"}, strings.NewReader("short\n"), &out, &errs); code != 1 || storedAccount(t, dir).Set() {
		t.Fatalf("short password accepted: %d", code)
	}
	if code := runAdmin([]string{"oops"}, nil, &out, &errs); code != 2 {
		t.Fatalf("unknown command code %d", code)
	}
	t.Setenv("ADMIN_USERNAME", "env-admin")
	t.Setenv("ADMIN_PASSWORD", "env-password")
	errs.Reset()
	if code := runAdmin([]string{"reset-password"}, nil, &out, &errs); code != 1 || !strings.Contains(errs.String(), "环境变量") || storedAccount(t, dir).Set() {
		t.Fatalf("environment login changed: %d %s", code, errs.String())
	}
}
