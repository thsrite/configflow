import { expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import MihomoOverview from '@/components/mihomo/MihomoOverview.vue'
import { mihomoPanelApi } from '@/api'

vi.mock('@/api', () => ({
  mihomoPanelApi: { connections: vi.fn() },
  clientToolsApi: { notes: vi.fn() }
}))

it.each([false, true])('概览按 flow 字段决定是否读取连接列表，旧版 %s', async legacy => {
  vi.mocked(mihomoPanelApi.connections).mockReset().mockResolvedValue({ data: { data: {
    connections: [], uploadTotal: 1, downloadTotal: 2
  } } } as any)
  const wrapper = mount(MihomoOverview, {
    props: { agentId: 'test' },
    global: { stubs: { LiveFlow: true, MihomoRuleHitsCard: true, MihomoLatencyCard: true, Sparkline: true } }
  })
  try {
    wrapper.getComponent({ name: 'LiveFlow' }).vm.$emit('sample', 'test', {
      connections: 17, paths: [], ...(legacy ? {} : { uploadTotal: 0, downloadTotal: 2, memory: 3 })
    })
    await flushPromises()
    expect(mihomoPanelApi.connections).toHaveBeenCalledTimes(legacy ? 1 : 0)
    if (!legacy) expect(wrapper.text()).toContain('17')
  } finally {
    wrapper.unmount()
  }
})
