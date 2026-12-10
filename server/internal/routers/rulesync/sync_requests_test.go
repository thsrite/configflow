package rulesync

import (
	"context"
	"encoding/json"
	"testing"
)

func TestSyncRequestCounts(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		added         int
	}{
		{"unchanged", r14Old, 0},
		{"changed", r14Old + "\nIP-CIDR,233.252.0.1/32", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, f, r := r14Fixture(t)
			s.Download = func(context.Context, json.RawMessage, json.RawMessage) (string, error) { return tc.content, nil }
			status, err := s.Sync(t.Context(), "default", r.ID, "manual")
			if err != nil || status.Status != "synced" || status.Added != tc.added {
				t.Fatalf("sync %+v: %v", status, err)
			}
			calls := f.Calls()
			writes := len(r08Writes(t, calls).([]any))
			if writes != tc.added {
				t.Fatalf("unexpected writes: %d", writes)
			}
			t.Logf("REST=%d writes=%d", len(calls), writes)
		})
	}
}
