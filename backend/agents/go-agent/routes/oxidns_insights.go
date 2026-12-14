package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

const oxInsightTopLimit = 100

// Only the Agent chooses paths, ranking limits, plugin kind and bucket count.
func oxMonitorParseInsights(raw string) (string, string, url.Values, *oxMonitorError) {
	if len(raw) > 8192 {
		return "", "", nil, oxMonitorBadQuery()
	}
	values, err := url.ParseQuery(raw)
	if err != nil || len(values) != 4 || len(values["view"]) != 1 || !values.Has("recorder") || !values.Has("since_ms") || !values.Has("until_ms") {
		return "", "", nil, oxMonitorBadQuery()
	}
	path := values.Get("view")
	values.Del("view")
	tag, query, parseErr := oxMonitorParseQuery(values.Encode(), false)
	if parseErr != nil || oxMonitorStatsWindow(query, false) != nil {
		return "", "", nil, oxMonitorBadQuery()
	}
	query.Del("limit")
	switch path {
	case "timeline":
		path = "timeseries"
		query.Set("bucket", "auto")
		query.Set("buckets", "64")
	case "matchers":
		path = "plugins"
		query.Set("kind", "matcher")
	case "top_clients", "top_qnames":
		query.Set("limit", strconv.Itoa(oxInsightTopLimit))
	case "latency":
		query.Set("slow_limit", strconv.Itoa(oxInsightTopLimit))
	case "qtype", "rcode":
	default:
		return "", "", nil, oxMonitorBadQuery()
	}
	return tag, path, query, nil
}

func (config *oxMonitorConfig) writeInsights(ctx context.Context, w http.ResponseWriter, client *http.Client, tag, path string, query url.Values) {
	// Like dashboard rankings, a bounded top_clients response can omit
	// clients. The full client selector's sum check does not apply here.
	raw, err := config.fetch(ctx, client, "/api/plugins/"+tag+"/stats/"+path, query, oxMonitorJSONLimit, false)
	if err != nil {
		if err.code == "RECORDER_NOT_CONFIGURED" {
			err = oxMonitorFail(http.StatusConflict, "INSIGHTS_UNAVAILABLE", "Recorder statistics are unavailable")
		}
		oxMonitorWriteError(w, err)
		return
	}
	invalid := oxMonitorFail(http.StatusBadGateway, "INVALID_RESPONSE", "Invalid recorder statistics")
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil || string(doc["ok"]) != "true" {
		oxMonitorWriteError(w, invalid)
		return
	}
	if doc["sample_truncated"] == nil || path == "timeseries" && doc["bucket_ms"] == nil {
		oxMonitorWriteError(w, oxMonitorFail(http.StatusConflict, "INSIGHTS_UNAVAILABLE", "Upgrade the core for recorder statistics"))
		return
	}
	sizeKey := "sample_size"
	if path == "plugins" {
		sizeKey = "query_total"
	}
	var size, limit *uint64
	if json.Unmarshal(doc[sizeKey], &size) != nil || size == nil || *size > oxMonitorClientSampleLimit ||
		json.Unmarshal(doc["sample_limit"], &limit) != nil || limit == nil || *limit != oxMonitorClientSampleLimit {
		oxMonitorWriteError(w, invalid)
		return
	}
	truncated, ok := oxMonitorSampleTruncated(doc["sample_truncated"], *size)
	result := map[string]any{"ok": true, "recorder": tag, "sample_size": *size, "sample_limit": *limit, "sample_truncated": truncated}
	if !ok || !oxInsightScalars(result, doc, "sample_since_ms", "sample_until_ms") {
		oxMonitorWriteError(w, invalid)
		return
	}
	switch path {
	case "timeseries":
		ok = oxInsightScalars(result, doc, "bucket_ms") &&
			oxInsightRows(result, doc, "points", 64, "bucket_ms", "total", "error_count", "no_response_count", "servfail_count", "partial", "avg_ms", "p95_ms")
	case "plugins":
		ok = oxInsightRows(result, doc, "stats", oxMonitorClientSampleLimit, "kind", "tag", "checked", "matched", "query_total")
	case "latency":
		ok = oxInsightScalars(result, doc, "avg_ms", "p50_ms", "p95_ms", "p99_ms", "max_ms") &&
			oxInsightRows(result, doc, "histogram", 7, "lt_ms", "count") &&
			oxInsightRows(result, doc, "slow_top", oxInsightTopLimit, "qname", "count", "avg_ms", "max_ms")
	default:
		rows := oxMonitorClientSampleLimit
		if path == "top_clients" || path == "top_qnames" {
			rows = oxInsightTopLimit
		}
		group, decodeErr := oxDecodeRanking(raw, path == "top_clients", rows)
		ok = decodeErr == nil
		result["rows"] = group.Rows
	}
	if !ok {
		oxMonitorWriteError(w, invalid)
		return
	}
	JsonResponse(w, http.StatusOK, result)
}

// Only forward named scalar values. A nested object under an otherwise
// valid field must never carry diagnostics or extra record fields through.
func oxInsightScalars(out map[string]any, doc map[string]json.RawMessage, keys ...string) bool {
	for _, key := range keys {
		value := doc[key]
		if value == nil || string(value) == "null" {
			switch key {
			case "sample_since_ms", "sample_until_ms", "tag", "lt_ms":
				out[key] = nil
				continue
			}
			return false
		}
		switch key {
		case "kind", "tag", "qname":
			var text string
			if json.Unmarshal(value, &text) != nil || len(text) > 512 || !oxMonitorLiteral(text) {
				return false
			}
			out[key] = text
		case "partial":
			var partial bool
			if json.Unmarshal(value, &partial) != nil {
				return false
			}
			out[key] = partial
		case "avg_ms":
			var avg float64
			if json.Unmarshal(value, &avg) != nil || avg < 0 {
				return false
			}
			out[key] = avg
		default:
			var n uint64
			if json.Unmarshal(value, &n) != nil {
				return false
			}
			out[key] = n
		}
	}
	return true
}

func oxInsightRows(out map[string]any, doc map[string]json.RawMessage, name string, limit int, keys ...string) bool {
	var entries []map[string]json.RawMessage
	if json.Unmarshal(doc[name], &entries) != nil || entries == nil || len(entries) > limit {
		return false
	}
	rows := make([]map[string]any, len(entries))
	for i, row := range entries {
		rows[i] = make(map[string]any, len(keys))
		if row == nil || !oxInsightScalars(rows[i], row, keys...) {
			return false
		}
	}
	out[name] = rows
	return true
}
