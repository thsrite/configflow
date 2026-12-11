package agents

import (
	"configflow/internal/convert"
	"configflow/internal/httpx"
	"configflow/internal/installer"
	"configflow/internal/model"
	"configflow/internal/rulefetch"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sync"
	"time"
)

type coreDownloads struct{ pending sync.Map }

func (h *installerHandler) downloadCore(c *httpx.Ctx) (*httpx.Response, error) {
	name := c.Param("filename")
	for _, release := range installer.CoreReleases {
		for _, asset := range release.Assets {
			if path.Base(asset.URL) != name {
				continue
			}
			file, err := h.cores.cached(c.Context(), h.deps.dataDir(), asset, h.fetchCore)
			if err != nil {
				return failure(502, msgCoreUnavailable), nil
			}
			return httpx.File(httpx.FileOptions{Path: file, MimeType: "application/octet-stream", AsAttachment: true, DownloadName: name})
		}
	}
	return failure(404, "Invalid filename"), nil
}

func (h *installerHandler) fetchCore(ctx context.Context, address string) (io.ReadCloser, error) {
	repository, err := h.deps.repository(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := repository.SystemConfig(ctx)
	if err != nil {
		return nil, err
	}
	return fetchCoreRelease(ctx, address, *settings)
}

func fetchCoreRelease(ctx context.Context, address string, settings model.SystemConfig) (io.ReadCloser, error) {
	address, err := convert.GitHubURL(address, &model.Config{SystemConfig: settings})
	if err != nil {
		return nil, err
	}
	// The release URL already uses the configured mirror.
	settings.GitHubProxyDomain = ""
	response, err := rulefetch.Download(ctx, address, rulefetch.DownloadRequest{Config: &rulefetch.SourceConfig{Settings: settings}, Stream: true, ConnectTimeout: 10 * time.Second, ReadTimeout: 60 * time.Second})
	if err != nil {
		return nil, err
	}
	if response.StatusCode != 200 {
		response.Close()
		return nil, fmt.Errorf("download core: HTTP %d", response.StatusCode)
	}
	return response.Body, nil
}

func (c *coreDownloads) cached(ctx context.Context, root string, asset installer.ReleaseAsset, fetch func(context.Context, string) (io.ReadCloser, error)) (string, error) {
	work := sync.OnceValues(func() (string, error) {
		return cacheCore(ctx, root, asset, fetch)
	})
	shared, joined := c.pending.LoadOrStore(asset.SHA256, work)
	if !joined {
		defer c.pending.Delete(asset.SHA256)
	}
	return shared.(func() (string, error))()
}

func cacheCore(ctx context.Context, root string, asset installer.ReleaseAsset, fetch func(context.Context, string) (io.ReadCloser, error)) (string, error) {
	dir := filepath.Join(root, "core-cache")
	target := filepath.Join(dir, asset.SHA256)
	digest := sha256.New()
	if f, err := os.Open(target); err == nil {
		_, err = io.Copy(digest, f)
		f.Close()
		if err != nil {
			return "", err
		}
		if fmt.Sprintf("%x", digest.Sum(nil)) == asset.SHA256 {
			return target, nil
		}
		if err = os.Remove(target); err != nil {
			return "", err
		}
		digest.Reset()
	} else if !os.IsNotExist(err) {
		return "", err
	}
	body, err := fetch(ctx, asset.URL)
	if err != nil {
		return "", err
	}
	defer body.Close()
	if err = os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(io.MultiWriter(f, digest), body)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if fmt.Sprintf("%x", digest.Sum(nil)) != asset.SHA256 {
		return "", fmt.Errorf("core release SHA256 mismatch")
	}
	if err = os.Rename(f.Name(), target); err != nil {
		return "", err
	}
	return target, nil
}
