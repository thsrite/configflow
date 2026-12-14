package discovery

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"configflow/internal/model"
	"configflow/internal/taskstatus"
)

// TestScheduledSkipIsRecordedOncePerReason drives one profile through the
// states an automatic round can be in and checks which rounds replace
// task-status.json: a scheduled round skipped for the reason already on
// record must leave the file alone.
func TestScheduledSkipIsRecordedOncePerReason(t *testing.T) {
	svc, ctx := jobFixture(t)
	r := svc.Repo
	svc.client = &autoClient{empty: true}
	if err := svc.editSettings(ctx, "default", func(s *Settings) error { s.AutoProbe = true; return nil }); err != nil {
		t.Fatal(err)
	}
	setAgents := func(t *testing.T, records ...model.Agent) {
		t.Helper()
		if err := r.UpdateSystem(ctx, func(_ context.Context, system *model.System) error {
			system.Agents = records
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	agent := func(enabled bool) model.Agent {
		return model.Agent{ID: "a1", Name: "Synthetic", ProfileID: "default", ServiceType: "mihomo", DomainDiscoveryEnabled: new(enabled), Version: minRegionVersion}
	}
	path := filepath.Join(r.DataDir(), taskstatus.Filename)

	tests := []struct {
		name    string
		prepare func(t *testing.T)
		trigger string
		written bool
		status  string
		reason  string
		nextRun bool
	}{
		{name: "first skip is recorded", trigger: "schedule", written: true, status: "skipped", reason: msgAutoPath},
		{name: "same skip is not recorded again", trigger: "schedule", status: "skipped", reason: msgAutoPath},
		{name: "manual run always reports", trigger: "manual", written: true, status: "skipped", reason: msgAutoPath},
		{name: "schedule after the manual report stays quiet", trigger: "schedule", status: "skipped", reason: msgAutoPath},
		{name: "a new reason is recorded", prepare: func(t *testing.T) {
			if _, err := r.UpdateProfile(ctx, "default", func(_ context.Context, profile *model.Profile) error {
				profile.ProxyGroups = []model.ProxyGroup{{ID: "g1", Name: "PROXY", Type: "select"}}
				profile.RuleConfigs = []model.RuleConfig{}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.InitRulesets(ctx, "default", nil, "PROXY"); err != nil {
				t.Fatal(err)
			}
		}, trigger: "schedule", written: true, status: "skipped", reason: msgAutoAgents},
		{name: "collection switched off stays quiet", prepare: func(t *testing.T) { setAgents(t, agent(false)) }, trigger: "schedule", status: "skipped", reason: msgAutoAgents},
		{name: "a completed round is recorded", prepare: func(t *testing.T) { setAgents(t, agent(true)) }, trigger: "schedule", written: true, status: "success", nextRun: true},
		{name: "repeated empty round stays quiet", trigger: "schedule", status: "success", nextRun: true},
		{name: "manual empty round is recorded", trigger: "manual", written: true, status: "success", nextRun: true},
		{name: "skip after success is recorded", prepare: func(t *testing.T) { setAgents(t, agent(false)) }, trigger: "schedule", written: true, status: "skipped", reason: msgAutoAgents},
		{name: "and then stays quiet", trigger: "schedule", status: "skipped", reason: msgAutoAgents},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.prepare != nil {
				tt.prepare(t)
			}
			before, _ := os.Stat(path)
			if _, err := svc.RunAutoTask(ctx, "default", tt.trigger); err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			// Every write replaces the file, so a kept file is the same inode.
			if written := before == nil || !os.SameFile(before, after); written != tt.written {
				t.Fatalf("task status written = %v, want %v", written, tt.written)
			}
			statuses, err := taskstatus.New(r.DataDir()).Read()
			if err != nil {
				t.Fatal(err)
			}
			entry := statuses.Entry("domain_discovery:default")
			if entry.LastStatus == nil || *entry.LastStatus != tt.status || entry.LastError == nil || *entry.LastError != tt.reason {
				t.Fatalf("receipt = %v %v, want %s %q", entry.LastStatus, entry.LastError, tt.status, tt.reason)
			}
			rows, err := svc.domainRows(ctx, statuses)
			if err != nil || len(rows) != 1 {
				t.Fatalf("rows = %d, %v", len(rows), err)
			}
			if tt.status == "success" {
				old := taskstatus.Snapshot{"domain_discovery:default": []byte(`{"last_status":"success","last_run_at":"2000-01-01T00:00:00"}`)}
				stale, err := svc.domainRows(ctx, old)
				if err != nil || len(stale) != 1 || stale[0].NextRunAt != nil {
					t.Fatalf("expired success schedule: %v %v", stale, err)
				}
			}
			if got := rows[0].NextRunAt != nil; got != tt.nextRun {
				t.Fatalf("next run shown = %v, want %v", got, tt.nextRun)
			}
		})
	}
}
