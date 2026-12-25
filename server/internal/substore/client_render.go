package substore

import (
	"bytes"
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
	"time"

	"gopkg.in/yaml.v3"

	"configflow/internal/convert"
	"configflow/internal/weburl"
	"configflow/internal/yamlx"
)

const (
	// ClientRenderCacheLimit caps the in-memory and on-disk per-node Sub-Store
	// Surge/Loon render cache.
	ClientRenderCacheLimit = 4096
	// ClientRenderFailCooldownSeconds avoids stampeding Sub-Store with serial
	// retries when it is temporarily unreachable or failing.
	ClientRenderFailCooldownSeconds = 15.0
	clientRenderExtVersionTTL       = 300.0
	clientRenderPrewarmTimeout      = 10 * time.Second
	clientRenderBatchSize           = 256
	clientRenderCacheSchema         = 1
	clientRenderCacheFile           = "client_render_cache.json"
	clientPlaceholderPrefix         = "__cf_n_"
	clientPlaceholderSuffix         = "__"
	clientSentinelName              = "__cf_sentinel__"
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
	node   *yamlx.Node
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

func (c *Client) monotonicNow() float64 {
	if c != nil && c.env != nil && c.env.Clock != nil {
		return c.env.Clock.Monotonic()
	}
	return SystemClock.Monotonic()
}

func (c *Client) clientRenderVersion(ctx context.Context, base string, probeExternal bool) string {
	if v := c.nodeConversionVersion(); v != "" {
		return v
	}
	now := c.monotonicNow()
	c.renderMu.Lock()
	cached := c.renderExtVer
	fresh := cached != "" && now < c.renderExtVerUntil
	c.renderMu.Unlock()
	if fresh {
		return "external:" + base + "@" + cached
	}
	if !probeExternal || c.renderBatchFn != nil || ctx == nil || ctx.Err() != nil {
		if cached != "" {
			return "external:" + base + "@" + cached
		}
		return "external:" + base
	}
	c.renderProbeMu.Lock()
	defer c.renderProbeMu.Unlock()
	now = c.monotonicNow()
	c.renderMu.Lock()
	cached = c.renderExtVer
	fresh = cached != "" && now < c.renderExtVerUntil
	c.renderMu.Unlock()
	if fresh {
		return "external:" + base + "@" + cached
	}
	if running := strings.TrimSpace(c.env.FetchRunningVersion(ctx, base, 2)); running != "" {
		c.renderMu.Lock()
		c.renderExtVer = running
		c.renderExtVerUntil = now + clientRenderExtVersionTTL
		c.renderMu.Unlock()
		return "external:" + base + "@" + running
	}
	if cached != "" {
		// Probe failed temporarily; keep last known version until next TTL window.
		c.renderMu.Lock()
		c.renderExtVerUntil = now + ClientRenderFailCooldownSeconds
		c.renderMu.Unlock()
		return "external:" + base + "@" + cached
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
	if c.renderBatchSize <= 0 {
		c.renderBatchSize = clientRenderBatchSize
	}
	if c.renderLoaded && c.renderVersion == version {
		return
	}
	// Fresh load or version switch: clear in-memory entries and check disk for
	// matching version entries while preserving previously recorded targets.
	c.renderCache = newOmap[clientRenderKey, string]()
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

func valueHasClientControlChar(v any) bool {
	switch x := v.(type) {
	case string:
		return convert.HasClientControlChar(x)
	case map[string]any:
		for k, val := range x {
			if convert.HasClientControlChar(k) || valueHasClientControlChar(val) {
				return true
			}
		}
	case []any:
		for _, item := range x {
			if valueHasClientControlChar(item) {
				return true
			}
		}
	}
	return false
}

func canonicalizeProxyForRender(proxy *yamlx.Node) canonicalProxy {
	if proxy == nil {
		return canonicalProxy{}
	}
	rawJSON, err := yamlx.ToJSON(proxy)
	if err != nil {
		return canonicalProxy{}
	}
	dec := json.NewDecoder(bytes.NewReader(rawJSON))
	dec.UseNumber()
	var fields map[string]any
	if err := dec.Decode(&fields); err != nil || fields == nil {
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
	// Proxies carrying CR/LF or other control runes in protocol fields bypass
	// Sub-Store so the Go fallback sanitizes them safely without line splitting.
	if valueHasClientControlChar(fields) {
		return canonicalProxy{}
	}
	// encoding/json sorts all map keys recursively while json.Number preserves
	// exact large-integer spelling without float64 precision loss.
	canonical, err := json.Marshal(fields)
	if err != nil {
		return canonicalProxy{}
	}
	sum := sha256.Sum256(canonical)
	return canonicalProxy{
		name:   name,
		digest: hex.EncodeToString(sum[:]),
		node:   proxy,
		ok:     true,
	}
}

func buildPlaceholderYAML(misses []canonicalProxy) (string, error) {
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: make([]*yaml.Node, 0, len(misses)+1)}
	for i, miss := range misses {
		clone := yamlx.CopyGraph(miss.node)
		clone = yamlx.Resolve(clone)
		if clone == nil || clone.Kind != yaml.MappingNode {
			return "", errors.New("proxy is not a YAML mapping")
		}
		yamlx.Set(clone, "name", yamlx.Str(fmt.Sprintf("%s%d%s", clientPlaceholderPrefix, i, clientPlaceholderSuffix)))
		seq.Content = append(seq.Content, clone)
	}
	// Append a trailing universally-supported HTTP sentinel proxy so line-boundary
	// truncation or empty error responses are unambiguously distinguished from a
	// complete batch whose real proxies were all unsupported by the target client.
	sentinel := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			yamlx.Str("name"), yamlx.Str(clientSentinelName),
			yamlx.Str("type"), yamlx.Str("http"),
			yamlx.Str("server"), yamlx.Str("127.0.0.1"),
			yamlx.Str("port"), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "80"},
		},
	}
	seq.Content = append(seq.Content, sentinel)
	doc := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			yamlx.Str("proxies"),
			seq,
		},
	}
	encoded, err := yaml.Marshal(doc)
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
	sentinelSeen := false
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") {
			continue
		}
		lhs, rhs, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("sub-store returned unrecognized client line: %s", preview(line))
		}
		lhs = strings.TrimSpace(lhs)
		rhs = strings.TrimSpace(rhs)
		if rhs == "" || strings.ContainsAny(rhs, "\r\n") {
			return nil, fmt.Errorf("sub-store returned empty or malformed RHS for %s", preview(lhs))
		}
		if lhs == clientSentinelName {
			if sentinelSeen {
				return nil, errors.New("sub-store returned duplicate sentinel line")
			}
			sentinelSeen = true
			continue
		}
		if sentinelSeen {
			return nil, fmt.Errorf("sub-store returned unexpected line after sentinel: %s", preview(line))
		}
		idx, ok := parseClientPlaceholderIndex(lhs)
		if !ok || idx >= count {
			return nil, fmt.Errorf("sub-store returned unexpected proxy placeholder: %s", preview(lhs))
		}
		if _, dup := results[idx]; dup {
			return nil, fmt.Errorf("sub-store returned duplicate proxy placeholder index %d", idx)
		}
		results[idx] = rhs
	}
	if !sentinelSeen {
		return nil, fmt.Errorf("sub-store response missing completion sentinel (possible truncation): %s", preview(body))
	}
	return results, nil
}

func (c *Client) acquireRenderSem(ctx context.Context) bool {
	if c.renderSem == nil {
		return true
	}
	select {
	case c.renderSem <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Client) releaseRenderSem() {
	if c.renderSem != nil {
		<-c.renderSem
	}
}

func (c *Client) inRenderFailureCooldown() bool {
	c.renderMu.Lock()
	until := c.renderFailUntil
	c.renderMu.Unlock()
	return until > 0 && c.monotonicNow() < until
}

func (c *Client) noteRenderFailure() {
	if c.renderFailCooldown <= 0 {
		return
	}
	until := c.monotonicNow() + c.renderFailCooldown
	c.renderMu.Lock()
	c.renderFailUntil = until
	c.renderMu.Unlock()
}

// RenderClientNodes implements convert.ClientNodeRenderer using Sub-Store with
// per-node canonical caching (in-memory LRU + persistent disk cache). Any
// failure, cancellation, or unavailability returns false for unrendered entries
// so the caller falls back seamlessly to Go SurgeNode/LoonNode.
func (c *Client) RenderClientNodes(ctx context.Context, proxies []*yamlx.Node, target string) ([]string, []bool) {
	ssTarget, ok := subStoreClientTarget(target)
	if !ok || len(proxies) == 0 || !c.canRenderClientNodes() {
		return nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil, nil
	}
	base, err := c.env.BaseURL()
	if err != nil {
		return nil, nil
	}
	// Resolve current Sub-Store version upfront (zero network calls in builtin
	// mode or within the 5-minute TTL for external SUB_STORE_URL; probes once on
	// restart or TTL expiry so upgrades invalidate cached entries even on hits).
	version := c.clientRenderVersion(ctx, base, true)

	items := make([]canonicalProxy, len(proxies))
	for i, p := range proxies {
		items[i] = canonicalizeProxyForRender(p)
	}

	// Fast path: resolve everything already present in memory/disk cache.
	lines, rendered, misses := c.lookupClientRenderCache(version, ssTarget, target, items)
	if len(misses) == 0 {
		return lines, rendered
	}
	if c.inRenderFailureCooldown() {
		return lines, rendered
	}

	// Serialize concurrent cold misses with ctx-aware semaphore so parallel
	// Surge/Loon group requests share one Sub-Store batch instead of stampeding.
	if !c.acquireRenderSem(ctx) {
		return lines, rendered
	}
	defer c.releaseRenderSem()

	if ctx.Err() != nil || c.inRenderFailureCooldown() {
		return lines, rendered
	}
	version = c.clientRenderVersion(ctx, base, true)
	lines, rendered, misses = c.lookupClientRenderCache(version, ssTarget, target, items)
	if len(misses) == 0 {
		return lines, rendered
	}

	renderedMap, err := c.renderClientTargets(ctx, base, []string{ssTarget}, misses)
	if err != nil {
		// Only record global failure cooldown when Sub-Store itself failed; caller
		// cancellation or deadline expiry must not suppress healthy renders.
		if ctx.Err() == nil {
			c.noteRenderFailure()
		}
		clientLog.Warning("Sub-Store 批量渲染客户端节点失败，回退 Go 渲染: " + safeExceptionDetails(err))
		return lines, rendered
	}
	targetResults := renderedMap[ssTarget]
	if targetResults == nil {
		return lines, rendered
	}

	c.renderMu.Lock()
	c.renderFailUntil = 0
	c.ensureRenderCacheLoadedLocked(version)
	c.renderTargets[ssTarget] = true
	for i, miss := range misses {
		rhs := targetResults[i] // "" when Sub-Store explicitly omitted an unsupported protocol
		c.putRenderEntryLocked(clientRenderKey{version: version, target: ssTarget, digest: miss.digest}, rhs)
	}
	diskBytes, diskPath := c.snapshotDiskCacheLocked(version)
	c.renderMu.Unlock()
	persistClientRenderCache(diskPath, diskBytes)

	lines, rendered, _ = c.lookupClientRenderCache(version, ssTarget, target, items)
	return lines, rendered
}

func (c *Client) lookupClientRenderCache(version, ssTarget, clientTarget string, items []canonicalProxy) ([]string, []bool, []canonicalProxy) {
	lines := make([]string, len(items))
	rendered := make([]bool, len(items))
	var misses []canonicalProxy
	seenMiss := map[string]bool{}

	c.renderMu.Lock()
	c.ensureRenderCacheLoadedLocked(version)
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
	return lines, rendered, misses
}

func (c *Client) renderClientTargets(ctx context.Context, base string, targets []string, misses []canonicalProxy) (map[string]map[int]string, error) {
	batchSize := c.renderBatchSize
	if batchSize <= 0 {
		batchSize = clientRenderBatchSize
	}
	out := make(map[string]map[int]string, len(targets))
	for _, t := range targets {
		out[t] = make(map[int]string, len(misses))
	}
	for start := 0; start < len(misses); start += batchSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := min(start+batchSize, len(misses))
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
		defer func() {
			// Detach cancellation with a short deadline so canceled/timed-out
			// renders do not leak temporary subscriptions inside Sub-Store.
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			c.deleteSubscription(cleanupCtx, base, tempName)
		}()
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
// successfully rendered by this instance before.
func (c *Client) HasActiveClientRenderTargets() bool {
	if !c.canRenderClientNodes() {
		return false
	}
	base, err := c.env.BaseURL()
	if err != nil {
		return false
	}
	version := c.clientRenderVersion(context.Background(), base, false)
	c.renderMu.Lock()
	c.ensureRenderCacheLoadedLocked(version)
	active := len(c.renderTargets) > 0
	c.renderMu.Unlock()
	return active
}

// PrewarmClientNodes pre-renders any uncached nodes for Surge/Loon targets that
// this instance has previously rendered. Pure Mihomo instances return
// immediately with zero overhead. Prewarm uses a bounded timeout and ignores
// errors so subscription refresh is never failed.
func (c *Client) PrewarmClientNodes(ctx context.Context, proxies []*yamlx.Node) {
	if len(proxies) == 0 || !c.canRenderClientNodes() {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil || c.inRenderFailureCooldown() {
		return
	}
	if !c.HasActiveClientRenderTargets() {
		return
	}
	base, err := c.env.BaseURL()
	if err != nil {
		return
	}
	prewarmCtx, cancel := context.WithTimeout(ctx, clientRenderPrewarmTimeout)
	defer cancel()

	version := c.clientRenderVersion(prewarmCtx, base, true)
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

	if !c.acquireRenderSem(prewarmCtx) {
		return
	}
	defer c.releaseRenderSem()
	if prewarmCtx.Err() != nil || c.inRenderFailureCooldown() {
		return
	}
	version = c.clientRenderVersion(prewarmCtx, base, true)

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

	renderedMap, err := c.renderClientTargets(prewarmCtx, base, targets, misses)
	if err != nil {
		if prewarmCtx.Err() == nil {
			c.noteRenderFailure()
		}
		clientLog.Warning("Sub-Store 预热客户端节点缓存失败（不影响订阅刷新）: " + safeExceptionDetails(err))
		return
	}

	c.renderMu.Lock()
	c.renderFailUntil = 0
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
