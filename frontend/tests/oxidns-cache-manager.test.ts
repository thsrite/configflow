import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import api from '@/api'
import { confirm, notify } from '@/lib/feedback'
import OxiDNSCacheManager from '@/components/agents/OxiDNSCacheManager.vue'

vi.mock('@/api', () => ({ default: { get: vi.fn(), post: vi.fn() } }))
vi.mock('@/lib/feedback', () => ({ confirm: vi.fn(), notify: { success: vi.fn(), error: vi.fn() } }))

const path = '/agents/one/oxidns/cache/entries'
const entry = (id: string) => ({
  id, domain: id + '.example.org', record_type: 'AAAA', rcode: 'NOERROR', remaining_ttl: 12, stale: false,
  answers_json: [{ rr_type: 'AAAA', payload_text: '2001:db8::1' }],
})
const page = (ids: string[], next: string | null) => ({
  data: { ok: true, entries: ids.map(entry), next_cursor: next, total_entries: 4 },
})
let wrapper: VueWrapper
async function render() {
  wrapper = mount(OxiDNSCacheManager, { attachTo: document.body, props: { agentId: 'one', deviceName: '客厅 DNS' } })
  await flushPromises()
}
const button = (text: string) => wrapper.findAll('button').find(el => el.text().includes(text))!
async function search() {
  await wrapper.get('input[placeholder="例如 example"]').setValue(' example ')
  await wrapper.get('input[placeholder="IPv4 或 IPv6"]').setValue('2001:db8::1')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
}
beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(api.get).mockResolvedValue({ data: { caches: ['probe', 'other'] } } as any)
  vi.mocked(api.post).mockImplementation(async (url, body: any) => {
    if (url.endsWith('/delete')) return { data: { ok: true, deleted_entries: 1 } } as any
    return (body.cursor ? page(['b', 'c'], null) : page(['a', 'b'], '2')) as any
  })
  vi.mocked(confirm).mockResolvedValue(true)
})
afterEach(() => { wrapper.unmount(); document.body.innerHTML = '' })

describe('OxiDNS cache manager', () => {
  it('deduplicates moving pages and deletes only IDs selected from loaded entries', async () => {
    await render()
    expect(wrapper.text()).not.toContain('选择全部筛选结果')
    await wrapper.get('[aria-label="选择 a.example.org AAAA"]').trigger('click')
    await button('加载更多').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenLastCalledWith(path, { tag: 'probe', cursor: '2' }, { signal: expect.any(AbortSignal) })
    expect(wrapper.findAll('tbody tr')).toHaveLength(3)
    expect(wrapper.text()).toContain('已选 1 条')
    await wrapper.get('[aria-label="全选已加载"]').trigger('click')
    await button('删除所选').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith(path + '/delete', { tag: 'probe', ids: ['a', 'b', 'c'] })
    expect(notify.success).toHaveBeenCalledWith('已删除 1 条缓存', '客厅 DNS · probe')
    expect(wrapper.emitted('changed')).toEqual([['one']])
    expect(wrapper.text()).toContain('已选 0 条')
  })

  it('requires explicit selection and confirmation for all matching entries including unloaded rows', async () => {
    await render()
    await search()
    const filter = { qname: 'example', answer_ip: '2001:db8::1' }
    expect(api.post).toHaveBeenLastCalledWith(path, { tag: 'probe', filter }, { signal: expect.any(AbortSignal) })
    await button('选择全部筛选结果').trigger('click')
    expect(wrapper.text()).toContain('已选 4 条')
    vi.mocked(confirm).mockResolvedValueOnce(false)
    await button('删除所选').trigger('click')
    await flushPromises()
    expect(vi.mocked(confirm).mock.calls[0][0]).toMatch(/客厅 DNS.*probe.*example.*2001:db8::1.*未加载.*4/)
    expect(api.post).toHaveBeenCalledTimes(2)
    await button('删除所选').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith(path + '/delete', { tag: 'probe', filter })
  })

  it('does not apply stale filters or pending confirmations after a device change', async () => {
    await render()
    await search()
    await button('选择全部筛选结果').trigger('click')
    await wrapper.get('input[placeholder="例如 example"]').setValue('other')
    await flushPromises()
    expect(button('删除所选').attributes('disabled')).toBeDefined()
    await button('重置').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('已选 0 条')
    let accept!: (value: boolean) => void
    vi.mocked(confirm).mockImplementationOnce(() => new Promise(resolve => { accept = resolve }))
    await wrapper.get('[aria-label="删除 a.example.org AAAA"]').trigger('click')
    await wrapper.setProps({ agentId: 'two', deviceName: '书房 DNS' })
    accept(true)
    await flushPromises()
    expect(vi.mocked(api.post).mock.calls.some(([url]) => url.endsWith('/delete'))).toBe(false)
  })

  it('single delete uses just that ID, even while all matching results are selected', async () => {
    await render()
    await search()
    await button('选择全部筛选结果').trigger('click')
    await wrapper.get('[aria-label="删除 b.example.org AAAA"]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith(path + '/delete', { tag: 'probe', ids: ['b'] })
  })

  it('shows a version hint and recovers after refresh', async () => {
    vi.mocked(api.post).mockRejectedValueOnce({ response: { data: { message: '请升级 OxiDNS 至 1.7.1' } } })
    await render()
    expect(wrapper.get('[role="alert"]').text()).toContain('请升级 OxiDNS 至 1.7.1')
    await wrapper.setProps({ refreshKey: 1 })
    await flushPromises()
    expect(wrapper.text()).toContain('a.example.org')
    expect(wrapper.text()).not.toContain('请升级')
  })
})

it('aborts the read on cancel, ignores late results and permits retry', async () => {
  let resolve!: (response: any) => void
  vi.mocked(api.post).mockImplementationOnce(() => new Promise(done => { resolve = done }))
  await render()
  const signal = vi.mocked(api.post).mock.calls[0][2]?.signal
  expect(signal?.aborted).toBe(false)
  await button('取消查询').trigger('click')
  expect(signal?.aborted).toBe(true)
  await button('重新查询').trigger('click')
  await flushPromises()
  resolve(page(['stale'], null))
  await flushPromises()
  expect(wrapper.text()).not.toContain('stale.example.org')
  expect(wrapper.text()).toContain('a.example.org')
})

it('cancels instance discovery when leaving the page', async () => {
  vi.mocked(api.get).mockImplementationOnce(() => new Promise(() => {}))
  await render()
  const signal = vi.mocked(api.get).mock.calls[0][1]?.signal
  wrapper.unmount()
  expect(signal?.aborted).toBe(true)
})
