import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { insightBuckets, type InsightTimeline } from '@/lib/oxidnsInsights'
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

describe('OxiDNS insights', () => {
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
    const wrapper = mount(Insights, {
      props: { agentId: 'one', recorder: 'log', recorders: ['log'], instanceId: 'one', collectedAt: new Date(3600000).toISOString() }
    })
    await flushPromises()
    expect(wrapper.text()).toContain('75%')
    expect(wrapper.text()).toContain('66.67%')
    await wrapper.get('[aria-label="查看命中记录 ads"]').trigger('click')
    expect(wrapper.emitted('drill')?.[0]).toEqual([{ matcher_tag: 'ads', since_ms: get.mock.calls[1][1].params.since_ms, until_ms: get.mock.calls[1][1].params.until_ms }])
    await wrapper.setProps({ collectedAt: new Date(3610000).toISOString() })
    expect(get).toHaveBeenCalledTimes(2)
    await wrapper.setProps({ refreshKey: 1 })
    expect(get).toHaveBeenCalledTimes(4)
    await flushPromises()
    wrapper.unmount()
  })
})
