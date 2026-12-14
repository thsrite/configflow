package rulesync

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"configflow/internal/deploy"
	"configflow/internal/model"
)

func TestComparisonInputInvalidation(t *testing.T) {
	f := newWorkerFixture(t, "oxidns")
	r := f.s.m.Repository()
	if err := r.UpdateSystem(f.ctx, func(_ context.Context, sys *model.System) error {
		sys.Agents = append(sys.Agents, model.Agent{ID: "other", ProfileID: "default"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := persistSync(f.ctx, f.s.m, "other", &Settings{Library: true}, &model.RuleSyncState{Status: "pending"}); err != nil {
		t.Fatal(err)
	}
	record, err := workerAgent(f.ctx, f.s.m, "device", false)
	if err != nil {
		t.Fatal(err)
	}
	settings := AgentSettings(record)
	read := func() string {
		t.Helper()
		_, key, err := f.s.comparison(f.ctx, record, settings)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	base := read()
	if err := persistSync(f.ctx, f.s.m, "other", nil, &model.RuleSyncState{Status: "idle"}); err != nil {
		t.Fatal(err)
	}
	if read() != base {
		t.Fatal("other agent state invalidated comparison")
	}
	changed := func() {
		t.Helper()
		next := read()
		if next == base {
			t.Fatal("comparison key unchanged")
		}
		base = next
	}
	if err := f.s.receipts.Capture(f.ctx, record.ID, f.baseline, f.source, "https://panel.example.com", nil); err != nil {
		t.Fatal(err)
	}
	changed()
	f.edit(t, "changed.example.com")
	changed()
	dir, err := r.SharedRulesDir()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "synthetic.list"), []byte("example.com"), 0644); err != nil {
		t.Fatal(err)
	}
	changed()
	applied := *record.AppliedContent
	applied.Fingerprint += "x"
	record.AppliedContent = &applied
	changed()
	record.ConfigVersion += "x"
	changed()
	settings.Rules = !settings.Rules
	changed()
	record.ProfileID = "other"
	changed()
	record.ServiceType = "mihomo"
	changed()
}

func BenchmarkReceiptSignatures(b *testing.B) {
	raw := []byte(`{"rule_configs":[{"id":"synthetic","itemType":"rule","rule_type":"DOMAIN","value":"example.com","policy":"DIRECT"}]}`)
	base, err := deploy.SourceFromJSON(raw, nil)
	if err != nil {
		b.Fatal(err)
	}
	var cached baselineSignatures
	wantFull, wantBare, err := RuleSignatures(base, "mihomo")
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		call func() (string, string, error)
	}{
		{"recompute", func() (string, string, error) { return RuleSignatures(base, "mihomo") }},
		{"reuse", func() (string, string, error) { return cached.signatures(raw, base, "mihomo") }},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				full, bare, err := tc.call()
				if err != nil || full != wantFull || bare != wantBare {
					b.Fatalf("signatures differ: %v", err)
				}
			}
		})
	}
}

func TestReceiptSignaturesMatchRecomputation(t *testing.T) {
	f := newWorkerFixture(t, "oxidns")
	f.edit(t, "changed.example.com")
	changed, err := publishSource(f.ctx, f.s.m, "default")
	if err != nil {
		t.Fatal(err)
	}
	var cached baselineSignatures
	for _, source := range []*deploy.Source{f.source, changed} {
		raw, err := source.Raw()
		if err != nil {
			t.Fatal(err)
		}
		for _, service := range []string{"mihomo", "oxidns", "oxidns"} {
			full, bare, err := RuleSignatures(source, service)
			if err != nil {
				t.Fatal(err)
			}
			gotFull, gotBare, err := cached.signatures(raw, source, service)
			if err != nil || gotFull != full || gotBare != bare {
				t.Fatalf("%s signatures differ: %v", service, err)
			}
		}
	}
}
