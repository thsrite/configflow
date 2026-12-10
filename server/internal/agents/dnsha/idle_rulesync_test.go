package dnsha

import (
	"context"
	"testing"
	"time"

	"configflow/internal/agents"
	"configflow/internal/agents/rulesync"
	"configflow/internal/deploy"
	"configflow/internal/model"
)

type countedDeployments struct {
	*Service
	calls int
}

func (p *countedDeployments) PairDeployment(ctx context.Context, id, did string) (*model.Deployment, error) {
	p.calls++
	return p.Service.PairDeployment(ctx, id, did)
}

func TestSettledPairRuleSync(t *testing.T) {
	f := fixtureNew(t, Options{}, true, nil)
	f.publish(t, "primary", "synthetic-release", true)
	if result := f.drain(t, 12); result.Status != "succeeded" {
		t.Fatal(result)
	}
	m, err := agents.New(f.ctx, f.r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.SetClient(f.client)
	p := &countedDeployments{Service: New(m, Options{})}
	if err := m.SetPairPublisher(p); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s := rulesync.New(m, nil, rulesync.Options{Now: func() time.Time { return now }})
	if _, err := s.Configure(f.ctx, "primary", []byte(`{"library":true,"rules":true}`)); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		now = now.Add(time.Minute)
		for _, id := range []string{"primary", "secondary"} {
			if _, err := m.ObserveHeartbeat(f.ctx, id, agentModelForTest(t, map[string]any{"service_status": "running", "version": "1.8.60-go"})); err != nil {
				t.Fatal(err)
			}
			if err := s.Run(f.ctx, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if p.calls != 0 {
		t.Fatalf("settled deployment polls = %d", p.calls)
	}
	if err := m.EditAgents(f.ctx, "", func(_ context.Context, rows *[]model.Agent) error {
		for i := range *rows {
			a := &(*rows)[i]
			d := *a.LatestDeployment
			d.Pending = new(true)
			a.LatestDeployment = &d
			a.Deployments.Set(d.DeploymentID, d)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Run(f.ctx, "primary"); err != nil {
		t.Fatal(err)
	}
	if p.calls != 1 {
		t.Fatalf("pending deployment polls = %d", p.calls)
	}
}

func BenchmarkPairTarget(b *testing.B) {
	a := &model.Agent{ID: "synthetic"}
	for i := range 64 {
		a.Deployments.Set(time.Unix(int64(i), 0).String(), model.Deployment{Status: "succeeded"})
	}
	for _, tc := range []struct {
		name  string
		build func(*model.Agent) (deploy.Target, error)
	}{{"owned", deploy.NewTypedTarget}, {"borrowed", deploy.BorrowedTarget}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := tc.build(a); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
