package upgrade

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReloadOnlyForStartupFileChange(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	unit := filepath.Join(dir, "agent.service")
	changes := []FileChange{{Path: config, Data: []byte("{}"), Mode: 0600}, {Path: unit, Data: []byte("unit"), Mode: 0644}}
	if needed, err := applyChanges(changes, config); err != nil || !needed {
		t.Fatalf("新建单元: %v %v", needed, err)
	}
	before, err := os.Stat(unit)
	if err != nil {
		t.Fatal(err)
	}
	changes[0].Data = []byte("{ }")
	changes = append(changes, FileChange{Path: filepath.Join(dir, "absent"), Delete: true})
	if needed, err := applyChanges(changes, config); err != nil || needed {
		t.Fatalf("仅配置变化: %v %v", needed, err)
	}
	after, err := os.Stat(unit)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("单元被重写: %v", err)
	}
	if needed, err := applyChanges([]FileChange{{Path: unit, Delete: true}}, config); err != nil || !needed {
		t.Fatalf("删除单元: %v %v", needed, err)
	}
}
