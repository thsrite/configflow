import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { insightBuckets, matcherRows, type InsightTimeline, type MatcherStats } from '@/lib/oxidnsInsights'
import Insights from '@/components/agents/OxiDNSInsights.vue'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/api', () => ({ default: { get } }))

const timeline: InsightTimeline = {
  recorder: 'log', sample_size: 3, sample_limit: 10000, sample_truncated: false,
  sample_since_ms: 1120, sample_until_ms: 3150, bucket_ms: 1000,
  points: [1000, 3000].map((bucket_ms, i) => ({
    bucket_ms, total: i + 1, avg_ms: i ? 10 : 4, p95_ms: 12, error_count: 0,
    servfail_count: i, no_response_count: 0, partial: true
  }))
}

const props = {
  agentId: 'one', recorder: 'log', recorders: ['log'], instanceId: 'one', collectedAt: new Date(3600000).toISOString()
}
const response = (view: string) => {
  const keys: Record<string, string[]> = {
    top_clients: Array.from({ length: 11 }, (_, i) => '192.0.2.' + (i + 1)),
    top_qnames: ['example.test.'], qtype: ['AAAA'], rcode: ['Server Failure', '_ERROR', '_NO_RESPONSE', '_UNKNOWN']
  }
  return { data: {
    ...timeline, sample_truncated: true, rows: keys[view]?.map(key => ({ key, count: 1, share: 1 / 3 })),
    stats: [], p50_ms: 4, p95_ms: 12, p99_ms: 30, max_ms: 30, avg_ms: 10,
    histogram: [{ lt_ms: 10, count: 1 }, { lt_ms: null, count: 2 }],
    slow_top: [{ qname: 'slow.example.', count: 2, avg_ms: 16, max_ms: 30 }]
  } }
}

describe('OxiDNS insights', () => {
  beforeEach(() => {
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    get.mockReset().mockImplementation(async (_path, { params }) => response(params.view))
  })
  afterEach(() => vi.unstubAllGlobals())
  it('keeps empty buckets but skips the truncated prefix, clipping inclusive endpoints', () => {
    const data = { ...timeline, sample_truncated: true }
    const cells = insightBuckets(data, { since_ms: 0, until_ms: 3200 })
    expect(cells.map(c => [c.since_ms, c.until_ms, c.failures])).toEqual([
      [1120, 1999, 0], [2000, 2999, 0], [3000, 3200, 1]
    ])
    expect(cells[1].point).toBeUndefined()
  })

  it('separates event hit rate and query coverage and drills into matching queries only', async () => {
    const fixed = { ...timeline, bucket_ms: 60000, points: [{ ...timeline.points[0], bucket_ms: 0, total: 3 }] }
    get.mockImplementation((_path, { params }) => Promise.resolve({ data: params.view === 'timeline' ? fixed : {
      ...timeline, stats: [{ tag: 'ads', checked: 4, matched: 3, query_total: 2 }]
    } }))
    const wrapper = mount(Insights, { props })
    await flushPromises()
    expect(wrapper.text()).toContain('75%')
    expect(wrapper.text()).toContain('66.67%')
    await wrapper.get('[aria-label="查看命中记录 ads"]').trigger('click')
    expect(wrapper.emitted('drill')?.[0]).toEqual([{ matcher_tag: 'ads', since_ms: get.mock.calls[1][1].params.since_ms, until_ms: get.mock.calls[1][1].params.until_ms }])
    await wrapper.setProps({ collectedAt: new Date(3610000).toISOString() })
    expect(get).toHaveBeenCalledTimes(2)
    await wrapper.setProps({ refreshKey: 1 })
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(4)
    wrapper.unmount()
  })

  it('explains the deployed conditions and orders dotted sequence tags by both indices', () => {
    const cases: [string, string, string][] = [
      ['2.0.qtype', '查询类型 HTTPS / ANY', '返回空答案'],
      ['2.1.qclass', '查询类别 IN', '返回空答案'],
      ['3.0.ptr_ip', 'PTR 反向查询网段 2001:db8::/32', '跳转 reverse'],
      ['4.0.client_ip', '客户端 IP 2 条', '直连 DNS'],
      ['5.0.qname', '域名列表 3 条', '拒绝'],
      ['6.0.has_resp', '尚无响应', '不存在'],
      ['9.1.qname', '9.1.qname', '—'],
      ['10.0.qname', '示例甲、示例乙', '代理 DNS']
    ]
    const tag = (suffix: string) => 'qs.match.branch.test.' + suffix
    const data: MatcherStats = {
      ...timeline, stats: cases.map(([suffix]) => ({ tag: tag(suffix), checked: 2, matched: 1, query_total: 2 })).reverse(),
      matcher_info: {
        [tag('2.0.qtype')]: { kind: 'qtype', values: ['65', '255'], action: 'black_hole nodata' },
        [tag('2.1.qclass')]: { kind: 'qclass', values: ['1'], action: 'black_hole nodata' },
        [tag('3.0.ptr_ip')]: { kind: 'ptr_ip', values: ['2001:db8::/32'], action: 'goto reverse' },
        [tag('4.0.client_ip')]: { kind: 'client_ip', inline: 2, action: '$forward_local' },
        [tag('5.0.qname')]: { kind: 'qname', inline: 3, action: 'refused' },
        [tag('6.0.has_resp')]: { kind: 'has_resp', negated: true, action: 'nxdomain' },
        [tag('10.0.qname')]: { kind: 'qname', rules: [{ name: '示例甲' }, { name: '示例乙' }], action: 'proxy' }
      }
    }
    const rows = matcherRows(data)
    expect(rows.map(row => [row.short, row.name, row.action])).toEqual(cases)
    expect(rows.filter(row => row.unknown).map(row => row.short)).toEqual(['9.1.qname'])
    expect(rows.filter(row => row.library).map(row => row.name)).toEqual(['示例甲、示例乙'])
  })

  it.each(['2026-01-01T00:00:00Z', '1970-01-01T00:00:02Z'])('hides new rules for older samples, including overlapping deployments at %s', async pushed => {
    const tag = 'qs.match.main.7.0.qname'
    const sample = (name: string, pushed_at: string) => ({
      ...timeline, pushed_at, matcher_info: { [tag]: { kind: 'qname', rules: [{ name, library_id: 'id&1' }], action: 'direct' } },
      stats: [{ tag, checked: 4, matched: 2, query_total: 3 }, { tag: 'qs.match.main.9.1.qname', checked: 1, matched: 0, query_total: 1 }]
    })
    get.mockResolvedValueOnce({ data: timeline }).mockResolvedValueOnce({ data: sample('示例甲', pushed) })
      .mockResolvedValueOnce({ data: timeline }).mockResolvedValueOnce({ data: sample('示例乙', '1970-01-01T00:00:00Z') })
    const wrapper = mount(Insights, { props })
    await flushPromises()
    expect(wrapper.text()).toContain('配置已变更')
    expect(wrapper.text()).toContain('7.0.qname')
    expect(wrapper.text()).not.toContain('示例甲')
    expect(wrapper.find('tbody a').exists()).toBe(false)
    expect(wrapper.findAll('tbody button')).toHaveLength(1)
    await wrapper.setProps({ refreshKey: 1 })
    await flushPromises()
    expect(wrapper.text()).not.toContain('配置已变更')
    const row = wrapper.get('tr[title="' + tag + '"]')
    expect(row.text()).toContain('示例乙')
    expect(wrapper.get('.chip-warn').text()).toBe('未识别')
    expect(row.get('.chip').text()).toBe('规则')
    expect(row.get('a').attributes('href')).toBe('/rule-library?rule=id%261&section=settings')
    await row.get('button').trigger('click')
    expect(wrapper.emitted('drill')?.[0][0]).toMatchObject({ matcher_tag: tag })
    wrapper.unmount()
  })

  it('reads just the selected panels, uses each sample boundary, and preserves raw DNS codes', async () => {
    const wrapper = mount(Insights, { props })
    await flushPromises()
    const choose = async (label: string) => {
      await wrapper.findAll('[role=radio]').find(el => el.text() === label)!.trigger('click')
      await flushPromises()
    }
    const drill = async (label: string, filter: object) => {
      await wrapper.get('[aria-label="查看查询记录 ' + label + '"]').trigger('click')
      expect(wrapper.emitted('drill')?.at(-1)).toEqual([{
        since_ms: timeline.sample_since_ms, until_ms: get.mock.calls[0][1].params.until_ms, ...filter
      }])
    }
    await choose('P95 延迟')
    expect(get).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('13 ms')
    await choose('排行')
    expect(wrapper.find('[aria-label="查看查询记录 192.0.2.11"]').exists()).toBe(false)
    await wrapper.get('[aria-label="客户端排行查看更多"]').trigger('click')
    await drill('192.0.2.11', { client_ip: '192.0.2.11' })
    await drill('example.test.', { qname_exact: 'example.test.' })
    await choose('类型与响应')
    await drill('AAAA', { qtype: 'AAAA' })
    await drill('SERVFAIL', { rcode: 'Server Failure' })
    await drill('错误（无响应码）', { rcode_bucket: '_ERROR' })
    await drill('未收到应答', { rcode_bucket: '_NO_RESPONSE' })
    await drill('未知响应', { rcode_bucket: '_UNKNOWN' })
    await choose('延迟与慢查询')
    expect(wrapper.text()).toContain('P99')
    expect(wrapper.text()).toContain('≥ 10')
    await drill('slow.example.', { qname_exact: 'slow.example.' })
    expect(get.mock.calls.map(([, options]) => options.params.view)).toEqual([
      'timeline', 'matchers', 'top_clients', 'top_qnames', 'qtype', 'rcode', 'latency'
    ])
    const { since_ms, until_ms } = get.mock.calls[0][1].params
    for (const [, options] of get.mock.calls) expect(options.params).toMatchObject({ since_ms, until_ms, recorder: 'log' })
    wrapper.unmount()
  })

  it('cancels an obsolete read without scheduling its next view and keeps upgrade guidance visible', async () => {
    const wrapper = mount(Insights, { props })
    await flushPromises()
    let finish!: (value: unknown) => void
    get.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const options = wrapper.findAll('[aria-label="分析项目"] button')
    await options[1].trigger('click')
    const pending = get.mock.lastCall![1]
    expect(pending.params.view).toBe('top_clients')
    get.mockRejectedValueOnce({ response: { data: { code: 'UPGRADE_REQUIRED', message: '请升级 Agent 至 1.9.10-go' } } })
    await options[3].trigger('click')
    expect(pending.signal.aborted).toBe(true)
    finish(response('top_clients'))
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(4)
    expect(wrapper.get('[role=alert]').text()).toContain('1.9.10-go')
    await wrapper.findAll('button').find(el => el.text() === '重试分析')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('慢查询排行')
    expect(wrapper.text()).not.toContain('客户端排行')
    wrapper.unmount()
  })
})
