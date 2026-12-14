package monitor

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"configflow/internal/agents"
	"configflow/internal/lifecycle"
)

// CacheEntryRequestLimit bounds a batch of at most 500 opaque cache IDs.
const CacheEntryRequestLimit = 512 << 10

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
	if json.Unmarshal(body, &fields) != nil || json.Unmarshal(body, q, json.RejectUnknownMembers(true)) != nil || !validCacheTag(q.Tag) {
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

// CallCacheEntries exposes just the fixed list and delete operations for one
// registered Agent. Searches use a JSON body to keep DNS names out of URLs.
func CallCacheEntries(ctx context.Context, m Registry, agentID string, deleting bool, body []byte) (any, error) {
	var q cacheEntryRequest
	if len(body) > CacheEntryRequestLimit || !deleting && len(body) > 2048 || !q.valid(body, deleting) {
		return nil, CacheFail("CACHE_SELECTION_INVALID", 400)
	}
	if deleting {
		ctx = lifecycle.Detach(ctx)
	}
	a, err := readDNSAgent(ctx, m, agentID, InsightsAgentVersion, true)
	if err != nil {
		return nil, err
	}
	origin, err := Origin(a)
	if err != nil {
		return nil, err
	}
	header, err := monitorHeaders(a.Token)
	if err != nil || a.Token == "" {
		return nil, unreachable()
	}
	header.Set("Content-Type", "application/json")
	target := origin + "/api/oxidns/cache/entries"
	limit := MaxResponseBytes
	if deleting {
		target += "/delete"
		limit = CacheMaxResponseBytes
	}
	resp, err := m.Client().Do(ctx, agents.Request{Method: "POST", URL: target, Header: header, Body: body,
		Timeout: agents.Pair(3, 12), NoProxy: true, NoRedirects: true, MaxBody: int64(limit)})
	if err != nil {
		return nil, unreachable()
	}
	if resp != nil && resp.StatusCode == 404 {
		return nil, upgradeRequired(InsightsAgentVersion)
	}
	if resp == nil || resp.StatusCode != 200 || resp.BodyError != nil || len(resp.Body) > limit {
		fields, failure := protocolAnswer(resp, limit, CacheFail)
		if failure != nil {
			return nil, failure
		}
		code := fieldText(fields, "code")
		if code == "INVALID_REQUEST" {
			code = "CACHE_SELECTION_INVALID"
		}
		if _, known := CacheMessages[code]; !known {
			return nil, CacheFail("INVALID_RESPONSE", 502)
		}
		status := 502
		switch resp.StatusCode {
		case 400, 409, 503, 504:
			status = resp.StatusCode
		}
		return nil, CacheFail(code, status)
	}
	if deleting {
		var result cacheEntryDeleteResult
		if json.Unmarshal(resp.Body, &result) != nil || !result.OK || result.Deleted == nil || q.IDs != nil && *result.Deleted > uint32(len(q.IDs)) {
			return nil, CacheFail("INVALID_RESPONSE", 502)
		}
		return result, nil
	}
	var page cacheEntryPage
	if json.Unmarshal(resp.Body, &page) != nil || !page.valid(q.Cursor) {
		return nil, CacheFail("INVALID_RESPONSE", 502)
	}
	return page, nil
}
