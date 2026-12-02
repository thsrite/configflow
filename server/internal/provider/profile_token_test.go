package provider

import (
	"context"
	"os"
	"testing"
	"time"

	"configflow/internal/auth"
	"configflow/internal/httpx"
	"configflow/internal/model"
)

func TestProfileTokenDeliveryIsolation(t *testing.T) {
	const main, scoped = "synthetic-main-token", "synthetic-profile-token"
	for _, testcase := range []string{"concurrent", "last-good", "published"} {
		t.Run(testcase, func(t *testing.T) {
			f := newServeFixture(t, 0)
			if err := f.srv.Repo.UpdateSystem(t.Context(), func(_ context.Context, s *model.System) error {
				s.SystemConfig.ConfigToken = main
				s.SystemConfig.ProfileTokens.Set("alpha", scoped)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			started := make(chan bool, 2)
			release := make(chan struct{})
			t.Cleanup(func() { close(release) })
			path := "/api/config/<profile_id>/surge"
			auth.RegisterDownload(f.srv.App.Router, path, "test.config", f.srv.Repo, auth.ProfileConfiguration, func(c *httpx.Ctx, d auth.Download) (*httpx.Response, error) {
				return f.svc.Serve(c, "aggregation", "agg-1", c.ProfileID, d.Head, func(ctx context.Context) (*httpx.Response, error) {
					started <- auth.IsProfileDownload(ctx)
					<-release
					body := "proxies: [public]"
					if auth.IsProfileDownload(ctx) {
						body = "proxies: [shared-profile]"
					}
					err := f.svc.CommitArtifacts(ctx, "alpha", []*Artifact{{AggregationID: "agg-1", Content: body}})
					return httpx.Bytes(200, "text/yaml", []byte(body)), err
				})
			})
			get := func(token string) <-chan served {
				result := make(chan served, 1)
				go func() {
					r := f.srv.Get("/api/config/alpha/surge?token=" + token)
					result <- served{r.Status, string(r.Body), r.Header.Get("X-ConfigFlow-Provider")}
				}()
				return result
			}
			waitStart := func(scoped bool) {
				t.Helper()
				select {
				case got := <-started:
					if got != scoped {
						t.Fatal("wrong credential in render worker")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("request joined a different credential's render")
				}
			}
			lastGood := lastGoodPath("aggregation", "agg-1")
			artifact := "providers/agg-1.yaml"
			if testcase == "concurrent" {
				mainResult := get(main)
				waitStart(false)
				scopedResult := get(scoped)
				waitStart(true)
				release <- struct{}{}
				release <- struct{}{}
				if got := <-mainResult; got != (served{200, "proxies: [public]", ""}) {
					t.Fatalf("main: %+v", got)
				}
				if got := <-scopedResult; got != (served{200, "proxies: [shared-profile]", ""}) {
					t.Fatalf("scoped: %+v", got)
				}
			} else {
				name := lastGood
				if testcase == "published" {
					name = artifact
				}
				if _, err := f.srv.Repo.WriteProfileText(t.Context(), "alpha", name, []byte("main-only")); err != nil {
					t.Fatal(err)
				}
				result := get(scoped)
				waitStart(true)
				select {
				case got := <-result:
					t.Fatalf("scoped request used a main-credential file: %+v", got)
				case <-time.After(50 * time.Millisecond):
				}
				release <- struct{}{}
				if got := <-result; got != (served{200, "proxies: [shared-profile]", ""}) {
					t.Fatalf("scoped: %+v", got)
				}
				other := artifact
				if name == artifact {
					other = lastGood
				}
				otherPath, _ := f.srv.Repo.ProfilePath("alpha", other)
				if _, err := os.Stat(otherPath); !os.IsNotExist(err) {
					t.Fatalf("scoped render created %s: %v", other, err)
				}
				path, _ := f.srv.Repo.ProfilePath("alpha", name)
				if data, err := os.ReadFile(path); err != nil || string(data) != "main-only" {
					t.Fatal("scoped render replaced main file", err)
				}
			}
		})
	}
}
