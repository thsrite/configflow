package subscriptions

import (
	"strings"
	"testing"

	"configflow/internal/httpx/httpxtest"
	"configflow/internal/model"
	"configflow/internal/provider"
	"configflow/internal/substore"
	"configflow/internal/yamlx"
)

func TestSingleFallbackStillValidatesAdaptedNodes(t *testing.T) {
	srv := httpxtest.New(t, httpxtest.Options{})
	h := NewHandler(srv.Repo, substore.NewService(substore.NewEnvFor(srv.Repo)), nil, nil, nil)
	sub := model.Subscription{ID: "feed", Name: "Feed"}
	ctx := srv.Context()
	if _, err := srv.Repo.WriteSharedText(ctx, "subscribes/feed.json", []byte(`{"nodes":[{"name":"Synthetic","type":"http","server":"example.com","port":80}]}`)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		groups *yamlx.Node
		status int
	}{{"valid", yamlx.Seq(), 200}, {"invalid topology", yamlx.Str("invalid"), 400}} {
		t.Run(tc.name, func(t *testing.T) {
			main := yamlx.Map(yamlx.Str("proxy-groups"), tc.groups)
			snap, err := provider.CaptureDelivery("default", main, &model.Profile{})
			if err != nil {
				t.Fatal(err)
			}
			d := delivery{h: h, main: main, snapshot: snap, profileID: "default"}
			resp, err := d.renderSingle(ctx, h, sub, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			if resp.Status != tc.status {
				t.Fatalf("status %d, body %s, err %v", resp.Status, resp.Body(), err)
			}
			if tc.status == 200 && !strings.Contains(string(resp.Body()), "Synthetic") {
				t.Fatal("missing cached node")
			}
		})
	}
}
