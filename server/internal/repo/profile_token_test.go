package repo

import (
	"context"
	"testing"

	"configflow/internal/model"
)

func TestProfileAccessTokenAvoidsCredentialCollisions(t *testing.T) {
	r := newRepo(t)
	must(r.CreateProfileRecord(bg, ProfileCreation{ID: "p2", Name: "第二空间"}, ""))(t)
	noError(t, r.UpdateSystem(bg, func(_ context.Context, s *model.System) error {
		s.SystemConfig.ConfigToken = "synthetic-main"
		s.SystemConfig.RetiredRuleProxyTokens = []string{"synthetic-retired"}
		s.SystemConfig.ProfileTokens.Set("default", "synthetic-previous")
		s.SystemConfig.ProfileTokens.Set("p2", "synthetic-other-space")
		return nil
	}))
	settings := must(r.SystemConfig(bg))(t)
	values := []string{settings.ConfigToken, settings.RuleProxyToken, "synthetic-retired", "synthetic-previous", "synthetic-other-space", "synthetic-next"}
	got := must(r.UpdateProfileAccessToken(bg, "default", func() (string, error) {
		token := values[0]
		values = values[1:]
		return token, nil
	}))(t)
	if got != "synthetic-next" || len(values) != 0 {
		t.Fatal("stored a colliding credential")
	}
}
