package routes

import (
	"crypto/sha256"
	"fmt"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkWatchdogConfig(b *testing.B) {
	path := filepath.Join(b.TempDir(), "config")
	data := "external-controller: '192.0.2.1:9090'\n#" + strings.Repeat("x", 23*1024)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		b.Fatal(err)
	}
	cfg := &Config{ConfigPath: path, ServiceType: "mihomo"}
	for _, cached := range []bool{false, true} {
		name := "每轮解析"
		if cached {
			name = "签名复用"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if cached {
					if _, err := watchdogTargetFor(cfg); err != nil {
						b.Fatal(err)
					}
				} else {
					if _, err := oldWatchdogTargetFor(cfg); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}

func oldWatchdogTargetFor(cfg *Config) (watchdogTarget, error) {
	data, err := os.ReadFile(cfg.ConfigPath)
	if err != nil {
		return watchdogTarget{}, fmt.Errorf("cannot read active configuration")
	}
	var doc map[string]any
	if err = yaml.Unmarshal(data, &doc); err != nil || len(doc) == 0 {
		return watchdogTarget{}, fmt.Errorf("cannot parse active configuration")
	}
	revision := sha256.Sum256(data)
	if cfg.ServiceType == "mihomo" {
		if controller, _ := doc["external-controller"].(string); controller != "" {
			secret, _ := doc["secret"].(string)
			return watchdogTarget{kind: "http", address: loopbackAddress(controller), secret: secret, revision: revision}, nil
		}
		return watchdogTarget{}, fmt.Errorf("no external-controller; unguarded DNS fallback is disabled")
	}
	if cfg.ServiceType != "oxidns" && cfg.ServiceType != "mosdns" {
		return watchdogTarget{}, fmt.Errorf("unsupported service type")
	}
	address, err := guardedWatchdogDNSAddress(cfg.HealthDNSAddress, doc, oxMonitorLocalAddress)
	return watchdogTarget{kind: "dns", address: address, revision: revision}, err
}
