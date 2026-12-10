package repo

import (
	"context"
	"fmt"
	"testing"

	"configflow/internal/model"
)

func BenchmarkAgentStateTransaction(b *testing.B) {
	r := must(OpenDefault(b.TempDir()))(b)
	defer r.Close()
	r.SetViewGuard(nil)
	noError(b, r.Update(b.Context(), func(_ context.Context, doc *model.Document) error {
		for i := range 300 {
			id := fmt.Sprintf("node-%d", i)
			doc.Shared.Nodes = append(doc.Shared.Nodes, model.Node{ID: id, Name: id, Server: "example.com"})
		}
		for i := range 30 {
			id := fmt.Sprintf("rule-%d", i)
			doc.Shared.RuleLibrary = append(doc.Shared.RuleLibrary, model.RuleLibraryItem{ID: id, Name: id, Content: new("DOMAIN,example.com")})
		}
		for i := range 3 {
			agent := model.Agent{ID: fmt.Sprintf("agent-%d", i), ProfileID: "default"}
			for j := range 30 {
				id := fmt.Sprintf("deployment-%d", j)
				agent.Deployments.Set(id, model.Deployment{DeploymentID: id, Status: "succeeded"})
			}
			doc.System.Agents = append(doc.System.Agents, agent)
		}
		return nil
	}))
	b.ReportAllocs()
	for b.Loop() {
		noError(b, r.UpdateSystem(b.Context(), func(_ context.Context, system *model.System) error {
			agent := &system.Agents[0]
			if agent.Status == "online" {
				agent.Status = "offline"
			} else {
				agent.Status = "online"
			}
			return nil
		}))
	}
}

func TestAgentStateCommitPreservesBorrowedSnapshot(t *testing.T) {
	r := newRepo(t)
	noError(t, r.UpdateSystem(t.Context(), func(_ context.Context, system *model.System) error {
		system.Agents = []model.Agent{{ID: "one", ProfileID: "default", Status: "offline"}}
		return nil
	}))
	var prior *model.Document
	noError(t, r.View(t.Context(), func(d *model.Document) error {
		prior = d
		return nil
	}))
	original := must(model.Marshal(prior))(t)
	noError(t, r.UpdateSystem(t.Context(), func(_ context.Context, system *model.System) error {
		system.Agents[0].Status = "online"
		return nil
	}))
	if string(must(model.Marshal(prior))(t)) != string(original) {
		t.Fatal("state commit mutated a borrowed document")
	}
	noError(t, r.View(t.Context(), func(d *model.Document) error {
		if d.System.Agents[0].Status != "online" {
			t.Fatal("new snapshot does not contain the committed state")
		}
		return nil
	}))
}
