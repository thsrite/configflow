import { formatDNSCode, formatDNSType } from '@/types/oxidnsMonitor'
import { CHOICE_LABELS, forwardLabel, isUpstreamValue, ROUTE_LABELS } from './ruleDns'
import { oxidnsPluginCatalog } from './oxidnsSchema'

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

interface MatcherInfo {
  kind: string
  negated?: boolean
  rules?: { name: string; library_id?: string }[]
  values?: string[]
  inline?: number
  files?: number
  action?: string
}

export interface MatcherStats extends InsightSample {
  stats: { tag: string | null; checked: number; matched: number; query_total: number }[]
  matcher_info?: Record<string, MatcherInfo>
  pushed_at?: string
}

const conditionLabels = new Map(oxidnsPluginCatalog.filter(p => p.category === 'matcher').map(p => [p.type, p.label]))
const classes = new Map([['1', 'IN'], ['3', 'CH'], ['4', 'HS'], ['254', 'NONE'], ['255', 'ANY']])
const listLabels = new Map([
  ['qname', '域名列表'], ['cname', 'CNAME 列表'], ['ptr_ip', 'PTR 反向查询网段'],
  ['client_ip', '客户端 IP'], ['resp_ip', '响应 IP'], ['question', '查询问题']
])
const providerLabels = new Map([
  ['adguard_rule', 'AdGuard 过滤'], ['dynamic_domain_set', '动态域名集合'],
  ['geosite', 'GeoSite'], ['geoip', 'GeoIP'], ['watchdog', 'Agent 探活']
])

function conditionName({ kind, values = [], rules = [], inline, files, negated }: MatcherInfo) {
  const list = listLabels.get(kind)
  let name: string
  if (list) {
    const parts = rules.map(rule => rule.name)
    if (inline) parts.push(`${list} ${inline} 条`)
    if (files && !values.length) parts.push(`${list} · ${files} 个文件`)
    if (values.length) {
      const labels = values.map(value => providerLabels.get(value) || value).join(' / ')
      parts.push(providerLabels.has(values[0]) ? labels : list + ' ' + labels)
    }
    name = parts.join('、')
  } else {
    const label = conditionLabels.get(kind)
    if (!label) return ''
    const codes = values.map(value => {
      if (kind === 'qtype') return formatDNSType(value.toUpperCase())
      if (kind === 'qclass') return classes.get(value) || value.toUpperCase()
      if (kind === 'rcode') return formatDNSCode(value)
      return value
    })
    name = [label, codes.join(' / ')].filter(Boolean).join(' ')
  }
  if (negated && kind === 'has_resp') return '尚无响应'
  return negated && name ? '不匹配 · ' + name : name
}

const actions = new Map([
  ...Object.entries(ROUTE_LABELS),
  ['accept', '接受响应'], ['return', '返回上一级'], ['drop_resp', '丢弃响应'],
  ['black_hole nodata', '返回空答案'], ['black_hole refused', ROUTE_LABELS.refused],
  ['black_hole nxdomain', ROUTE_LABELS.nxdomain], ['black_hole null', ROUTE_LABELS.blackhole],
  ['goto remote_dns', ROUTE_LABELS.proxy], ['goto cf_device_direct', ROUTE_LABELS.direct],
  ['goto fallback_dns', forwardLabel('forward_fallback')], ['goto adguard_reject', 'AdGuard 拦截'],
  ['forward', '转发查询']
])

function actionName(action?: string) {
  if (!action) return '—'
  if (isUpstreamValue(action)) return CHOICE_LABELS.upstream
  if (/^\$forward_(local|remote|fallback)$/.test(action)) return forwardLabel(action.slice(1))
  const label = actions.get(action)
  if (label) return label
  if (/^(jump|goto) /.test(action)) return '跳转 ' + action.split(' ')[1]
  if (action.startsWith('reject ')) return '拒绝 · ' + formatDNSCode(action.slice(7))
  if (action.startsWith('$')) return '执行 ' + action.slice(1)
  return '未识别'
}

export function matcherRows(data: MatcherStats) {
  // Sequence tags may contain dots. Keep the original zero-based indices
  // and group sequences in their first observed order.
  const sequences = new Map<string, number>()
  return data.stats.map(row => {
    const tag = row.tag ?? '无标签'
    const parsed = /^qs\.match\.(.+)\.(\d+\.\d+)\.([^.]+)$/.exec(tag)
    const sequence = parsed?.[1] || ''
    const order = parsed?.[2] || '—'
    const short = parsed ? order + '.' + parsed[3] : tag
    if (!sequences.has(sequence)) sequences.set(sequence, sequences.size)
    const info = data.matcher_info?.[tag]
    const name = info && conditionName(info)
    return {
      ...row, sequence, order, short, name: name || short, unknown: !name,
      library: !!info?.rules?.length,
      editId: info?.rules?.length === 1 ? info.rules[0].library_id : undefined,
      action: actionName(info?.action)
    }
  }).sort((a, b) => sequences.get(a.sequence)! - sequences.get(b.sequence)! ||
    a.order.localeCompare(b.order, 'en', { numeric: true }))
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
