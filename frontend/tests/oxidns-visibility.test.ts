import { afterEach, describe, expect, it } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { dumpYaml, loadOxidnsYaml } from '@/lib/yamlText'
import { valueToConfigNode } from '@/lib/oxidnsConfigEditor'
import { oxidnsPluginCatalog } from '@/lib/oxidnsSchema'
import { pluginFormArgs, visibleField } from '@/lib/oxidnsVisibility'
import OxidnsNativeEditor from '@/components/generate/OxidnsNativeEditor.vue'
import OxidnsParameterPicker from '@/components/generate/OxidnsParameterPicker.vue'
import OxidnsConfigNavigation from '@/components/generate/OxidnsConfigNavigation.vue'
import { Select } from '@/components/ui/select'

let wrapper: VueWrapper
afterEach(() => wrapper?.unmount())
async function open(type: string, args: object) {
  wrapper = mount(OxidnsNativeEditor, { props: {
    initialView: 'full', modelValue: dumpYaml({ plugins: [{ tag: 'sample', type, args }] })
  } })
  await navigate('sample')
}
async function navigate(target: string) {
  ;(wrapper.vm as any).showFull(target)
  await flushPromises()
}
async function select(key: string, value: string) {
  const control = wrapper.findAllComponents(Select).find(item => item.find(`[aria-label="插件 1.args.${key} 值"]`).exists())
  expect(control).toBeDefined()
  control!.vm.$emit('update:modelValue', value)
  await flushPromises()
}
const hasField = (key: string) => wrapper.find(`[aria-label="插件 1.args.${key} 值"]`).exists()
const fields = (label: string) => wrapper.findAllComponents(OxidnsParameterPicker)
  .find(item => item.props('label') === label)?.props('fields').map(field => field.key) ?? []
function lastArgs() {
  const yaml = wrapper.emitted('update:modelValue')!.at(-1)![0] as string
  return (loadOxidnsYaml(yaml) as any).plugins[0].args
}

describe('conditional fields in complete OxiDNS parameters', () => {
  it.each([
    ['learn_domain', 'success_only', 'phase', 'after', 'before', true],
    ['learn_domain', 'answer_required', 'phase', 'after', 'before', true],
    ['learn_domain', 'timeout', 'async', false, true, false],
    ['http_request', 'queue_size', 'async', true, false, true],
    ['ros_address_list', 'wait_timeout', 'async', false, true, false],
    ['ros_route', 'wait_timeout', 'async', false, true, false],
    ['upgrade', 'bundle', 'asset', 'auto', 'custom', true],
    ['upgrade', 'webui_dir', 'skip_webui', false, true, true]
  ] as const)('uses %s defaults and explicit settings for %s', (type, key, control, enabled, disabled, initial) => {
    const definition = oxidnsPluginCatalog.find(plugin => plugin.type === type)!
    const shown = (args: object) => visibleField(pluginFormArgs(valueToConfigNode({ args }), definition), key)
    expect(shown({})).toBe(initial)
    expect(shown({ [control]: disabled })).toBe(false)
    expect(shown({ [control]: enabled })).toBe(true)
    expect(visibleField(definition.args, key)).toBe(true)
  })

  it('hides configured values and unavailable add actions together without changing saved data', async () => {
    const args = { phase: 'before', success_only: false, async: true, timeout: '7s', other: 0 }
    await open('learn_domain', args)
    expect(hasField('success_only')).toBe(false)
    expect(hasField('timeout')).toBe(false)
    expect(hasField('other')).toBe(true)
    expect(fields('插件 1.args')).not.toContain('answer_required')
    await select('phase', 'after')
    expect(hasField('success_only')).toBe(true)
    expect(fields('插件 1.args')).toContain('answer_required')
    await select('async', 'false')
    expect(hasField('timeout')).toBe(true)
    await select('async', 'true')
    await select('phase', 'before')
    expect(lastArgs()).toEqual(args)
  })

  it('applies root strategy to both existing and missing weights in each executor and focused entry', async () => {
    const args = { strategy: 'random', executors: [{ exec: 'dns', weight: 5 }, { exec: 'fallback' }] }
    await open('load_balance', args)
    const path = 'plugins[1].args.executors'
    await navigate(path)
    expect(hasField('executors[1].weight')).toBe(false)
    expect(fields('插件 1.args.executors[2]')).not.toContain('weight')
    await navigate(path + '[1]')
    expect(hasField('executors[1].weight')).toBe(false)
    expect(hasField('executors[1].exec')).toBe(true)
    await navigate('sample')
    await select('strategy', 'weighted_random')
    await navigate(path)
    expect(hasField('executors[1].weight')).toBe(true)
    expect(fields('插件 1.args.executors[2]')).toContain('weight')
    await navigate('sample')
    await select('strategy', 'round_robin')
    expect(lastArgs()).toEqual({ ...args, strategy: 'round_robin' })
    await navigate(path)
    expect(hasField('executors[1].weight')).toBe(false)
  })

  it('keeps hidden YAML extensions out of navigation and does not hide similarly named custom fields', async () => {
    await open('http_request', { async: false, queue_size: { extension: 'kept' }, json: { queue_size: 5 } })
    const items = () => JSON.stringify(wrapper.getComponent(OxidnsConfigNavigation).props('items'))
    expect(items()).not.toContain('plugins[1].args.queue_size')
    await navigate('plugins[1].args.json')
    expect(hasField('json.queue_size')).toBe(true)
    await navigate('sample')
    await select('async', 'true')
    expect(items()).toContain('plugins[1].args.queue_size')
    expect(lastArgs().queue_size).toEqual({ extension: 'kept' })
  })
})
