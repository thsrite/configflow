import { afterEach, describe, expect, it } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import OxidnsNativeEditor from '@/components/generate/OxidnsNativeEditor.vue'
import { configNodeToValue, valueToConfigNode } from '@/lib/oxidnsConfigEditor'
import { directInstances, matchesDirectField, writeDirectField } from '@/lib/oxidnsDirectFields'
import { dumpYaml, loadOxidnsYaml } from '@/lib/yamlText'

const upstream = { addr: 'https://example.org/dns-query', timeout: '3s' }
const plugin = { type: 'forward', tag: 'forward_local', args: { upstreams: [upstream], concurrent: 1 } }
const sample = { future: { enabled: false, zero: 0, nil: null }, plugins: [plugin] }

function editor(document: object) {
  const root = valueToConfigNode(document)
  const created = new Set<string>()
  const all = () => directInstances(root, created).flatMap(i => i.fields)
  const write = (path: string, value?: string) => {
    const field = all().find(f => f.path.join('.') === path)
    expect(field, path).toBeDefined()
    return writeDirectField(root, field!, value, created)
  }
  return { all, root, write, read: () => configNodeToValue(root) }
}

describe('complete parameter form, comparison and search', () => {
  it('projects optional fields without writing them and prunes only the empty parents it created', () => {
    const draft = editor(sample)
    const log = 'log.rotation.max_files'
    expect(draft.all().find(f => f.path.join('.') === log)?.node).toBeUndefined()
    expect(draft.read()).toEqual(sample)
    draft.write(log, '0')
    expect(draft.read().log).toEqual({ rotation: { max_files: 0 } })
    draft.write('log.rotation.type', 'daily')
    draft.write(log)
    expect(draft.read().log).toEqual({ rotation: { type: 'daily' } })
    draft.write('log.rotation.type')
    expect(draft.read()).toEqual(sample)
    draft.write('api.http.auth.username', 'sample')
    draft.write('api.http.auth.username')
    expect(draft.read()).toEqual(sample)
    for (const logValue of [{}, { rotation: {} }, { level: 'info', rotation: { type: 'daily' } }]) {
      const initial = { log: logValue }
      const copy = editor(initial)
      copy.write(log, '7')
      copy.write(log)
      expect(copy.read()).toEqual(initial)
    }
  })

  it('retains a deliberate empty string and false, removes the exact field, and protects required values', () => {
    const draft = editor(sample)
    const prefix = 'plugins.0.args.upstreams.0.'
    draft.write(prefix + 'bootstrap', '192.0.2.53:53')
    draft.write(prefix + 'bootstrap', '')
    draft.write(prefix + 'enable_http3', 'false')
    expect(draft.read().plugins[0].args.upstreams[0]).toEqual({ ...upstream, bootstrap: '', enable_http3: false })
    expect(draft.write(prefix + 'addr')).toBe(false)
    draft.write(prefix + 'bootstrap')
    draft.write(prefix + 'enable_http3')
    expect(draft.read()).toEqual(sample)
  })

  it('protects the type of an existing rotation or auth group while allowing a new group to be undone', () => {
    const initial = {
      log: { rotation: { type: 'daily' } },
      api: { http: { listen: ':9199', auth: { type: 'basic', username: 'test', password: 'test' } } },
    }
    const draft = editor(initial)
    for (const [path, value] of [['log.rotation.type', 'daily'], ['api.http.auth.type', 'basic']]) {
      expect(draft.write(path)).toBe(false)
      expect(draft.read()).toEqual(initial)
      const empty = editor(sample)
      expect(empty.write(path, value)).toBe(true)
      expect(empty.write(path)).toBe(true)
      expect(empty.read()).toEqual(sample)
    }
  })

  it('does not replace null, environment placeholders, unknown fields or inactive conditional options', () => {
    const initial = { log: { rotation: null }, runtime: { worker_threads: '${THREADS}' },
      plugins: [{ tag: 'lb', type: 'load_balance', args: { strategy: 'round_robin', executors: [{ exec: 'dns', weight: 4 }] } }] }
    const draft = editor(initial)
    const paths = draft.all().map(f => f.path.join('.'))
    expect(paths).not.toContain('log.rotation.max_files')
    expect(paths).not.toContain('runtime.worker_threads')
    expect(paths).not.toContain('plugins.0.args.executors.0.weight')
    draft.write('plugins.0.args.strategy', 'weighted_random')
    expect(draft.all().find(f => f.key === 'weight')?.node?.scalar).toBe('4')
    draft.write('plugins.0.args.strategy', 'round_robin')
    expect(draft.read()).toEqual(initial)
  })

  it('indexes parameter metadata only and keeps secrets masked', () => {
    const draft = editor({ plugins: [{ tag: 'office', type: 'ros_route', args: { password: 'not searchable' } }] })
    const owner = directInstances(draft.root).find(i => i.code === 'office')!
    const password = owner.fields.find(f => f.key === 'password')!
    expect(password.sensitive).toBe(true)
    expect(matchesDirectField(owner, password, 'not searchable')).toBe(false)
    expect(matchesDirectField(owner, password, 'PASSWORD')).toBe(true)
  })
})

let wrapper: VueWrapper
afterEach(() => wrapper?.unmount())
describe('edits on the shared document', () => {
  const input = (path: string) => wrapper.get('[data-oxi-field="' + path + '"] [data-oxi-input]')
  const search = (value: string) => wrapper.get('[aria-label="搜索全部参数"]').setValue(value)
  const last = () => loadOxidnsYaml(String(wrapper.emitted('update:modelValue')!.at(-1)![0]))
  async function click(label: string) {
    await wrapper.findAll('button').find(button => button.text() === label)!.trigger('click')
    await flushPromises()
  }

  it('updates the targeted instance across views without resetting siblings or losing an invalid draft', async () => {
    const doc = { ...sample, plugins: [plugin, { ...plugin, tag: 'forward_remote' }] }
    wrapper = mount(OxidnsNativeEditor, { props: { initialView: 'full', modelValue: dumpYaml(doc) } })
    await click('DNS 上游')
    expect(wrapper.find('[aria-label="参数布局"]').exists()).toBe(false)
    expect(input('plugins.0.args.concurrent').exists()).toBe(true)
    await search('bootstrap')
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    const path = 'plugins.1.args.upstreams.0.bootstrap'
    await input(path).setValue('192.0.2.10:53')
    await search('引导 DNS')
    expect((input(path).element as HTMLTextAreaElement).value).toBe('192.0.2.10:53')
    await wrapper.get('[data-oxi-field="' + path + '"] button[title^="移除设置"]').trigger('click')
    expect(last()).toEqual(doc)
    await search('forward_remote')
    const pending = wrapper.emitted('update:modelValue')!.length
    await input('plugins.1.args.concurrent').setValue('-')
    await search('')
    expect(wrapper.emitted('update:modelValue')!.length).toBe(pending)
    expect(wrapper.get('[role="alert"]').text()).toContain('数字')
    await click('代理 DNS')
    expect((input('plugins.1.args.concurrent').element as HTMLInputElement).value).toBe('-')
    await input('plugins.1.args.concurrent').setValue('1')
    expect(last()).toEqual(doc)
  })

  it('finds the same labels used by the category tabs and returns to the selected group', async () => {
    const doc = { plugins: [{ type: 'cache', tag: 'lazy_cache', args: { size: 512 } },
      { type: 'cache', tag: 'local_probe_cache', args: { size: 128 } }] }
    wrapper = mount(OxidnsNativeEditor, { props: { initialView: 'full', modelValue: dumpYaml(doc) } })
    await click('缓存')
    await click('国内探测缓存')
    await search('主缓存')
    const results = wrapper.get('[aria-label="参数搜索结果"]')
    expect(results.find('[data-oxi-field="plugins.1.args.size"]').exists()).toBe(false)
    await results.get('[data-oxi-field="plugins.0.args.size"] input').setValue('2048')
    await search('')
    expect((input('plugins.1.args.size').element as HTMLInputElement).value).toBe('128')
    expect(last().plugins.map((item: any) => item.args.size)).toEqual([2048, 128])
  })

  it('keeps focus on a new upstream and preserves siblings when adding and removing it', async () => {
    wrapper = mount(OxidnsNativeEditor, { props: { initialView: 'full', modelValue: dumpYaml(sample) } })
    await click('DNS 上游')
    await wrapper.get('[aria-label="插件 1.args.upstreams 添加条目"]').trigger('click')
    const selector = '[aria-label="插件 1.args.upstreams[2].addr 值"]'
    const next = wrapper.get(selector)
    await next.setValue('1')
    expect(wrapper.get(selector).element).toBe(next.element)
    await next.setValue('192.0.2.7')
    expect(last().plugins[0].args.upstreams).toEqual([upstream, { addr: '192.0.2.7' }])
    await wrapper.get('[aria-label="插件 1.args.upstreams 删除条目 2"]').trigger('click')
    expect(last()).toEqual(sample)
  })

  it('does not leave newly created empty objects after a view change and removal', async () => {
    wrapper = mount(OxidnsNativeEditor, { props: { initialView: 'full', modelValue: dumpYaml(sample) } })
    await search('log.rotation.max_files')
    await input('log.rotation.max_files').setValue('5')
    await click('YAML')
    await click('完整参数')
    await search('')
    await click('日志')
    await wrapper.get('[aria-label="全局参数.log.rotation 就地编辑"]').trigger('click')
    await wrapper.get('[data-oxi-field="log.rotation.max_files"] button[title^="移除设置"]').trigger('click')
    expect(last()).toEqual(sample)
  })
})
