export interface InsightRange { since_ms: number; until_ms: number }

export interface InsightSample {
  recorder: string
  sample_size: number
  sample_limit: number
  sample_truncated: boolean
  sample_since_ms: number | null
  sample_until_ms: number | null
}

interface InsightPoint {
  bucket_ms: number
  total: number
  error_count: number
  no_response_count: number
  servfail_count: number
  avg_ms: number
  p95_ms: number
  partial: boolean
}

export interface InsightTimeline extends InsightSample {
  bucket_ms: number
  points: InsightPoint[]
}

export interface MatcherStats extends InsightSample {
  stats: { tag: string | null; checked: number; matched: number; query_total: number }[]
}

export type BreakdownView = 'top_clients' | 'top_qnames' | 'qtype' | 'rcode'

export interface Breakdown extends InsightSample {
  rows: { key: string; count: number; share: number }[]
}

export interface LatencyStats extends InsightSample {
  avg_ms: number
  p50_ms: number
  p95_ms: number
  p99_ms: number
  max_ms: number
  histogram: { lt_ms: number | null; count: number }[]
  slow_top: { qname: string; count: number; avg_ms: number; max_ms: number }[]
}

export function sampleRange(sample: InsightSample, range: InsightRange) {
  return {
    since_ms: sample.sample_truncated ? sample.sample_since_ms ?? range.since_ms : range.since_ms,
    until_ms: range.until_ms
  }
}

// The recorder omits empty buckets. Leave gaps in the latency line, and
// never fill the part excluded by the core's sample cap with zero traffic.
export function insightBuckets(data: InsightTimeline, range: InsightRange) {
  const { since_ms, until_ms } = sampleRange(data, range)
  const width = data.bucket_ms
  const first = Math.floor(since_ms / width)
  const count = Math.floor(until_ms / width) - first + 1
  if (!(count > 0 && count <= 64)) return []
  const byTime = new Map(data.points.map(p => [p.bucket_ms, p]))
  return Array.from({ length: count }, (_, i) => {
    const start = (first + i) * width
    const point = byTime.get(start)
    return {
      since_ms: Math.max(start, since_ms), until_ms: Math.min(start + width - 1, until_ms),
      point, failures: point ? point.error_count + point.no_response_count + point.servfail_count : 0
    }
  })
}

export function dateInput(ms: number) {
  const date = new Date(ms)
  return new Date(ms - date.getTimezoneOffset() * 60000).toISOString().slice(0, 19)
}

export function timeLabel(ms: number, withDate = true) {
  const date = new Date(ms)
  return (withDate ? dateInput(ms).slice(5, 10) + ' ' : '') + date.toTimeString().slice(0, 8)
}

export function durationLabel(ms: number) {
  if (ms < 60000) return ms / 1000 + ' 秒'
  if (ms < 3600000) return ms / 60000 + ' 分钟'
  return ms / 3600000 + ' 小时'
}

export function coverage(sample: InsightSample) {
  if (!sample.sample_size) return '这个时段没有查询记录。'
  const summary = '实际记录 ' + timeLabel(sample.sample_since_ms!) + ' – ' + timeLabel(sample.sample_until_ms!)
  const count = sample.sample_size.toLocaleString()
  return sample.sample_truncated
    ? summary + ' · 已截断，仅统计最新 ' + count + ' 条。可缩短范围或前移查看更早记录。'
    : summary + ' · 共 ' + count + ' 条'
}

export const sampleTone = (sample: InsightSample) => sample.sample_truncated ? 'text-warning-accent' : 'text-muted-foreground'
