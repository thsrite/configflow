package routes

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	cacheEntriesPath = "/api/oxidns/cache/entries"
	cacheDeletePath  = cacheEntriesPath + "/delete"
)

// Each Go module validates this wire format independently. Never infer a
// filter deletion from an empty ID list or from the absence of a cursor.
type cacheEntryRequest struct {
	Tag    string            `json:"tag"`
	Cursor string            `json:"cursor,omitempty"`
	Filter *cacheEntryFilter `json:"filter,omitempty"`
	IDs    []string          `json:"ids,omitempty"`
}

type cacheEntryFilter struct {
	QName    string `json:"qname,omitempty"`
	AnswerIP string `json:"answer_ip,omitempty"`
}

var cacheEntryID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func validCacheEntryID(id string) bool {
	return len(id) <= 1024 && cacheEntryID.MatchString(id)
}

func (q *cacheEntryRequest) valid(body []byte, deleting bool) bool {
	var fields map[string]jsontext.Value
	if json.Unmarshal(body, &fields) != nil || json.Unmarshal(body, q, json.RejectUnknownMembers(true)) != nil || !oxMonitorSafeTag(q.Tag) {
		return false
	}
	if raw, ok := fields["filter"]; ok {
		// Never silently drop an empty or null condition from a compound filter.
		var conditions map[string]string
		if q.Filter == nil || json.Unmarshal(raw, &conditions) != nil || len(conditions) == 0 {
			return false
		}
		for _, value := range conditions {
			if value == "" {
				return false
			}
		}
		name := q.Filter.QName
		if len(name) > 253 || name != "" && strings.Trim(name, ".") == "" {
			return false
		}
		if strings.IndexFunc(name, unicode.IsSpace) >= 0 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return false
		}
		if ip := q.Filter.AnswerIP; ip != "" {
			if addr, err := netip.ParseAddr(ip); err != nil || addr.Zone() != "" {
				return false
			}
		}
	}
	_, ids := fields["ids"]
	_, cursor := fields["cursor"]
	if !deleting {
		return !ids && (!cursor || validCacheCursor(q.Cursor))
	}
	if cursor || ids == (q.Filter != nil) {
		return false
	}
	if ids {
		if len(q.IDs) == 0 || len(q.IDs) > 500 {
			return false
		}
		seen := make(map[string]bool, len(q.IDs))
		for _, id := range q.IDs {
			if !validCacheEntryID(id) || seen[id] {
				return false
			}
			seen[id] = true
		}
	}
	return true
}

func validCacheCursor(cursor string) bool {
	n, err := strconv.ParseUint(cursor, 10, 32)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == cursor
}

// Project only the fields displayed by the panel, including within answers.
type cacheEntry struct {
	ID           string  `json:"id"`
	Domain       string  `json:"domain"`
	RecordType   string  `json:"record_type"`
	RCode        string  `json:"rcode"`
	RemainingTTL *uint32 `json:"remaining_ttl"`
	Stale        *bool   `json:"stale"`
	Answers      []struct {
		Type string `json:"rr_type"`
		Text string `json:"payload_text"`
	} `json:"answers_json"`
}

type cacheEntryPage struct {
	OK      bool         `json:"ok"`
	Entries []cacheEntry `json:"entries"`
	Next    *string      `json:"next_cursor"`
	Total   *uint32      `json:"total_entries"`
}

func (page *cacheEntryPage) valid(cursor string) bool {
	if !page.OK || page.Entries == nil || len(page.Entries) > 50 || page.Total == nil || uint32(len(page.Entries)) > *page.Total {
		return false
	}
	if page.Next != nil {
		start, _ := strconv.ParseUint(cursor, 10, 32)
		next, _ := strconv.ParseUint(*page.Next, 10, 32)
		if !validCacheCursor(*page.Next) || next <= start || next > start+50 || next >= uint64(*page.Total) {
			return false
		}
	}
	seen := make(map[string]bool)
	for _, row := range page.Entries {
		if !validCacheEntryID(row.ID) || seen[row.ID] || row.Domain == "" || len(row.Domain) > 1024 ||
			row.RecordType == "" || len(row.RecordType) > 64 || row.RCode == "" || len(row.RCode) > 64 ||
			row.RemainingTTL == nil || row.Stale == nil || row.Answers == nil || len(row.Answers) > 512 {
			return false
		}
		seen[row.ID] = true
		for _, a := range row.Answers {
			if a.Type == "" || len(a.Type) > 64 || len(a.Text) > 65535 {
				return false
			}
		}
	}
	return true
}

type cacheEntryDeleteResult struct {
	OK      bool    `json:"ok"`
	Deleted *uint32 `json:"deleted_entries"`
}

// oxCacheEntries only addresses a cache plugin of this device's deployed
// configuration. Core paths, verbs and credentials never come from the caller.
func oxCacheEntries(w http.ResponseWriter, r *http.Request, cfg *Config) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		oxMonitorWriteError(w, oxMonitorFail(405, "METHOD_NOT_ALLOWED", "Use POST"))
		return
	}
	deleting := r.URL.Path == cacheDeletePath
	limit := int64(2048)
	if deleting {
		limit = 512 << 10
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	var q cacheEntryRequest
	if err != nil || int64(len(body)) > limit || !q.valid(body, deleting) {
		oxMonitorWriteError(w, oxMonitorFail(400, "INVALID_REQUEST", "Invalid cache selection"))
		return
	}
	if deleting {
		release, lockErr := AcquireServiceOperation(cfg)
		if lockErr != nil {
			oxMonitorWriteError(w, oxMonitorFail(409, "SERVICE_BUSY", "A service operation is already running"))
			return
		}
		defer release()
		if deploymentBlocked(cfg) != nil {
			oxMonitorWriteError(w, oxMonitorFail(409, "SERVICE_BUSY", "Complete deployment recovery before deleting entries"))
			return
		}
	}
	config, configErr := loadOxiDNSMonitorConfig(cfg)
	if configErr != nil {
		oxMonitorWriteError(w, configErr)
		return
	}
	if !slices.Contains(config.capabilities.Caches, q.Tag) {
		oxMonitorWriteError(w, oxMonitorFail(409, "CACHE_UNKNOWN", "Unknown cache plugin"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), oxMonitorTimeout)
	defer cancel()
	result, failure := q.callCore(ctx, config, deleting)
	if failure != nil {
		oxMonitorWriteError(w, failure)
		return
	}
	JsonResponse(w, http.StatusOK, result)
}

func (q cacheEntryRequest) callCore(ctx context.Context, config *oxMonitorConfig, deleting bool) (any, *oxMonitorError) {
	client := oxMonitorClient()
	// Older cores may return an unfiltered list with HTTP 200. A user
	// selecting those entries could then delete unrelated answers.
	if (q.Filter != nil && q.Filter.AnswerIP != "") || (deleting && len(q.IDs) != 1) {
		health, err := config.fetch(ctx, client, "/api/health", nil, oxMonitorJSONLimit, true)
		if err != nil {
			return nil, err
		}
		if !oxSupportsV17(health) {
			return nil, oxMonitorFail(409, "CACHE_ENTRIES_UNSUPPORTED", "This cache operation requires OxiDNS 1.7 or newer")
		}
	}
	target := config.endpoint + "/api/plugins/" + q.Tag + "/entries"
	method := http.MethodGet
	var payload []byte
	invalid := oxMonitorFail(502, "INVALID_RESPONSE", "Invalid cache entry response")
	switch {
	case !deleting:
		params := url.Values{"limit": {"50"}}
		if q.Cursor != "" {
			params.Set("cursor", q.Cursor)
		}
		if q.Filter != nil {
			if q.Filter.QName != "" {
				params.Set("qname", q.Filter.QName)
			}
			if q.Filter.AnswerIP != "" {
				params.Set("answer_ip", q.Filter.AnswerIP)
			}
		}
		target += "?" + params.Encode()
	case len(q.IDs) == 1:
		method = http.MethodDelete
		target += "/" + q.IDs[0]
	default:
		method = http.MethodPost
		target += "/delete"
		var err error
		payload, err = json.Marshal(struct {
			IDs    []string          `json:"ids,omitempty"`
			Filter *cacheEntryFilter `json:"filter,omitempty"`
		}{q.IDs, q.Filter})
		if err != nil {
			return nil, oxMonitorFail(400, "INVALID_REQUEST", "Invalid cache selection")
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
	if err != nil {
		return nil, oxMonitorConfigError()
	}
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if config.basicAuth {
		req.SetBasicAuth(config.username, config.password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, oxMonitorRequestError(ctx, err)
	}
	defer resp.Body.Close()
	limit := int64(oxMonitorJSONLimit)
	if deleting || resp.StatusCode != http.StatusOK {
		limit = oxCacheRequestLimit
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, oxMonitorRequestError(ctx, err)
	}
	if int64(len(data)) > limit {
		return nil, invalid
	}
	switch resp.StatusCode {
	case 401, 403:
		return nil, oxMonitorFail(502, "CORE_AUTH_FAILED", "OxiDNS API authentication failed")
	case 404, 405:
		var failure struct {
			Code string `json:"code"`
		}
		if method == http.MethodDelete && resp.StatusCode == 404 && json.Unmarshal(data, &failure) == nil && failure.Code == "cache_entry_not_found" {
			return nil, oxMonitorFail(409, "CACHE_ENTRY_GONE", "This entry no longer exists")
		}
		return nil, oxMonitorFail(409, "CACHE_ENTRIES_UNSUPPORTED", "Cache entry API unavailable")
	case 400:
		return nil, oxMonitorFail(400, "INVALID_REQUEST", "Invalid cache selection")
	case 409:
		return nil, oxMonitorFail(409, "CORE_BUSY", "OxiDNS cache busy")
	case 200:
	default:
		return nil, invalid
	}
	if !deleting {
		var page cacheEntryPage
		if json.Unmarshal(data, &page) != nil || !page.valid(q.Cursor) {
			return nil, invalid
		}
		return page, nil
	}
	if method == http.MethodDelete {
		var single struct {
			OK      bool `json:"ok"`
			Deleted bool `json:"deleted"`
		}
		if json.Unmarshal(data, &single) != nil || !single.OK || !single.Deleted {
			return nil, invalid
		}
		one := uint32(1)
		return cacheEntryDeleteResult{true, &one}, nil
	}
	var result cacheEntryDeleteResult
	if json.Unmarshal(data, &result) != nil || !result.OK || result.Deleted == nil || q.IDs != nil && *result.Deleted > uint32(len(q.IDs)) {
		return nil, invalid
	}
	return result, nil
}
