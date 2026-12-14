package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// Both views require the same explicit, bounded window. Only the Agent
// chooses paths, plugin kind and the number of automatic time buckets.
func oxMonitorParseInsights(raw string) (string, url.Values, *oxMonitorError) {
	if len(raw) > 8192 {
		return "", nil, oxMonitorBadQuery()
	}
	values, err := url.ParseQuery(raw)
	if err != nil || len(values) != 4 || len(values["view"]) != 1 || !values.Has("recorder") || !values.Has("since_ms") || !values.Has("until_ms") {
		return "", nil, oxMonitorBadQuery()
	}
	view := values.Get("view")
	values.Del("view")
	tag, query, parseErr := oxMonitorParseQuery(values.Encode(), false)
	if parseErr != nil || oxMonitorStatsWindow(query, false) != nil {
		return "", nil, oxMonitorBadQuery()
	}
	query.Del("limit")
	switch view {
	case "timeline":
		query.Set("bucket", "auto")
		query.Set("buckets", "64")
	case "matchers":
		query.Set("kind", "matcher")
	default:
		return "", nil, oxMonitorBadQuery()
	}
	return tag, query, nil
}

func (config *oxMonitorConfig) writeInsights(ctx context.Context, w http.ResponseWriter, client *http.Client, tag string, query url.Values) {
	path, rows, size := "timeseries", "points", "sample_size"
	keys := []string{"bucket_ms", "total", "error_count", "no_response_count", "servfail_count", "partial", "avg_ms", "p95_ms"}
	if query.Has("kind") {
		path, rows, size = "plugins", "stats", "query_total"
		keys = []string{"kind", "tag", "checked", "matched", "query_total"}
	}
	raw, err := config.fetch(ctx, client, "/api/plugins/"+tag+"/stats/"+path, query, oxMonitorJSONLimit, true)
	if err != nil {
		if err.code == "RECORDER_NOT_CONFIGURED" {
			err = oxMonitorFail(http.StatusConflict, "INSIGHTS_UNAVAILABLE", "Recorder statistics are unavailable")
		}
		oxMonitorWriteError(w, err)
		return
	}
	var doc map[string]json.RawMessage
	var entries []map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil || json.Unmarshal(doc[rows], &entries) != nil || entries == nil || len(entries) > oxMonitorClientSampleLimit {
		oxMonitorWriteError(w, oxMonitorFail(http.StatusBadGateway, "INVALID_RESPONSE", "Invalid recorder statistics"))
		return
	}
	if doc["sample_truncated"] == nil || path == "timeseries" && doc["bucket_ms"] == nil {
		oxMonitorWriteError(w, oxMonitorFail(http.StatusConflict, "INSIGHTS_UNAVAILABLE", "Upgrade the core for recorder statistics"))
		return
	}
	// Never forward unrelated fields, such as error details or SQL diagnostics.
	for i, row := range entries {
		selected := make(map[string]json.RawMessage, len(keys))
		for _, key := range keys {
			selected[key] = row[key]
		}
		entries[i] = selected
	}
	result := map[string]any{"ok": true, "recorder": tag, rows: entries, "sample_size": doc[size]}
	for _, key := range []string{"sample_since_ms", "sample_until_ms", "sample_limit", "sample_truncated"} {
		result[key] = doc[key]
	}
	if path == "timeseries" {
		result["bucket_ms"] = doc["bucket_ms"]
	}
	JsonResponse(w, http.StatusOK, result)
}
