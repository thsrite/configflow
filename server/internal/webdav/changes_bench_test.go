package webdav

import (
	"encoding/json"
	"fmt"
	"testing"

	"configflow/internal/jsondecode"
	"configflow/internal/model"
	"configflow/internal/repo"
	"configflow/internal/repo/staterows"
)

func BenchmarkBackupDecision(b *testing.B) {
	before := model.Document{}
	for i := range 300 {
		before.Shared.Nodes = append(before.Shared.Nodes, model.Node{Name: fmt.Sprintf("node-%d", i), Server: "example.com"})
	}
	before.System.Agents = []model.Agent{{ID: "one", UpdatedAt: new("previous")}}
	after := before
	after.System.Agents = []model.Agent{{ID: "one", UpdatedAt: new("current")}}
	b.ReportAllocs()
	for b.Loop() {
		if changed, err := backupChanged(&before, &after, repo.ChangedSections{}); err != nil || changed {
			b.Fatalf("changed=%v err=%v", changed, err)
		}
	}
}

type commitDocument struct {
	Profiles json.RawMessage `json:"profiles"`
	Shared   json.RawMessage `json:"shared"`
	System   struct {
		Config json.RawMessage   `json:"system_config"`
		Backup json.RawMessage   `json:"backup"`
		Agents []json.RawMessage `json:"agents"`
	} `json:"system"`
}

func legacyConfiguredAgents(agents []json.RawMessage) (map[string]map[string]json.RawMessage, error) {
	result := map[string]map[string]json.RawMessage{}
	if agents == nil {
		return result, nil
	}
	row, err := json.Marshal(agents)
	if err != nil {
		return nil, err
	}
	config, _ := staterows.Split(row)
	agents = nil
	if err := json.Unmarshal(config, &agents); err != nil {
		return nil, err
	}
	for _, raw := range agents {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, err
		}
		var id string
		if err := json.Unmarshal(fields["id"], &id); err != nil {
			return nil, err
		}
		delete(fields, agentUpdatedAt)
		result[id] = fields
	}
	return result, nil
}
func configurationChanged(previous, current []byte) (bool, error) {
	var before, after commitDocument
	if err := jsondecode.Unmarshal(previous, &before); err != nil {
		return false, err
	}
	if err := jsondecode.Unmarshal(current, &after); err != nil {
		return false, err
	}
	if !equalJSON(before.Profiles, after.Profiles) || !equalJSON(before.Shared, after.Shared) || !equalJSON(before.System.Config, after.System.Config) || !equalJSON(before.System.Backup, after.System.Backup) {
		return true, nil
	}
	old, err := legacyConfiguredAgents(before.System.Agents)
	if err != nil {
		return false, err
	}
	next, err := legacyConfiguredAgents(after.System.Agents)
	if err != nil {
		return false, err
	}
	a, err := json.Marshal(old)
	if err != nil {
		return false, err
	}
	b, err := json.Marshal(next)
	return !equalJSON(a, b), err
}

func TestBackupDecisionMatchesOriginal(t *testing.T) {
	for _, tc := range []struct {
		name     string
		edit     func(*model.Document)
		sections repo.ChangedSections
	}{
		{"timestamp", func(d *model.Document) { d.System.Agents[0].UpdatedAt = new("later") }, repo.ChangedSections{}},
		{"state", func(d *model.Document) { d.System.Agents[0].Status = "online" }, repo.ChangedSections{}},
		{"agent settings", func(d *model.Document) { d.System.Agents[0].Host = "example.com" }, repo.ChangedSections{}},
		{"backup settings", func(d *model.Document) { d.System.Backup.WebDAVPath = new("/updated") }, repo.ChangedSections{}},
		{"malformed agent", func(d *model.Document) { d.System.Agents[0].ID = "" }, repo.ChangedSections{}},
		{"shared nodes", func(d *model.Document) { d.Shared.Nodes = []model.Node{{Name: "one"}} }, repo.ChangedSections{Shared: true}},
		{"profile order", func(d *model.Document) { d.Profiles[0], d.Profiles[1] = d.Profiles[1], d.Profiles[0] }, repo.ChangedSections{Profiles: true}},
		{"profile setting", func(d *model.Document) { d.Profiles[0].Description = "updated" }, repo.ChangedSections{Profiles: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newDoc := func() *model.Document {
				return &model.Document{System: model.System{Agents: []model.Agent{{ID: "one"}}}, Profiles: []*model.Profile{{ID: "a"}, {ID: "b"}}}
			}
			before, after := newDoc(), newDoc()
			tc.edit(after)
			rawBefore, err := json.Marshal(before)
			if err != nil {
				t.Fatal(err)
			}
			rawAfter, err := json.Marshal(after)
			if err != nil {
				t.Fatal(err)
			}
			want, oldErr := configurationChanged(rawBefore, rawAfter)
			got, err := backupChanged(before, after, tc.sections)
			if got != want || (oldErr == nil) != (err == nil) {
				t.Fatalf("got (%v, %v), original (%v, %v)", got, err, want, oldErr)
			}
		})
	}
}
