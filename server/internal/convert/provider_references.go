package convert

import (
	"context"
	"slices"

	"configflow/internal/model"
)

// ReferencesProvider reports whether the generators select this provider URL.
// config must be the resolved profile without extra resource roots. In
// particular an aggregation's member subscriptions are inputs, not links.
func ReferencesProvider(ctx context.Context, config *model.Config, kind, id string) bool {
	_, enabled, _ := clientResourceName(config, kind, id)
	if !enabled {
		return false
	}
	env := CurrentMihomoEnvironment()
	if env.LowerChains != nil {
		lowered, err := env.LowerChains(config)
		if err == nil {
			used := mihomoUsed(lowered)
			if kind == "subscription" && used.subscriptions[id] || kind == "aggregation" && used.aggregations[id] {
				return true
			}
		}
	}
	// Surge and Loon can emit a directly selected subscription even if the
	// same group also selects an aggregation covering it. Both use the
	// effective client group; Loon emits its remote sources before filters.
	groups, err := effectiveClientGroups(config)
	if err != nil {
		return false
	}
	for _, group := range groups {
		_, aggregations, _, subscriptions := clientGroupSources(group)
		if kind == "subscription" && slices.Contains(subscriptions, id) || kind == "aggregation" && slices.Contains(aggregations, id) {
			return clientPreflight(ctx, config, "Loon") == nil
		}
	}
	return false
}
