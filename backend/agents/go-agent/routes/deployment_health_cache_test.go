package routes

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkHealthConfigThreeProbes(b *testing.B) {
	path := filepath.Join(b.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("rules:\n"+strings.Repeat("  - DOMAIN,example.com,DIRECT\n", 1000)), 0600); err != nil {
		b.Fatal(err)
	}
	for _, cached := range []bool{false, true} {
		name := "旧实现"
		if cached {
			name = "复用解析结果"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var cache healthConfigCache
				for range 3 {
					if cached {
						if _, err := cache.Load(path, "", io.ReadAll, parseHealthConfig); err != nil {
							b.Fatal(err)
						}
						continue
					}
					data, err := os.ReadFile(path)
					if err != nil {
						b.Fatal(err)
					}
					if _, err = parseHealthConfig(data); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}
