import { describe, expect, it } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { mergeCommonChanges } from '@/lib/oxidnsUpstreamStrategy'
import { values, render, click, input, lastChange } from './helpers/oxidns-common-settings'

const two = { ...values(), local_dns: '192.0.2.1\n192.0.2.2' }

describe('OxiDNS common upstream strategy', () => {
  it('defaults to the existing forward and lets the direct group switch without changing other groups', async () => {
    const wrapper = await render({ values: two })
    await click('DNS 上游')
    expect(document.getElementById('oxi-local_concurrent')).not.toBeNull()
    expect(wrapper.emitted('change')).toBeUndefined()
    await click('负载均衡')
    expect(lastChange(wrapper)).toEqual({ local_strategy: 'round_robin' })
    expect(document.getElementById('oxi-local_concurrent')).toBeNull()
    expect(document.getElementById('oxi-local_strategy')?.textContent).toContain('轮询')
    expect(document.getElementById('oxi-remote_concurrent')).not.toBeNull()
    await click('核心设置')
    await click('填入已验证性能参数')
    expect(lastChange(wrapper)).not.toHaveProperty('local_concurrent')
    await click('DNS 上游')
    await click('并发查询')
    expect(lastChange(wrapper)).toEqual({ local_strategy: 'concurrent' })
    expect((document.getElementById('oxi-local_concurrent') as HTMLInputElement).value).toBe('2')
  })
  it('keeps weights with the address, validates edits and clears inactive errors', async () => {
    const wrapper = await render({ values: { ...two, local_strategy: 'weighted_random', local_weights: [3, 1] } })
    await click('DNS 上游')
    expect(wrapper.text()).toContain('75.0%')
    await wrapper.get('[aria-label="下移直连 DNS第 1 项"]').trigger('click')
    expect(lastChange(wrapper)).toMatchObject({ local_weights: [1, 3] })
    await input('oxi-local_weights-0', '0')
    expect(wrapper.emitted('error')?.at(-1)?.[0]).toContain('权重')
    await input('oxi-local_weights-0', '2')
    expect(lastChange(wrapper)).toEqual({ local_weights: [2, 3] })
    await input('oxi-local_weights-0', '')
    await click('并发查询')
    expect(wrapper.emitted('error')?.at(-1)).toEqual([''])
  })
  it('splits addresses, adds and merges groups without losing per-address options', async () => {
    const original = { ...two, local_strategy: 'weighted_random', local_weights: [2, 3, 4],
      local_dns: '- addr: 192.0.2.1\n  enable_pipeline: false\n- addr: 192.0.2.2\n- addr: 192.0.2.3' }
    const wrapper = await render({ values: original })
    await click('DNS 上游')
    await click('按组分配')
    const groups = [{size: 2, concurrent: 2}, {size: 1, concurrent: 1}]
    expect(lastChange(wrapper)).toEqual({local_dns: original.local_dns, local_groups: groups, local_weights: [1, 1]})
    await click('添加分组')
    expect(wrapper.emitted('error')?.at(-1)?.[0]).toContain('取消')
    await input('oxi-local-new', '192.0.2.4')
    await click('创建')
    expect(lastChange(wrapper)).toMatchObject({local_groups: [...groups, {size: 1, concurrent: 1}], local_weights: [1, 1, 1]})
    await click('合入第 1 组并保留地址')
    expect(lastChange(wrapper)).toMatchObject({local_groups: [{size: 3, concurrent: 2}, groups[1]], local_weights: [2, 1]})
    const saved = lastChange(wrapper) as Record<string, any>
    expect(saved.local_dns).toContain('enable_pipeline: false')
    expect(saved.local_dns).toContain('192.0.2.4')
    await wrapper.setProps({values: {...original, ...saved}})
    expect(wrapper.get('#oxi-local-group-1').attributes('aria-label')).toContain('第 2 组')
    await click('按地址')
    expect(lastChange(wrapper)).toMatchObject({local_groups: [], local_weights: [1, 1, 1, 1]})
    await click('并发查询')
    expect(document.getElementById('oxi-local_concurrent')).not.toBeNull()
  })
  it('does not convert a hand-written chain', async () => {
    const wrapper = await render({ values: two, capabilities: {local_dns: {editable: false}} })
    await click('DNS 上游')
    expect(wrapper.find('[aria-label="直连查询方式"]').exists()).toBe(false)
  })
  it('never sends stale options in rapid edits, retries and conflict replay', () => {
    const a = mergeCommonChanges({ local_concurrent: 2 }, { local_strategy: 'weighted_random', local_weights: [1, 2] })
    expect(a).not.toHaveProperty('local_concurrent')
    expect(mergeCommonChanges(a, { local_strategy: 'concurrent' })).toEqual({ local_strategy: 'concurrent' })
    expect(mergeCommonChanges({ fallback_strategy: 'weighted_random', fallback_weights: [2, 1] }, {fallback_dns: ''})).toEqual({fallback_dns: ''})
  })
  it('shows Hosts format and core EDNS defaults before the first server response', async () => {
    const wrapper = await render()
    expect(document.getElementById('oxi-custom_hosts_format')?.textContent).toContain('域名在前')
    await click('特色功能')
    await wrapper.get('[aria-label="EDNS 选项过滤设置"]').trigger('click')
    await flushPromises()
    await wrapper.get('#oxi-enable-edns_filter').trigger('click')
    expect(lastChange(wrapper)).toEqual({ 'edns_filter.enabled': true })
    expect(document.getElementById('oxi-edns_filter.args.policy')?.textContent).toContain('保留全部')
    expect(document.getElementById('oxi-edns_filter.args.restore_request')?.getAttribute('aria-checked')).toBe('true')
  })
})
