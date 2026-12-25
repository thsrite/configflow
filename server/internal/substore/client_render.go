package substore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"configflow/internal/convert"
	"configflow/internal/lifecycle"
	"configflow/internal/weburl"
	"configflow/internal/yamlx"
)

const (
	// ClientRenderCacheLimit caps the in-memory and on-disk per-node Sub-Store
	// Surge/Loon render cache.
	ClientRenderCacheLimit  = 4096
	clientRenderBatchSize   = 256
	clientRenderCacheSchema = 1
	clientRenderCacheFile   = "client_render_cache.json"
	clientPlaceholderPrefix = "__cf_n_"
	clientPlaceholderSuffix = "__"
)

type clientRenderKey struct {
	version string
	target  string
	digest  string
}

type clientRenderDiskCache struct {
	Schema  int               `json:"schema"`
	Version string            `json:"version"`
	Targets []string          `json:"targets,omitempty"`
	Entries map[string]string `json:"entries"`
}

type canonicalProxy struct {
	name   string
	digest string
	fields map[string]any
	ok     bool
}

func subStoreClientTarget(target string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "surge":
		return "Surge", true
	case "loon":
		return "Loon", true
	default:
		return "", false
	}
}

func (c *Client) canRenderClientNodes() bool {
	if c == nil || c.env == nil {
		return false
	}
	if c.renderBatchFn != nil {
		return true
	}
	if c.env.IsBuiltinAvailable() {
		return true
	}
	if c.env.LookupEnv != nil {
		if raw, ok := c.env.LookupEnv("SUB_STORE_URL"); ok && strings.TrimSpace(raw) != "" {
			return true
		}
	}
	return false
}

func (c *Client) clientRenderVersion(base string) string {
	if v := c.nodeConversionVersion(); v != "" {
		return v
	}
	return "external:" + base
}

func (c *Client) clientRenderCachePath() string {
	if c == nil || c.env == nil || c.env.DataDir == nil {
		return ""
	}
	dir := strings.TrimSpace(c.env.DataDir())
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "sub-store", clientRenderCacheFile)
}

func (c *Client) ensureRenderCacheLoadedLocked(version string) {
	if c.renderCache == nil {
		c.renderCache = newOmap[clientRenderKey, string]()
	}
	if c.renderTargets == nil {
		c.renderTargets = map[string]bool{}
	}
	if c.renderLimit <= 0 {
		c.renderLimit = ClientRenderCacheLimit
	}
	if c.renderLoaded && c.renderVersion == version {
		return
	}
	if c.renderLoaded && c.renderVersion != version {
		// Active Sub-Store bundle changed; drop entries rendered by the old version.
		c.renderCache = newOmap[clientRenderKey, string]()
		c.renderVersion = version
		return
	}
	c.renderLoaded = true
	c.renderVersion = version
	path := c.clientRenderCachePath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var disk clientRenderDiskCache
	if json.Unmarshal(data, &disk) != nil {
		return
	}
	if disk.Schema != clientRenderCacheSchema {
		return
	}
	for _, t := range disk.Targets {
		if t == "Surge" || t == "Loon" {
			c.renderTargets[t] = true
		}
	}
	if disk.Version != version {
		return
	}
	for k, rhs := range disk.Entries {
		target, digest, ok := strings.Cut(k, ":")
		if !ok || (target != "Surge" && target != "Loon") || digest == "" {
			continue
		}
		c.putRenderEntryLocked(clientRenderKey{version: version, target: target, digest: digest}, rhs)
	}
}

func (c *Client) putRenderEntryLocked(key clientRenderKey, rhs string) {
	c.renderCache.set(key, rhs)
	c.renderCache.moveToEnd(key)
	for c.renderCache.len() > c.renderLimit {
		c.renderCache.delete(c.renderCache.keys()[0])
	}
}

func (c *Client) snapshotDiskCacheLocked(version string) ([]byte, string) {
	path := c.clientRenderCachePath()
	if path == "" {
		return nil, ""
	}
	targets := make([]string, 0, len(c.renderTargets))
	for t := range c.renderTargets {
		targets = append(targets, t)
	}
	slices.Sort(targets)
	entries := make(map[string]string, c.renderCache.len())
	for _, key := range c.renderCache.keys() {
		if key.version != version {
			continue
		}
		if rhs, ok := c.renderCache.get(key); ok {
			entries[key.target+":"+key.digest] = rhs
		}
	}
	data, err := json.Marshal(clientRenderDiskCache{
		Schema:  clientRenderCacheSchema,
		Version: version,
		Targets: targets,
		Entries: entries,
	})
	if err != nil {
		return nil, ""
	}
	return data, path
}

func persistClientRenderCache(path string, data []byte) {
	if path == "" || len(data) == 0 {
		return
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".client_render_*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
	}
}

func canonicalizeProxyForRender(proxy *yamlx.Node) canonicalProxy {
	if proxy == nil {
		return canonicalProxy{}
	}
	rawJSON, err := yamlx.ToJSON(proxy)
	if err != nil {
		return canonicalProxy{}
	}
	var fields map[string]any
	if err := json.Unmarshal(rawJSON, &fields); err != nil || fields == nil {
		return canonicalProxy{}
	}
	name := "Unnamed"
	if rawName, has := fields["name"]; has {
		if s, ok := rawName.(string); ok {
			name = s
		} else if rawName != nil {
			name = fmt.Sprint(rawName)
		}
	}
	delete(fields, "name")
	// encoding/json sorts all map keys recursively, yielding a deterministic digest
	// independent of YAML field order or node renaming/deduplication.
	canonical, err := json.Marshal(fields)
	if err != nil {
		return canonicalProxy{}
	}
	sum := sha256.Sum256(canonical)
	return canonicalProxy{
		name:   name,
		digest: hex.EncodeToString(sum[:]),
		fields: fields,
		ok:     true,
	}
}

func buildPlaceholderYAML(misses []canonicalProxy) (string, error) {
	items := make([]map[string]any, 0, len(misses))
	for i, miss := range misses {
		entry := make(map[string]any, len(miss.fields)+1)
		for k, v := range miss.fields {
			entry[k] = v
		}
		entry["name"] = fmt.Sprintf("%s%d%s", clientPlaceholderPrefix, i, clientPlaceholderSuffix)
		items = append(items, entry)
	}
	encoded, err := yaml.Marshal(map[string]any{"proxies": items})
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func isHTMLBody(text string) bool {
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(runePrefix(trimmed, 500))
	return strings.HasPrefix(lower, "<!") || strings.HasPrefix(lower, "<html") || strings.Contains(lower, "<head>")
}

func parseClientPlaceholderIndex(lhs string) (int, bool) {
	if !strings.HasPrefix(lhs, clientPlaceholderPrefix) || !strings.HasSuffix(lhs, clientPlaceholderSuffix) {
		return 0, false
	}
	mid := lhs[len(clientPlaceholderPrefix) : len(lhs)-len(clientPlaceholderSuffix)]
	n, err := strconv.Atoi(mid)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func parseSubStoreClientLines(body string, count int) (map[int]string, error) {
	if isHTMLBody(body) || isYAMLResponse(body) {
		return nil, fmt.Errorf("sub-store returned non-client payload: %s", preview(body))
	}
	trimmed := strings.TrimSpace(body)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return nil, fmt.Errorf("sub-store returned JSON payload instead of client lines: %s", preview(body))
	}
	results := make(map[int]string, count)
	unrecognized := 0
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "[") {
			continue
		}
		lhs, rhs, ok := strings.Cut(line, "=")
		if !ok {
			unrecognized++
			continue
		}
		idx, ok := parseClientPlaceholderIndex(strings.TrimSpace(lhs))
		if !ok || idx >= count {
			unrecognized++
			continue
		}
		rhs = strings.TrimSpace(rhs)
		if rhs != "" && !strings.ContainsAny(rhs, "\r\n") {
			results[idx] = rhs
		}
	}
	if len(results) == 0 && unrecognized > 0 {
		return nil, fmt.Errorf("sub-store returned unrecognized client payload: %s", preview(body))
	}
	return results, nil
}

// RenderClientNodes implements convert.ClientNodeRenderer using Sub-Store with
// per-node canonical caching (in-memory LRU + persistent disk cache). Any
// failure or unavailability returns false for unrendered entries so the caller
// falls back seamlessly to Go SurgeNode/LoonNode.
func (c *Client) RenderClientNodes(ctx context.Context, proxies []*yamlx.Node, target string) ([]string, []bool) {
	ssTarget, ok := subStoreClientTarget(target)
	if !ok || len(proxies) == 0 || !c.canRenderClientNodes() {
		return nil, nil
	}
	ctx = lifecycle.Detach(ctx)
	if ctx.Err() != nil {
		return nil, nil
	}
	base, err := c.env.BaseURL()
	if err != nil {
		return nil, nil
	}
	version := c.clientRenderVersion(base)

	items := make([]canonicalProxy, len(proxies))
	for i, p := range proxies {
		items[i] = canonicalizeProxyForRender(p)
	}

	// Fast path: resolve everything already present in memory/disk cache.
	lines, rendered, misses := c.lookupClientRenderCache(version, ssTarget, target, items, true)
	if len(misses) == 0 {
		return lines, rendered
	}

	// Serialize concurrent cold misses so parallel Surge/Loon group requests share
	// one Sub-Store batch conversion instead of stampeding.
	c.renderBatchMu.Lock()
	defer c.renderBatchMu.Unlock()

	if ctx.Err() != nil {
		return lines, rendered
	}
	lines, rendered, misses = c.lookupClientRenderCache(version, ssTarget, target, items, false)
	if len(misses) == 0 {
		return lines, rendered
	}

	renderedMap, err := c.renderClientTargets(ctx, base, []string{ssTarget}, misses)
	if err != nil {
		clientLog.Warning("Sub-Store 批量渲染客户端节点失败，回退 Go 渲染: " + safeExceptionDetails(err))
		return lines, rendered
	}
	targetResults := renderedMap[ssTarget]
	if targetResults == nil {
		return lines, rendered
	}

	var diskBytes []byte
	var diskPath string
	c.renderMu.Lock()
	c.ensureRenderCacheLoadedLocked(version)
	c.renderTargets[ssTarget] = true
	for i, miss := range misses {
		rhs := targetResults[i] // "" if Sub-Store explicitly omitted the unsupported node
		c.putRenderEntryLocked(clientRenderKey{version: version, target: ssTarget, digest: miss.digest}, rhs)
	}
	diskBytes, diskPath = c.snapshotDiskCacheLocked(version)
	c.renderMu.Unlock()
	persistClientRenderCache(diskPath, diskBytes)

	// Re-read final outputs from cache.
	lines, rendered, _ = c.lookupClientRenderCache(version, ssTarget, target, items, false)
	return lines, rendered
}

func (c *Client) lookupClientRenderCache(version, ssTarget, clientTarget string, items []canonicalProxy, recordTarget bool) ([]string, []bool, []canonicalProxy) {
	lines := make([]string, len(items))
	rendered := make([]bool, len(items))
	var misses []canonicalProxy
	seenMiss := map[string]bool{}

	var diskBytes []byte
	var diskPath string

	c.renderMu.Lock()
	c.ensureRenderCacheLoadedLocked(version)
	if recordTarget && !c.renderTargets[ssTarget] {
		c.renderTargets[ssTarget] = true
		diskBytes, diskPath = c.snapshotDiskCacheLocked(version)
	}
	for i, item := range items {
		if !item.ok {
			continue
		}
		key := clientRenderKey{version: version, target: ssTarget, digest: item.digest}
		if rhs, hit := c.renderCache.get(key); hit {
			c.renderCache.moveToEnd(key)
			rendered[i] = true
			if rhs != "" {
				lines[i] = convert.FormatClientProxyLine(item.name, rhs, clientTarget)
			}
			continue
		}
		if !seenMiss[item.digest] {
			seenMiss[item.digest] = true
			misses = append(misses, item)
		}
	}
	c.renderMu.Unlock()

	if len(diskBytes) > 0 {
		persistClientRenderCache(diskPath, diskBytes)
	}
	return lines, rendered, misses
}

func (c *Client) renderClientTargets(ctx context.Context, base string, targets []string, misses []canonicalProxy) (map[string]map[int]string, error) {
	out := make(map[string]map[int]string, len(targets))
	for _, t := range targets {
		out[t] = make(map[int]string, len(misses))
	}
	for start := 0; start < len(misses); start += clientRenderBatchSize {
		end := min(start+clientRenderBatchSize, len(misses))
		chunk := misses[start:end]
		yamlBody, err := buildPlaceholderYAML(chunk)
		if err != nil {
			return nil, err
		}
		chunkBodies, err := c.fetchRenderedTargets(ctx, base, targets, yamlBody)
		if err != nil {
			return nil, err
		}
		for _, t := range targets {
			parsed, err := parseSubStoreClientLines(chunkBodies[t], len(chunk))
			if err != nil {
				return nil, err
			}
			for localIdx, rhs := range parsed {
				out[t][start+localIdx] = rhs
			}
		}
	}
	return out, nil
}

func (c *Client) fetchRenderedTargets(ctx context.Context, base string, targets []string, yamlBody string) (map[string]string, error) {
	if c.renderBatchFn != nil {
		bodies := make(map[string]string, len(targets))
		for _, t := range targets {
			body, err := c.renderBatchFn(ctx, t, yamlBody)
			if err != nil {
				return nil, err
			}
			bodies[t] = body
		}
		return bodies, nil
	}
	if c.runtime == nil {
		return nil, errors.New("substore runtime unavailable")
	}
	tempName := "_cf_tmp_client_render_" + c.env.RandomHex()
	bodies := make(map[string]string, len(targets))
	err := c.runtime.Use(ctx, func(ctx context.Context) error {
		if !c.createSubscription(ctx, base, tempName, "https://example.com", &yamlBody) {
			return fmt.Errorf("sub-store create temp subscription %s failed", tempName)
		}
		defer c.deleteSubscription(ctx, base, tempName)
		for _, t := range targets {
			downloadURL := base + "/download/" + QuotePath(tempName) + "/" + t
			clientLog.Info("Sub-Store 客户端批量渲染: " + weburl.SafeForLog(downloadURL))
			resp, err := c.get(ctx, downloadURL, nil, []Param{{"noFlow", "true"}}, 20)
			if err != nil {
				return err
			}
			bodies[t] = resp.Text()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return bodies, nil
}

// HasActiveClientRenderTargets reports whether Sub-Store client rendering is
// available and at least one client target ("Surge" or "Loon") has been
// previously requested by this instance.
func (c *Client) HasActiveClientRenderTargets() bool {
	if !c.canRenderClientNodes() {
		return false
	}
	base, err := c.env.BaseURL()
	if err != nil {
		return false
	}
	version := c.clientRenderVersion(base)
	c.renderMu.Lock()
	c.ensureRenderCacheLoadedLocked(version)
	active := len(c.renderTargets) > 0
	c.renderMu.Unlock()
	return active
}

// PrewarmClientNodes pre-renders any uncached nodes for Surge/Loon targets that
// this instance has previously served. Pure Mihomo instances (no recorded client
// targets) return immediately with zero overhead. Errors are logged and ignored.
func (c *Client) PrewarmClientNodes(ctx context.Context, proxies []*yamlx.Node) {
	if len(proxies) == 0 || !c.canRenderClientNodes() {
		return
	}
	ctx = lifecycle.Detach(ctx)
	if ctx.Err() != nil {
		return
	}
	base, err := c.env.BaseURL()
	if err != nil {
		return
	}
	version := c.clientRenderVersion(base)

	c.renderMu.Lock()
	c.ensureRenderCacheLoadedLocked(version)
	targets := make([]string, 0, len(c.renderTargets))
	for t := range c.renderTargets {
		targets = append(targets, t)
	}
	c.renderMu.Unlock()
	if len(targets) == 0 {
		return
	}
	slices.Sort(targets)

	items := make([]canonicalProxy, len(proxies))
	for i, p := range proxies {
		items[i] = canonicalizeProxyForRender(p)
	}

	c.renderBatchMu.Lock()
	defer c.renderBatchMu.Unlock()
	if ctx.Err() != nil {
		return
	}

	// Collect the union of uncached proxies across all active targets so one
	// temporary Sub-Store subscription can render Surge and Loon together.
	var misses []canonicalProxy
	seen := map[string]bool{}
	c.renderMu.Lock()
	c.ensureRenderCacheLoadedLocked(version)
	for _, item := range items {
		if !item.ok || seen[item.digest] {
			continue
		}
		missingAny := false
		for _, t := range targets {
			if _, hit := c.renderCache.get(clientRenderKey{version: version, target: t, digest: item.digest}); !hit {
				missingAny = true
				break
			}
		}
		if missingAny {
			seen[item.digest] = true
			misses = append(misses, item)
		}
	}
	c.renderMu.Unlock()
	if len(misses) == 0 {
		return
	}

	renderedMap, err := c.renderClientTargets(ctx, base, targets, misses)
	if err != nil {
		clientLog.Warning("Sub-Store 预热客户端节点缓存失败（不影响订阅刷新）: " + safeExceptionDetails(err))
		return
	}

	c.renderMu.Lock()
	c.ensureRenderCacheLoadedLocked(version)
	for _, t := range targets {
		targetResults := renderedMap[t]
		for i, miss := range misses {
			c.putRenderEntryLocked(clientRenderKey{version: version, target: t, digest: miss.digest}, targetResults[i])
		}
	}
	diskBytes, diskPath := c.snapshotDiskCacheLocked(version)
	c.renderMu.Unlock()
	persistClientRenderCache(diskPath, diskBytes)
}
