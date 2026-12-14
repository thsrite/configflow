package webdav

import (
	"bytes"
	"encoding/json"
	"reflect"

	"configflow/internal/model"
	"configflow/internal/repo"
	"configflow/internal/repo/staterows"
)

// The Agent state members (model.AgentStateMembers, removed with
// staterows.Split) and updated_at are not configuration a backup has to
// follow.
const agentUpdatedAt = "updated_at"

func equalJSON(a, b json.RawMessage) bool {
	var left, right any
	decode := func(data []byte, value *any) error {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		return decoder.Decode(value)
	}
	if decode(a, &left) != nil || decode(b, &right) != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}
func configuredAgents(row json.RawMessage) (map[string]map[string]json.RawMessage, error) {
	result := map[string]map[string]json.RawMessage{}
	if len(row) == 0 {
		return result, nil
	}
	config, _ := staterows.Split(row)
	var agents []json.RawMessage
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

func backupChanged(before, after *model.Document, sections repo.ChangedSections) (bool, error) {
	// Compare model encodings for potentially changed rows: key ordering,
	// stored defaults and undeclared rows do not represent backup changes.
	differs := func(left, right any) (bool, error) {
		a, err := json.Marshal(left)
		if err != nil {
			return false, err
		}
		b, err := json.Marshal(right)
		if err != nil {
			return false, err
		}
		return !bytes.Equal(a, b) && !equalJSON(a, b), nil
	}
	if sections.Profiles {
		profiles := func(doc *model.Document) map[string]*model.Profile {
			result := make(map[string]*model.Profile, len(doc.Profiles))
			for _, profile := range doc.Profiles {
				result[profile.Key()] = profile
			}
			return result
		}
		if changed, err := differs(profiles(before), profiles(after)); err != nil || changed {
			return changed, err
		}
	}
	if sections.Shared {
		if changed, err := differs(before.Shared, after.Shared); err != nil || changed {
			return changed, err
		}
	}
	if changed, err := differs(before.System.SystemConfig, after.System.SystemConfig); err != nil || changed {
		return changed, err
	}
	if changed, err := differs(before.System.Backup, after.System.Backup); err != nil || changed {
		return changed, err
	}
	configuration := func(agents []model.Agent) (map[string]map[string]json.RawMessage, error) {
		raw, err := model.Marshal(agents)
		if err != nil {
			return nil, err
		}
		return configuredAgents(raw)
	}
	old, err := configuration(before.System.Agents)
	if err != nil {
		return false, err
	}
	next, err := configuration(after.System.Agents)
	if err != nil {
		return false, err
	}
	return differs(old, next)
}
