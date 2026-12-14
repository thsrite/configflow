import { expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import MihomoStatsTab from '@/components/mihomo/MihomoStatsTab.vue'
import { mihomoPanelApi } from '@/api'

vi.mock('@/api', () => ({
  mihomoPanelApi: { connections: vi.fn(), proxies: vi.fn() },
  clientToolsApi: { notes: vi.fn() },
  trafficHistoryApi: { get: vi.fn(async () => ({ data: { data: { enabled: true, rows: [] } } })) }
}))

it('历史范围不采样，切回实时后重新建立基线', async () => {
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  vi.useFakeTimers()
  localStorage.setItem('configflow:mihomo-overview:range', '24h')
  vi.mocked(mihomoPanelApi.connections).mockResolvedValue({ data: { data: { connections: [], uploadTotal: 0, downloadTotal: 0 } } } as any)
  const wrapper = mount(MihomoStatsTab, { props: { agentId: 'test' } })
  try {
    await flushPromises()
    await vi.advanceTimersByTimeAsync(4100)
    expect(mihomoPanelApi.connections).not.toHaveBeenCalled()
    await wrapper.findAll('[data-segment]').find(b => b.text() === '实时')!.trigger('click')
    await flushPromises()
    expect(mihomoPanelApi.connections).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(2000)
    expect(mihomoPanelApi.connections).toHaveBeenCalledTimes(2)
    await wrapper.findAll('[data-segment]').find(b => b.text() === '24 小时')!.trigger('click')
    await vi.advanceTimersByTimeAsync(4100)
    expect(mihomoPanelApi.connections).toHaveBeenCalledTimes(2)
  } finally {
    wrapper.unmount()
    localStorage.clear()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  }
})
