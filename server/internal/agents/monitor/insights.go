package monitor

import (
	"context"
	"strconv"
	"strings"

	"configflow/internal/jsondecode"
	"configflow/internal/model"
)

// Insights contains a bounded sample from one recorder. The core reads
// timeline and matcher events independently, so each has its own bounds.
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
	if err != nil || recorder == "" || start == "" || until <= since || until-since > RankingWindowMS || view != "timeline" && view != "matchers" {
		return nil, invalidQuery()
	}
	a, err := readDNSAgent(ctx, m, id, InsightsAgentVersion, false)
	if err != nil {
		return nil, err
	}
	fields, err := requestNative(ctx, m, a, "insights", params.set("view", view), InsightsAgentVersion)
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
	if view == "timeline" {
		if !result.readTimeline(fields, since, until) {
			return nil, invalid
		}
	} else if !result.readMatchers(fields) {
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
