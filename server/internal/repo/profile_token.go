package repo

import (
	"context"
	"slices"

	"configflow/internal/model"
)

// UpdateProfileAccessToken replaces a profile's credential, or clears it when
// generate is nil. Existence and uniqueness are checked in the write transaction.
func (r *Repository) UpdateProfileAccessToken(ctx context.Context, id string, generate func() (string, error)) (string, error) {
	var token string
	err := r.Update(ctx, func(_ context.Context, doc *model.Document) error {
		if _, err := profileFor(doc, id); err != nil {
			return err
		}
		settings := &doc.System.SystemConfig
		if generate == nil {
			if settings.ProfileTokens.Delete(id) {
				doc.System.Revision++
			}
			return nil
		}
		for {
			value, err := generate()
			if err != nil {
				return err
			}
			if value == settings.ConfigToken || value == settings.RuleProxyToken || slices.Contains(settings.RetiredRuleProxyTokens, value) {
				continue
			}
			collision := false
			for _, existing := range settings.ProfileTokens.All() {
				if value == existing {
					collision = true
					break
				}
			}
			if !collision {
				token = value
				settings.ProfileTokens.Set(id, token)
				doc.System.Revision++
				return nil
			}
		}
	})
	return token, err
}
