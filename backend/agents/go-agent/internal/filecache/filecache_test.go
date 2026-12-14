package filecache

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSignature(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	var c Cache[string]
	calls := 0
	load := func(want string, n int) {
		t.Helper()
		got, err := c.Load(path, "", io.ReadAll, func(b []byte) (string, error) { calls++; return string(b), nil })
		if got != want || calls != n || err != nil {
			t.Fatalf("got %q calls %d err %v", got, calls, err)
		}
	}
	write := func(p, data string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, "one")
	load("one", 1)
	load("one", 1)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(dir, "next")
	write(replacement, "two")
	if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	load("two", 2)
	write(path, "three")
	load("three", 3)
}
