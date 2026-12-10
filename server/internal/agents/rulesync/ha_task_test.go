package rulesync

import (
	"testing"

	"configflow/internal/agents"
	"configflow/internal/model"
)

func TestLatestPairDeploymentUsesJournalOutcome(t *testing.T) {
	for _, tc := range []struct {
		journal, child string
		pending, poll  bool
	}{
		{"succeeded", "succeeded", false, false},
		{"failed", "succeeded", false, false},
		{"failed", "rolled_back", false, false},
		{"failed", "succeeded", true, true},
		{"succeeded", "running", false, true},
		{"checking", "succeeded", false, true},
		{"ready", "succeeded", false, true},
		{"rollback_failed", "rolled_back", false, true},
	} {
		t.Run(tc.journal+"/"+tc.child, func(t *testing.T) {
			a := &model.Agent{ID: "device", OxiDNSHAPublication: &model.HAJournal{ID: "pair", Status: tc.journal}}
			a.OxiDNSHAPublication.Children.Set(a.ID, "child")
			d := model.Deployment{DeploymentID: "child", Status: tc.child, Pending: &tc.pending, HAPublication: &model.HAPublicationSummary{Status: tc.journal}}
			a.LatestDeployment = &d
			a.Deployments.Set(d.DeploymentID, d)
			got, poll := latestDeployment(a)
			if poll != tc.poll {
				t.Fatalf("poll = %v", poll)
			}
			if !poll {
				want, err := agents.HAAggregateModel(&d, d.HAPublication)
				if err != nil || got.Status != want.Status || got.DeploymentID != want.DeploymentID {
					t.Fatalf("outcome %+v, want %+v (%v)", got, want, err)
				}
			}
		})
	}
}

func TestHistoricalPairDeployment(t *testing.T) {
	d := model.Deployment{DeploymentID: "child", ProfileID: "default", Status: "succeeded", HAPublication: &model.HAPublicationSummary{Status: "failed"}}
	a := &model.Agent{ProfileID: "default", LatestDeployment: &d}
	a.Deployments.Set("child", d)
	if task, poll := latestDeployment(a); poll || task.Status != "failed" {
		t.Fatalf("historical outcome %+v, poll %v", task, poll)
	}
	a.ProfileID = "other"
	if _, poll := latestDeployment(a); !poll {
		t.Fatal("historical deployment belongs to a different profile")
	}
}
