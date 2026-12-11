package agents

import (
	"configflow/internal/installer"
	"configflow/internal/model"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCoreReleaseMirrorAndCache(t *testing.T) {
	const content = "synthetic release"
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/https://github.com/example/release" {
			t.Errorf("mirror path %s", r.URL.Path)
		}
		fmt.Fprint(w, content)
	}))
	defer upstream.Close()
	fetch := func(ctx context.Context, url string) (io.ReadCloser, error) {
		return fetchCoreRelease(ctx, url, model.SystemConfig{GitHubProxyDomain: upstream.URL})
	}
	asset := installer.ReleaseAsset{URL: "https://github.com/example/release", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}
	var cache coreDownloads
	root := t.TempDir()
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			path, err := cache.cached(t.Context(), root, asset, fetch)
			if err != nil {
				t.Error(err)
				return
			}
			b, err := os.ReadFile(path)
			if err != nil || string(b) != content {
				t.Error("wrong cache contents", err)
			}
		})
	}
	wg.Wait()
	if requests.Load() != 1 {
		t.Fatalf("%d upstream requests", requests.Load())
	}
	cachedPath, err := cache.cached(t.Context(), root, asset, fetch)
	if err != nil || requests.Load() != 1 {
		t.Fatal("cache hit", err, requests.Load())
	}
	if err := os.WriteFile(cachedPath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.cached(t.Context(), root, asset, fetch); err != nil || requests.Load() != 2 {
		t.Fatal("cache repair", err, requests.Load())
	}
	asset.SHA256 = fmt.Sprintf("%x", sha256.Sum256(nil))
	if _, err := cache.cached(t.Context(), root, asset, fetch); err == nil {
		t.Fatal("accepted invalid checksum")
	}
	files, err := os.ReadDir(root + "/core-cache")
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}
