package rulesync

import (
	"testing"
	"time"

	"configflow/internal/model"
)

func TestRepeatedFailureWritesAndSchedule(t *testing.T) {
	ctx, s := fixtureService(t)
	now := s.now()
	s.now = func() time.Time { return now }
	if _, err := s.Configure(ctx, "device", []byte(`{"library":true,"rules":false}`)); err != nil {
		t.Fatal(err)
	}
	head := func() int64 {
		t.Helper()
		h, err := s.m.Repository().Head(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return h.State
	}
	start := head()
	next := model.RuleSyncState{Status: "failed", Message: msgFailed}
	save := func() {
		t.Helper()
		if err := s.saveState(ctx, "device", next); err != nil {
			t.Fatal(err)
		}
	}
	first := nowSeconds(now.Add(RetryAfter))
	for i := range 10 {
		next.RetryAt = new(nowSeconds(now.Add(RetryAfter)))
		save()
		now = now.Add(time.Second)
		records, err := s.m.RuleSyncAgents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if retry := records[0].SyncState().RetryAt; retry == nil || *retry != first {
			t.Fatalf("round %d stored retry %v", i, retry)
		}
		_, at := s.syncSchedule(records, now)
		if at.Sub(now) != RetryAfter-time.Second {
			t.Fatalf("round %d retry in %s", i, at.Sub(now))
		}
		if err := s.Run(ctx, "device"); err != nil {
			t.Fatal(err)
		}
		now = now.Add(RetryAfter - time.Second)
	}
	if writes := head() - start; writes != 1 {
		t.Fatalf("state commits = %d", writes)
	}
	next.RetryAt = new(nowSeconds(now.Add(RetryAfter)))
	next.Message = msgReloadFailed
	save()
	next.Status = "blocked"
	save()
	now = now.Add(RetryAfter)
	next.RetryAt = new(nowSeconds(now.Add(RetryAfter)))
	save()
	restarted := New(s.m, nil, Options{Now: s.now})
	records, err := s.m.RuleSyncAgents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, at := restarted.syncSchedule(records, now)
	if !at.IsZero() {
		t.Fatalf("restart kept in-memory extension: %s", at)
	}
	_, at = s.syncSchedule(records, now)
	if at.Sub(now) != RetryAfter {
		t.Fatalf("blocked retry = %s", at)
	}
	next.Key = new("synthetic")
	save()
	next = model.RuleSyncState{Status: "succeeded", Message: msgReloadSuccess}
	save()
	if writes := head() - start; writes != 5 {
		t.Fatalf("state commits including transitions = %d", writes)
	}
}
