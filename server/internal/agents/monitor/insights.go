package monitor

import (
	"context"
	"strconv"
	"strings"

	"configflow/internal/jsondecode"
	"configflow/internal/model"
)

const insightTopLimit = 100

// Insights contains a bounded sample from one recorder. Each view is
// sampled independently and reports its own bounds.
type Insights struct {
	Success         bool            `json:"success"`
	Recorder        string          `json:"recorder"`
	SampleSize      int64           `json:"sample_size"`
	SampleLimit     int64           `json:"sample_limit"`
	SampleSinceMS   *int64          `json:"sample_since_ms"`
	SampleUntilMS   *int64          `json:"sample_until_ms"`
	SampleTruncated bool            `json:"sample_truncated"`
	BucketMS        int64           `json:"bucket_ms,omitempty"`
	Points          *[]insightPoint `json:"points,omitempty"`
	Stats           *[]matcherStat  `json:"stats,omitempty"`
	Rows            *[]RankingRow   `json:"rows,omitempty"`
	*latencySummary
}

type insightPoint struct {
	BucketMS   *int64   `json:"bucket_ms"`
	Total      int64    `json:"total"`
	Errors     *int64   `json:"error_count"`
	NoResponse *int64   `json:"no_response_count"`
	ServFail   *int64   `json:"servfail_count"`
	Partial    *bool    `json:"partial"`
	AvgMS      *float64 `json:"avg_ms"`
	P95MS      *int64   `json:"p95_ms"`
}

type matcherStat struct {
	Kind       string  `json:"kind"`
	Tag        *string `json:"tag"`
	Checked    *int64  `json:"checked"`
	Matched    *int64  `json:"matched"`
	QueryTotal int64   `json:"query_total"`
}

// ReadInsights reads one fixed statistics view from the selected Agent.
func ReadInsights(ctx context.Context, m Registry, id string, args [][2]string) (*Insights, error) {
	if len(args) != 4 {
		return nil, invalidQuery()
	}
	var bounds query
	view := ""
	for _, arg := range args {
		if arg[0] == "view" {
			view = arg[1]
		} else {
			bounds = append(bounds, arg)
		}
	}
	params, err := ClientParams(bounds)
	recorder, _ := params.get("recorder")
	start, _ := params.get("since_ms")
	end, _ := params.get("until_ms")
	since, _ := strconv.ParseInt(start, 10, 64)
	until, _ := strconv.ParseInt(end, 10, 64)
	if err != nil || recorder == "" || start == "" || until <= since || until-since > RankingWindowMS {
		return nil, invalidQuery()
	}
	var minimum string
	switch view {
	case "timeline", "matchers":
		minimum = InsightsAgentVersion
	case "top_clients", "top_qnames", "qtype", "rcode", "latency":
		minimum = ExtendedInsightsAgentVersion
	default:
		return nil, invalidQuery()
	}
	a, err := readDNSAgent(ctx, m, id, minimum, false)
	if err != nil {
		return nil, err
	}
	fields, err := requestNative(ctx, m, a, "insights", params.set("view", view), minimum)
	if err != nil {
		return nil, err
	}
	invalid := NewError("INVALID_RESPONSE", 0, "")
	size, valid := protocolInt(fields, "sample_size", 0, ClientSampleLimit)
	_, limitOK := protocolInt(fields, "sample_limit", ClientSampleLimit, ClientSampleLimit)
	truncated, flagOK := sampleTruncated(fields, size)
	if !requiredBool(fields, "ok", true) || fieldText(fields, "recorder") != recorder || !valid || !limitOK || !flagOK || truncated == nil {
		return nil, invalid
	}
	result := &Insights{Success: true, Recorder: recorder, SampleSize: size, SampleLimit: ClientSampleLimit, SampleTruncated: *truncated}
	if size > 0 {
		first, firstOK := protocolInt(fields, "sample_since_ms", since, until)
		last, lastOK := protocolInt(fields, "sample_until_ms", first, until)
		if !firstOK || !lastOK {
			return nil, invalid
		}
		result.SampleSinceMS, result.SampleUntilMS = &first, &last
		if *truncated {
			since = first
		}
	}
	switch view {
	case "timeline":
		valid = result.readTimeline(fields, since, until)
	case "matchers":
		valid = result.readMatchers(fields)
	case "latency":
		valid = result.readLatency(fields)
	default:
		valid = result.readRows(fields, view)
	}
	if !valid {
		return nil, invalid
	}
	return result, nil
}

func (s *Insights) readTimeline(fields model.Fields, since, until int64) bool {
	width, ok := protocolInt(fields, "bucket_ms", 1000, RankingWindowMS)
	raw, _ := fields.Get("points")
	var points []insightPoint
	if !ok || until/width-since/width >= 64 || jsondecode.Unmarshal(raw, &points) != nil || points == nil || len(points) > 64 {
		return false
	}
	last, total := int64(-1), int64(0)
	for _, p := range points {
		if p.BucketMS == nil || *p.BucketMS <= last || *p.BucketMS%width != 0 || *p.BucketMS+width <= since || *p.BucketMS > until ||
			p.Total < 1 || p.Total > s.SampleSize || p.Partial == nil ||
			p.AvgMS == nil || *p.AvgMS < 0 || *p.AvgMS > MaxInteger || p.P95MS == nil || *p.P95MS < 0 || *p.P95MS > MaxInteger {
			return false
		}
		remaining := p.Total
		for _, count := range []*int64{p.Errors, p.NoResponse, p.ServFail} {
			if count == nil || *count < 0 || *count > remaining {
				return false
			}
			remaining -= *count
		}
		last, total = *p.BucketMS, total+p.Total
	}
	if total != s.SampleSize || total > 0 && (*points[0].BucketMS != *s.SampleSinceMS/width*width || last != *s.SampleUntilMS/width*width) {
		return false
	}
	s.BucketMS, s.Points = width, &points
	return true
}

func (s *Insights) readMatchers(fields model.Fields) bool {
	raw, _ := fields.Get("stats")
	var stats []matcherStat
	if jsondecode.Unmarshal(raw, &stats) != nil || stats == nil || len(stats) > ClientSampleLimit {
		return false
	}
	seen := map[string]bool{}
	for _, row := range stats {
		if row.Kind != "matcher" || row.QueryTotal < 1 || row.QueryTotal > s.SampleSize ||
			row.Checked == nil || *row.Checked > MaxInteger || row.Matched == nil || *row.Matched < 0 || *row.Matched > *row.Checked {
			return false
		}
		tag := ""
		if row.Tag != nil {
			tag = *row.Tag
			if tag == "" || len(tag) > 512 || runeLen(tag) > 256 || trimText(tag) != tag || hasControl(tag) || strings.ContainsAny(tag, "/?#\\") {
				return false
			}
		}
		if seen[tag] {
			return false
		}
		seen[tag] = true
	}
	s.Stats = &stats
	return true
}

func validInsightName(name string) bool {
	return name != "" && trimText(name) == name && !hasControl(name) && len(name) <= 512
}

func (s *Insights) readRows(fields model.Fields, view string) bool {
	limit := ClientSampleLimit
	if view == "top_clients" || view == "top_qnames" {
		limit = insightTopLimit
	}
	rows, err := decodeRankingRows(fields, s.SampleSize, view == "top_clients", limit)
	if err != nil {
		return false
	}
	total := int64(0)
	for _, row := range rows {
		key := row.Key
		switch view {
		case "top_qnames":
			if !validInsightName(key) {
				return false
			}
		case "qtype":
			if !qtypeRE.MatchString(key) {
				return false
			}
		case "rcode":
			if !rcodeRE.MatchString(key) || trimText(key) != key ||
				strings.HasPrefix(key, "_") && key != "_ERROR" && key != "_NO_RESPONSE" && key != "_UNKNOWN" {
				return false
			}
		}
		total += row.Count
	}
	// Only full, single-valued distributions must account for every request.
	if (view == "rcode" || view == "top_clients" && len(rows) < limit) && total != s.SampleSize {
		return false
	}
	s.Rows = &rows
	return true
}

type latencySummary struct {
	AvgMS     *float64        `json:"avg_ms"`
	P50MS     *int64          `json:"p50_ms"`
	P95MS     *int64          `json:"p95_ms"`
	P99MS     *int64          `json:"p99_ms"`
	MaxMS     *int64          `json:"max_ms"`
	Histogram []latencyBucket `json:"histogram"`
	SlowTop   []slowDomain    `json:"slow_top"`
}

type latencyBucket struct {
	LtMS  *int64 `json:"lt_ms"`
	Count *int64 `json:"count"`
}

type slowDomain struct {
	Qname string   `json:"qname"`
	Count int64    `json:"count"`
	AvgMS *float64 `json:"avg_ms"`
	MaxMS *int64   `json:"max_ms"`
}

func (s *Insights) readLatency(fields model.Fields) bool {
	raw, err := fields.MarshalJSON()
	var summary latencySummary
	if err != nil || jsondecode.Unmarshal(raw, &summary) != nil || summary.AvgMS == nil ||
		summary.SlowTop == nil || len(summary.SlowTop) > insightTopLimit {
		return false
	}
	last := int64(0)
	for _, value := range []*int64{summary.P50MS, summary.P95MS, summary.P99MS, summary.MaxMS} {
		if value == nil || *value < last || *value > MaxInteger {
			return false
		}
		last = *value
	}
	if *summary.AvgMS < 0 || *summary.AvgMS > float64(last) || s.SampleSize == 0 && last != 0 {
		return false
	}
	// OxiDNS v1.7.1 uses exclusive upper bounds and a final open bucket.
	edges := [...]int64{10, 20, 50, 100, 300, 1000}
	if len(summary.Histogram) != len(edges)+1 {
		return false
	}
	remaining := s.SampleSize
	for i, bucket := range summary.Histogram {
		if bucket.Count == nil || *bucket.Count < 0 || *bucket.Count > remaining ||
			i < len(edges) && (bucket.LtMS == nil || *bucket.LtMS != edges[i]) ||
			i == len(edges) && bucket.LtMS != nil {
			return false
		}
		remaining -= *bucket.Count
	}
	if remaining != 0 {
		return false
	}
	seen := map[string]bool{}
	questions := s.SampleSize * 65535
	previous := float64(last)
	for _, row := range summary.SlowTop {
		if !validInsightName(row.Qname) || seen[row.Qname] || row.Count < 1 || row.Count > questions ||
			row.MaxMS == nil || *row.MaxMS > last || row.AvgMS == nil ||
			*row.AvgMS < 0 || *row.AvgMS > float64(*row.MaxMS) || *row.AvgMS > previous {
			return false
		}
		seen[row.Qname] = true
		questions -= row.Count
		previous = *row.AvgMS
	}
	s.latencySummary = &summary
	return true
}
