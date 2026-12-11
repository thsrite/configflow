package upgrade

import (
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkCopyAgent(b *testing.B) {
	dir := b.TempDir()
	source, dest := filepath.Join(dir, "source"), filepath.Join(dir, "copy")
	if err := os.WriteFile(source, make([]byte, 11<<20), 0755); err != nil {
		b.Fatal(err)
	}
	for _, method := range []string{"整文件", "流式"} {
		b.Run(method, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if method == "流式" {
					if err := copyAtomic(source, dest, 0700); err != nil {
						b.Fatal(err)
					}
				} else {
					data, err := os.ReadFile(source)
					if err != nil {
						b.Fatal(err)
					}
					if err := AtomicWrite(dest, data, 0700); err != nil {
						b.Fatal(err)
					}
				}
			}
			b.StopTimer()
			before, err := hashFile(source)
			if err != nil {
				b.Fatal(err)
			}
			after, err := hashFile(dest)
			if err != nil || before != after {
				b.Fatalf("副本摘要不符: %v", err)
			}
		})
	}
}
