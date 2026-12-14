import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import { oxidnsCompletions } from '@/lib/oxidnsYamlCompletion'
import OxidnsYamlEditor from '@/components/generate/OxidnsYamlEditor.vue'

function choices(source: string) {
  return oxidnsCompletions(source.replace('|', ''), source.indexOf('|'))?.choices.map(c => c.text) ?? []
}

describe('OxiDNS YAML suggestions', () => {
  it('walks nested plugin arrays, dynamic profiles and inline maps', () => {
    expect(choices('plugins:\n  - type: forward\n    args:\n      upstreams:\n        - dia|')).toContain('dial_addr: ')
    expect(choices('plugins: [{args: {executors: [{wei|}]}, type: load_balance}]')).toContain('weight: ')
    expect(choices('network:\n  outbound:\n    profiles:\n      main:\n        resolver:\n          nameservers:\n            - ad|')).toContain('addr: ')
    expect(choices('plugins:\n- type: sequence\n  args:\n  - ma|')).toContain('matches: ')
    expect(choices('runtime:\n  work|er_threads: 2')).toEqual(['worker_threads'])
  })
  it('offers plugin types and enum values without guessing free text', () => {
    expect(choices('plugins:\n- type: edns_|')).toContain('edns_filter')
    expect(choices('plugins:\n- type: edns_filter\n  args:\n    policy: str|')).toEqual(['strip', 'strip_unknown'])
    expect(choices('plugins:\n- type: edns_filter\n  args:\n    restore_request: f|')).toEqual(['false'])
    expect(choices('plugins:\n- type: hosts\n  args:\n    format: standard\n    fo|')).toEqual([])
    expect(choices('plugins:\n- type: x_custom\n  args:\n    fo|')).toEqual([])
    expect(choices('# runtime: wo|')).toEqual([])
    expect(choices('log:\n  file: /tmp/lo|')).toEqual([])
  })
  it('only changes the selected key, preserving text, comments and focus', async () => {
    const text = 'runtime:\n  wor\n# keep'
    const wrapper = mount(OxidnsYamlEditor, { props: { modelValue: text, invalid: true } })
    const area = wrapper.get('textarea')
    const pos = text.indexOf('wor') + 3
    area.element.setSelectionRange(pos, pos)
    await area.trigger('keydown', { ctrlKey: true, code: 'Space', key: ' ' })
    expect(wrapper.get('[role=option]').text()).toContain('worker_threads')
    await area.trigger('keydown', { key: 'Tab' })
    expect(area.element.value).toBe('runtime:\n  worker_threads: \n# keep')
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([area.element.value])
    wrapper.unmount()
  })
})
