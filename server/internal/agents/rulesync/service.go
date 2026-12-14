package rulesync

import (
	"configflow/internal/jsondecode"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"time"

	"configflow/internal/agents"
	"configflow/internal/agents/monitor"
	"configflow/internal/deploy"
	"configflow/internal/lifecycle"
	"configflow/internal/lockx"
	"configflow/internal/model"
	"configflow/internal/notifications"
	"configflow/internal/repo"
	"configflow/internal/taskstatus"
)

// PairHooks injects optional HA pair callbacks without creating an import cycle.
type PairHooks struct {
	Advance        func(context.Context, string)
	FailureMessage func(context.Context, error) (string, bool)
}

// Options injects a wall clock, candidate preparation, monitor service,
// notifications service, and optional HA pair callbacks for deterministic workers.
type Options struct {
	Now           func() time.Time
	Prepare       PrepareFunc
	Pair          PairHooks
	Monitor       *monitor.Service
	Notifications *notifications.Service
}

// Service owns lightweight comparison memory and at most two concurrent workers.
type Service struct {
	m             *agents.Manager
	Deploy        *deploy.Service
	monitor       *monitor.Service
	notifications *notifications.Service
	receipts      *deploy.Receipts
	now           func() time.Time
	prepare       PrepareFunc
	pair          PairHooks
	waker         *agents.Waker
	roundMu       sync.Mutex
	mu            sync.Mutex
	comparisons   map[string]comparison
	pending       map[string]bool
	cursor        int
	remaining     int // records left in this sweep, across two-worker batches
	epoch         uint64
	retries       map[string]retryDeadline
	retryAt       time.Time
}

func (s *Service) deployService() *deploy.Service {
	if s != nil && s.Deploy != nil {
		return s.Deploy
	}
	return deploy.New(deploy.Options{})
}

// New builds a rule-sync owner for one manager.
func New(m *agents.Manager, r *deploy.Receipts, o Options) *Service {
	if r == nil {
		r = deploy.NewReceipts(m.Repository())
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	w := agents.NewWaker(PollInterval, IdleFallback)
	if m != nil {
		w.Watch(m, repo.ChangeConfig|repo.ChangeState|repo.ChangeRuleCache, true)
	}
	s := &Service{
		m:             m,
		monitor:       o.Monitor,
		notifications: o.Notifications,
		receipts:      r,
		now:           o.Now,
		prepare:       o.Prepare,
		pair:          o.Pair,
		waker:         w,
		comparisons:   map[string]comparison{},
		pending:       map[string]bool{},
		retries:       map[string]retryDeadline{},
	}
	if s.prepare == nil {
		s.prepare = func(ctx context.Context, target deploy.Target, source *deploy.Source, baseline Baseline, settings Settings, deploymentID string, forceRefresh bool) (*deploy.Bundle, error) {
			return PrepareCandidateWith(ctx, s.deployService().RefreshFor(s.m), target, source, baseline, settings, deploymentID, forceRefresh)
		}
	}
	return s
}

// PublicState intentionally exposes no task identity, token, keys or snapshots.
type PublicState struct {
	Status    string `json:"status,omitempty"`
	Message   string `json:"message,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// StatusView is the independent device rule-sync editing contract.
type StatusView struct {
	Success       bool        `json:"success"`
	Settings      Settings    `json:"settings"`
	State         PublicState `json:"state"`
	BaselineReady bool        `json:"baseline_ready"`
}

func (s *Service) leader(ctx context.Context, record *model.Agent) (*model.Agent, error) {
	a := record
	if a.ServiceType != "oxidns" || !agents.HAEnabledModel(record) {
		return record, nil
	}
	members, e := s.m.AgentPair(ctx, a.ID)
	if errors.Is(e, agents.ErrPairIncomplete) {
		return record, nil
	}
	if e != nil {
		return nil, e
	}
	eligible := []*model.Agent{}
	for _, member := range members {
		if AgentSettings(member).Any() {
			eligible = append(eligible, member)
		}
	}
	slices.SortFunc(eligible, func(a, b *model.Agent) int { return compareLeader(a, b) })
	if len(eligible) > 0 {
		return eligible[0], nil
	}
	return record, nil
}

// Status resolves a device's own profile and never trusts the active-profile header.
func (s *Service) Status(ctx context.Context, id string) (StatusView, error) {
	record, _, gen, e := s.m.ReadAgentAt(ctx, id, false)
	if e != nil {
		return StatusView{}, e
	}
	if record == nil {
		return StatusView{}, ErrAgentNotFound
	}
	a := record
	if a.ServiceType != "mihomo" && a.ServiceType != "oxidns" {
		return StatusView{}, refuse(msgService)
	}
	settings := AgentSettings(record)
	leader, e := s.leader(ctx, record)
	if e != nil {
		return StatusView{}, e
	}
	la := leader
	view := PublicState{}
	if la.RuleSync != nil && la.RuleSync.State != nil {
		state := la.RuleSync.State
		view = PublicState{Status: state.Status, Message: safeText(ctx, s.m, leader, state.Message), UpdatedAt: state.UpdatedAt}
	}
	if !settings.Any() {
		view = PublicState{Status: "disabled", Message: msgDisabled}
	} else if view.Status == "" && view.Message == "" && view.UpdatedAt == "" {
		view = PublicState{Status: "pending", Message: msgWaiting}
	}
	ready, e := s.receipts.Ready(ctx, record, gen)
	return StatusView{Success: true, Settings: settings, State: view, BaselineReady: ready}, e
}

// Configure atomically replaces selected scopes, on both members of a saved pair.
func (s *Service) Configure(ctx context.Context, id string, body json.RawMessage) (view StatusView, err error) {
	err = deploy.RunDetached(ctx, "rule-sync-configure-"+id, func(ctx context.Context) error {
		if _, e := s.Status(ctx, id); e != nil {
			return e
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) != nil || len(fields) != 2 {
			return refuse(msgSettings)
		}
		for _, key := range []string{"library", "rules"} {
			v, ok := fields[key]
			if !ok || string(v) != "true" && string(v) != "false" {
				return refuse(msgSettings)
			}
		}
		var settings Settings
		if e := jsondecode.Unmarshal(body, &settings); e != nil {
			return refuse(msgSettings)
		}
		record, e := s.m.ReadAgent(ctx, id, false)
		if e != nil {
			return e
		}
		if pairEnabling(record) {
			return refuse(msgPairEnabling)
		}
		pair, e := s.m.AgentPair(ctx, id)
		if e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		if len(pair) > 0 {
			e = configurePair(ctx, s.m, pair, settings)
		} else {
			e = persistSync(ctx, s.m, id, &settings, nil)
		}
		if e != nil {
			return e
		}
		view, e = s.Status(ctx, id)
		return e
	})
	return
}

var workerLocks = lockx.NewKeyed[string](lockx.LevelJob, "agent-rule-sync")

// Run executes one non-overlapping worker and contains failures at its owner boundary.
func (s *Service) Run(ctx context.Context, id string) error {
	return deploy.RunDetached(ctx, "agent-rule-sync-"+id, func(ctx context.Context) (err error) {
		root, e := filepath.EvalSymlinks(s.m.Repository().DataDir())
		if e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		held, release, ok := workerLocks.TryLock(ctx, root+"\x00"+id)
		if !ok {
			return ctx.Err()
		}
		defer release()
		w := worker{s: s}
		defer func() {
			if p := recover(); p != nil {
				logger.Warning("Agent rule sync worker panicked")
				err = errors.New("rule sync worker panicked")
			}
			if err != nil && held.Err() == nil {
				logger.Warningf("Agent rule sync failed (%T)", err)
				stateError := w.failure(held, id, err)
				if stateError != nil {
					err = stateError
				}
			}
		}()
		return w.run(held, id)
	})
}

func (s *Service) done(busy bool) {
	if s.waker != nil {
		s.waker.Done(busy)
	}
}

// Round observes presence and admits at most two tracked workers in
// round-robin order. It records whether work is in flight (loop pacing).
func (s *Service) Round(ctx context.Context) (e error) {
	s.roundMu.Lock()
	defer s.roundMu.Unlock()
	epoch := s.waker.Epoch()
	records, e := s.m.RuleSyncAgents(ctx)
	if e != nil {
		s.done(true)
		return e
	}
	busy := false
	defer func() { s.done(e != nil || busy) }()
	observeRuleSyncPresence(ctx, s.m, records)
	s.mu.Lock()
	for id, running := range s.pending {
		if !running {
			delete(s.pending, id)
		} else {
			// A wake may have arrived after this worker read its inputs.
			busy = true
		}
	}
	ids := map[string]bool{}
	for i := range records {
		ids[records[i].ID] = true
	}
	for id := range s.comparisons {
		if !ids[id] {
			delete(s.comparisons, id)
		}
	}
	for id := range s.retries {
		if !ids[id] {
			delete(s.retries, id)
		}
	}
	poll, retryAt := s.syncSchedule(records, s.now())
	busy = busy || poll
	s.retryAt = retryAt
	n := len(records)
	if s.remaining == 0 || epoch != s.epoch || s.remaining > n {
		s.remaining = n
		s.epoch = epoch
	}
	if n == 0 {
		s.cursor = 0
		s.mu.Unlock()
		return nil
	}
	s.cursor %= n
	ordered := make([]agents.RuleSyncAgent, 0, n)
	ordered = append(ordered, records[s.cursor:]...)
	ordered = append(ordered, records[:s.cursor]...)
	s.mu.Unlock()
	for i := range ordered[:s.remaining] {
		r := &ordered[i]
		id := r.ID
		s.mu.Lock()
		supported := r.ServiceType == "mihomo" || r.ServiceType == "oxidns"
		eligible := supported && (r.RuleSyncLibrary || r.RuleSyncRules)
		if eligible && len(s.pending) >= 2 {
			busy = true
			s.mu.Unlock()
			break
		}
		s.cursor = (s.cursor + 1) % n
		s.remaining--
		eligible = eligible && !s.pending[id]
		if eligible {
			s.pending[id] = true
		}
		s.mu.Unlock()
		if !eligible {
			continue
		}
		if e = ctx.Err(); e != nil {
			s.mu.Lock()
			delete(s.pending, id)
			s.mu.Unlock()
			return e
		}
		e = lifecycle.SpawnerFrom(ctx).Spawn(ctx, "agent-rule-sync-"+id, func(job context.Context) {
			defer func() { s.mu.Lock(); s.pending[id] = false; s.mu.Unlock() }()
			_ = s.Run(job, id)
		})
		if e != nil {
			s.mu.Lock()
			delete(s.pending, id)
			s.mu.Unlock()
			return e
		}
	}
	return nil
}

type retryDeadline struct {
	state *model.RuleSyncState
	next  float64
}

// effectiveRetry is called under mu. Settings edits can replace persisted state
// independently of the worker, so use an extension only for its original retry.
func (s *Service) effectiveRetry(id string, state *model.RuleSyncState) float64 {
	stored := value(state.RetryAt)
	if r, ok := s.retries[id]; ok && reflect.DeepEqual(r.state, state) {
		return r.next
	}
	return stored
}

// syncSchedule follows work that needs another observation without a commit.
func (s *Service) syncSchedule(records []agents.RuleSyncAgent, now time.Time) (bool, time.Time) {
	var retry time.Time
	for i := range records {
		r := &records[i]
		if (!r.RuleSyncLibrary && !r.RuleSyncRules) || (r.ServiceType != "mihomo" && r.ServiceType != "oxidns") {
			continue
		}
		if r.HAActive {
			return true, retry
		}
		state := r.SyncState()
		if state == nil {
			continue
		}
		if at := s.effectiveRetry(r.ID, state); at > nowSeconds(now) {
			wait := min(at-nowSeconds(now), IdleFallback.Seconds())
			deadline := now.Add(time.Duration(wait * float64(time.Second)))
			if retry.IsZero() || deadline.Before(retry) {
				retry = deadline
			}
		} else if r.Enabled && r.Presence.Status == "online" && (state.Status == "pending" || state.Status == "running") {
			return true, retry
		}
	}
	return false, retry
}

func stateOf(a *model.Agent) *model.RuleSyncState {
	if a != nil && a.RuleSync != nil && a.RuleSync.State != nil {
		return a.RuleSync.State
	}
	return &model.RuleSyncState{}
}
func value[T any](p *T) T {
	if p != nil {
		return *p
	}
	var zero T
	return zero
}
func nowSeconds(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }
func (s *Service) saveState(ctx context.Context, id string, next model.RuleSyncState) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	record, e := s.m.ReadAgent(ctx, id, false)
	if e != nil {
		return e
	}
	if record == nil {
		return nil
	}
	a := record
	previous := stateOf(a)
	// Compare the complete state excluding the timestamp, including unknown state
	// members. Replacement deliberately removes old per-run fields.
	before, e := stateWithoutTime(previous, false)
	if e != nil {
		return e
	}
	compare := next
	extend := (next.Status == "failed" || next.Status == "blocked") && previous.RetryAt != nil && next.RetryAt != nil && *next.RetryAt > *previous.RetryAt
	if extend {
		compare.RetryAt = previous.RetryAt
		if next.Message != previous.Message {
			compare.Message = safeText(ctx, s.m, record, next.Message)
		}
	}
	after, e := stateWithoutTime(&compare, true)
	if e != nil {
		return e
	}
	if bytesEqualJSON(before, after) {
		if extend {
			s.mu.Lock()
			s.retries[id] = retryDeadline{previous, *next.RetryAt}
			s.mu.Unlock()
		}
		return nil
	}
	next.Message = safeText(ctx, s.m, record, next.Message)
	next.UpdatedAt = s.now().UTC().Format("2006-01-02T15:04:05Z")
	if e = ctx.Err(); e != nil {
		return e
	}
	if e = persistSync(ctx, s.m, id, nil, &next); e != nil {
		return e
	}
	s.mu.Lock()
	delete(s.retries, id)
	s.mu.Unlock()
	if previous.Status != next.Status || previous.Message != next.Message {
		logState(ctx, s.m, record, next.Status, next.Message)
	}
	if (next.Status == "succeeded" || next.Status == "failed") && previous.Status != next.Status {
		if e = ctx.Err(); e != nil {
			return e
		}
		_, e = s.taskStatusStore(ctx).SaveResult(ctx, "agent_rule_sync:"+id, taskstatus.Result{OK: next.Status == "succeeded", Trigger: "event", Error: next.Message})
	}
	return e
}

func (s *Service) taskStatusStore(ctx context.Context) *taskstatus.Store {
	dir := s.m.Repository().DataDir()
	if s.notifications != nil {
		return s.notifications.TaskStatus(ctx, dir)
	}
	return taskstatus.New(dir)
}
func stateWithoutTime(state *model.RuleSyncState, replacement bool) (json.RawMessage, error) {
	raw, e := json.Marshal(state)
	if replacement {
		raw, e = encodeState(state)
	}
	if e != nil {
		return nil, e
	}
	var fields map[string]json.RawMessage
	if e = json.Unmarshal(raw, &fields); e != nil {
		return nil, e
	}
	delete(fields, "updated_at")
	return json.Marshal(fields)
}
func bytesEqualJSON(a, b []byte) bool { return deploy.CanonicalDigest(a) == deploy.CanonicalDigest(b) }

func encodeState(state *model.RuleSyncState) ([]byte, error) {
	type wire struct {
		Status       string   `json:"status"`
		Message      string   `json:"message"`
		UpdatedAt    string   `json:"updated_at,omitempty"`
		DeploymentID *string  `json:"deployment_id,omitempty"`
		Key          *string  `json:"key,omitempty"`
		NoticedAt    *float64 `json:"noticed_at,omitempty"`
		RetryAt      *float64 `json:"retry_at,omitempty"`
		ForceRefresh *bool    `json:"force_refresh,omitempty"`
		NativeTask   *string  `json:"native_task,omitempty"`
	}
	return json.Marshal(wire{state.Status, state.Message, state.UpdatedAt, state.DeploymentID, state.Key, state.NoticedAt, state.RetryAt, state.ForceRefresh, state.NativeTask})
}
