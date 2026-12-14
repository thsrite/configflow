package routes

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOxiDNSMonitorRefreshesCachedConfig(t *testing.T) {
	cfg := &Config{ServiceType: "oxidns", ConfigPath: filepath.Join(t.TempDir(), "config")}
	for _, port := range []string{"9000", "10000"} {
		data := []byte("api:\n  http: '127.0.0.1:" + port + "'\n")
		if err := os.WriteFile(cfg.ConfigPath, data, 0600); err != nil {
			t.Fatal(err)
		}
		c, err := loadOxiDNSMonitorConfig(cfg)
		if err != nil || c.endpoint != "http://127.0.0.1:"+port {
			t.Fatal("unexpected endpoint", err)
		}
		again, err := loadOxiDNSMonitorConfig(cfg)
		if err != nil || again != c {
			t.Fatal("unchanged config was parsed again", err)
		}
	}
}
