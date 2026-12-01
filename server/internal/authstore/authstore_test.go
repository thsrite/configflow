package authstore

import (
	"os"
	"path/filepath"
	"testing"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "configflow.sqlite3")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestAccountLifecycle(t *testing.T) {
	ctx := t.Context()
	s := openTemp(t)
	// A database without the table has no account and creates nothing.
	if a, err := s.Account(ctx); err != nil || a.Set() || a.SessionVersion != 0 {
		t.Fatalf("fresh account %+v %v", a, err)
	}
	set, err := s.SetAccount(ctx, "admin", "hash-1")
	if err != nil || set != (Account{"admin", "hash-1", 1}) {
		t.Fatalf("set %+v %v", set, err)
	}
	if a, _ := s.Account(ctx); a != set {
		t.Fatalf("read back %+v", a)
	}
	changed, _ := s.SetAccount(ctx, "owner", "hash-2")
	if changed.SessionVersion != 2 {
		t.Fatalf("version did not grow: %+v", changed)
	}
	if err := s.ClearAccount(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Account(ctx); a.Set() || a.SessionVersion != 3 {
		t.Fatalf("cleared %+v", a)
	}
	if _, err := s.SetAccount(ctx, "", "x"); err == nil {
		t.Fatal("empty username stored")
	}
}

func TestSigningKeyIsCreatedOnceAndKept(t *testing.T) {
	ctx := t.Context()
	s := openTemp(t)
	first, err := s.SigningKey(ctx)
	if err != nil || len(first) < 32 {
		t.Fatalf("key %q %v", first, err)
	}
	if _, err := s.SetAccount(ctx, "admin", "hash"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearAccount(ctx); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.SigningKey(ctx); again != first {
		t.Fatal("signing key changed with the account")
	}
}
