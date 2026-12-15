import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, shallowMount, type VueWrapper } from '@vue/test-utils'
import { profileApi } from '@/api'
import { useProfileStore } from '@/stores/profile'
import { confirm, confirmDanger, notify } from '@/lib/feedback'
import { Select } from '@/components/ui/select'
import ProfileAgentBindings from '@/components/ProfileAgentBindings.vue'
import Profiles from '@/views/Profiles.vue'

vi.mock('@/api', () => ({ profileApi: { list: vi.fn(), agentBindings: vi.fn(), rebindAgents: vi.fn(), delete: vi.fn(), setDefault: vi.fn() }, subscriptionApi: {} }))
vi.mock('@/lib/feedback', () => ({ confirm: vi.fn(), confirmDanger: vi.fn(), prompt: vi.fn(), notify: { warning: vi.fn(), error: vi.fn(), success: vi.fn() } }))
const response = (data: any) => ({ data } as any)
const outside = { id: 'outside', name: '外面', is_default: false }
const home = { id: 'home', name: '家里', is_default: true }
const agents = [
  { id: 'proxy', name: '外面代理', host: '192.0.2.1', port: 8080, service_type: 'mihomo' },
  { id: 'dns', name: '外面 DNS', host: '2001:db8::1', port: 8081, service_type: 'oxidns' },
]
const wrappers: VueWrapper[] = []
const button = (wrapper: VueWrapper, text: string) => wrapper.findAll('button').find(item => item.text().includes(text))!
const store = useProfileStore()
async function render(deleting = false) {
  const wrapper = mount(ProfileAgentBindings, { props: { profile: outside, deleteRequested: deleting },
    global: { stubs: { DialogPortal: { template: '<div><slot /></div>' } } }, attachTo: document.body })
  wrappers.push(wrapper)
  await flushPromises()
  return wrapper
}
async function selectTarget(wrapper: VueWrapper) {
  wrapper.getComponent(Select).vm.$emit('update:modelValue', 'home')
  await flushPromises()
}
async function renderPage() {
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false, addEventListener() {}, removeEventListener() {} })))
  const wrapper = shallowMount(Profiles, { global: { renderStubDefaultSlot: true, stubs: { Button: false } } })
  wrappers.push(wrapper)
  await flushPromises()
  return wrapper
}

beforeEach(async () => {
  vi.resetAllMocks()
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} })))
  vi.mocked(profileApi.list).mockResolvedValue(response([{ ...outside, bound_agents: agents }, home]))
  vi.mocked(profileApi.agentBindings).mockResolvedValue(response({ profile: outside, agents }))
  vi.mocked(profileApi.rebindAgents).mockResolvedValue(response({ from_profile: outside, to_profile: home, agents }))
  vi.mocked(confirmDanger).mockResolvedValue(true)
  await store.refreshProfiles()
})
afterEach(() => {
  wrappers.splice(0).forEach(wrapper => wrapper.unmount())
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
})

describe('profile Agent binding editor', () => {
  it('keeps cached profiles visible when reloading fails and recovers on retry', async () => {
    vi.mocked(profileApi.list).mockRejectedValueOnce(new Error('unavailable'))
    const wrapper = mount(Profiles)
    wrappers.push(wrapper)
    await flushPromises()
    expect(wrapper.text()).toContain(home.name)
    expect(wrapper.get('[role="alert"]').text()).toContain('加载配置空间失败')
    expect(notify.error).not.toHaveBeenCalled()
    await wrapper.get('[role="alert"] button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).not.toContain('加载配置空间失败')
  })

  it('lists device names, types and addresses with the exact impact before a target is chosen', async () => {
    const wrapper = await render()
    for (const text of ['外面代理', '外面 DNS', '192.0.2.1:8080', '[2001:db8::1]:8081', 'Mihomo', 'OxiDNS', '发布记录保留', '不会复制到新空间']) {
      expect(wrapper.text()).toContain(text)
    }
    expect(button(wrapper, '解除绑定并改绑').attributes('disabled')).toBeDefined()
    expect(profileApi.rebindAgents).not.toHaveBeenCalled()
  })

  it('moves only the reviewed IDs and shows a persistent result before allowing deletion', async () => {
    const wrapper = await render(true)
    await selectTarget(wrapper)
    await button(wrapper, '解除绑定并改绑').trigger('click')
    await flushPromises()
    expect(profileApi.rebindAgents).toHaveBeenCalledWith('outside', 'home', ['proxy', 'dns'])
    expect(wrapper.emitted('changed')).toHaveLength(1)
    expect(wrapper.text()).toContain('以下 2 个 Agent 已解除与「外面」的绑定，并改绑到「家里」')
    expect(wrapper.text()).toContain('本次未推送配置或重启服务')
    expect(wrapper.text()).toContain('外面 DNS')
    expect(profileApi.delete).not.toHaveBeenCalled()
    await button(wrapper, '继续删除配置空间').trigger('click')
    expect(wrapper.emitted('continue-delete')).toHaveLength(1)
  })

  it('requires refreshing and reviewing after a conflict without showing a success', async () => {
    vi.mocked(profileApi.rebindAgents).mockRejectedValue({ response: { status: 409, data: { message: '外面 DNS 正在发布，请完成后再改绑' } } })
    const wrapper = await render()
    await selectTarget(wrapper)
    await button(wrapper, '解除绑定并改绑').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('外面 DNS 正在发布')
    expect(button(wrapper, '解除绑定并改绑').attributes('disabled')).toBeDefined()
    expect(wrapper.emitted('changed')).toBeUndefined()
    vi.mocked(profileApi.agentBindings).mockResolvedValue(response({ profile: outside, agents: [agents[0]] }))
    await button(wrapper, '刷新绑定列表').trigger('click')
    await flushPromises()
    vi.mocked(profileApi.rebindAgents).mockResolvedValue(response({ from_profile: outside, to_profile: home, agents: [agents[0]] }))
    await button(wrapper, '解除绑定并改绑').trigger('click')
    await flushPromises()
    expect(profileApi.rebindAgents).toHaveBeenLastCalledWith('outside', 'home', ['proxy'])
  })

  it('makes read errors retryable and never treats failure as no bindings', async () => {
    vi.mocked(profileApi.agentBindings).mockRejectedValueOnce(new Error('offline'))
    const wrapper = await render(true)
    expect(wrapper.get('[role="alert"]').text()).toContain('读取 Agent 绑定失败')
    expect(button(wrapper, '继续删除')).toBeUndefined()
    await button(wrapper, '刷新绑定列表').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('外面 DNS')
  })

  it('does not duplicate submission or close while a rebind is pending', async () => {
    let finish!: (value: any) => void
    vi.mocked(profileApi.rebindAgents).mockReturnValue(new Promise(resolve => { finish = resolve }))
    const wrapper = await render()
    await selectTarget(wrapper)
    await button(wrapper, '解除绑定并改绑').trigger('click')
    await button(wrapper, '正在调整绑定').trigger('click')
    expect(profileApi.rebindAgents).toHaveBeenCalledTimes(1)
    expect(button(wrapper, '关闭').attributes('disabled')).toBeDefined()
    finish(response({ from_profile: outside, to_profile: home, agents }))
    await flushPromises()
    expect(button(wrapper, '完成').attributes('disabled')).toBeUndefined()
  })
})

describe('profile deletion binding checks', () => {
  it('opens binding details before any deletion confirmation and can be canceled', async () => {
    const wrapper = await renderPage()
    expect(wrapper.text()).toContain('2 个 Agent 绑定：外面代理、外面 DNS')
    await wrapper.findAll('[aria-label="删除"]')[0]!.trigger('click')
    await flushPromises()
    expect(profileApi.agentBindings).toHaveBeenCalledWith('outside')
    expect(wrapper.getComponent(ProfileAgentBindings).props('deleteRequested')).toBe(true)
    expect(confirmDanger).not.toHaveBeenCalled()
    expect(profileApi.delete).not.toHaveBeenCalled()
    wrapper.getComponent(ProfileAgentBindings).vm.$emit('close')
    await flushPromises()
    expect(wrapper.findComponent(ProfileAgentBindings).exists()).toBe(false)
  })

  it('checks bindings again before continuing and still requires deletion confirmation', async () => {
    const wrapper = await renderPage()
    await wrapper.findAll('[aria-label="删除"]')[0]!.trigger('click')
    await flushPromises()
    vi.mocked(profileApi.agentBindings).mockResolvedValue(response({ profile: outside, agents: [] }))
    vi.mocked(confirmDanger).mockResolvedValueOnce(false)
    wrapper.getComponent(ProfileAgentBindings).vm.$emit('continue-delete')
    await flushPromises()
    expect(profileApi.agentBindings).toHaveBeenCalledTimes(2)
    expect(confirmDanger).toHaveBeenCalledWith(expect.stringContaining('配置链接将失效'), { title: '删除配置空间' })
    expect(profileApi.delete).not.toHaveBeenCalled()
  })

  it('opens fresh binding details if an Agent binds after the initial check', async () => {
    vi.mocked(profileApi.agentBindings).mockResolvedValue(response({ profile: outside, agents: [] }))
    vi.mocked(profileApi.delete).mockRejectedValue({ response: { data: { usages: [{ kind: 'agent', id: 'new' }] } } })
    const wrapper = await renderPage()
    await wrapper.findAll('[aria-label="删除"]')[0]!.trigger('click')
    await flushPromises()
    expect(profileApi.delete).toHaveBeenCalledWith('outside')
    expect(wrapper.getComponent(ProfileAgentBindings).props('profile').id).toBe('outside')
    expect(notify.success).not.toHaveBeenCalled()
  })
})


describe('default profile', () => {
  it('lets another profile become the default after confirming what moves', async () => {
    vi.mocked(confirm).mockResolvedValue(true)
    vi.mocked(profileApi.setDefault).mockResolvedValue(response({ success: true, default_profile_id: 'outside' }))
    const wrapper = await renderPage()
    const actions = wrapper.findAll('[aria-label="设为默认"]')
    // Only the non-default profile offers it.
    expect(actions).toHaveLength(1)
    await actions[0].trigger('click'); await flushPromises()
    expect(vi.mocked(confirm).mock.calls[0][0]).toContain('已绑定的设备保持原配置空间')
    expect(profileApi.setDefault).toHaveBeenCalledWith('outside')
    expect(notify.success).toHaveBeenCalledWith('默认配置空间已改为「外面」')
  })
})

describe('手机配置空间', () => {
  it('展开空间详情不会切换配置，名称、绑定和管理操作均可访问', async () => {
    const wrapper = mount(Profiles, { attachTo: document.body, global: { stubs: { ProfileAccessToken: true } } })
    wrappers.push(wrapper)
    await flushPromises()
    const current = store.activeProfileId.value
    expect(wrapper.text()).toContain('绑定 2 台设备')
    expect(wrapper.find('profile-access-token-stub').exists()).toBe(false)
    const details = wrapper.findAll('button[aria-expanded]').find(b => b.text().startsWith('外面'))!
    expect(details.text()).toContain('配置详情和专属访问令牌')
    expect(details.text()).toContain('绑定 2 台设备')
    await details.trigger('click')
    expect(wrapper.get('profile-access-token-stub').attributes('profileid')).toBe('outside')
    expect(wrapper.text()).toContain('外面代理、外面 DNS')
    expect(store.activeProfileId.value).toBe(current)
    await wrapper.get('input[placeholder="搜索配置"]').setValue('outside')
    expect(wrapper.text()).toContain('1 个配置空间')
    expect(wrapper.find('[aria-label="家里 的更多操作"]').exists()).toBe(false)
    await wrapper.get('[aria-label="外面 的更多操作"]').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    const items = [...document.querySelectorAll<HTMLElement>('[role="menuitem"]')]
    expect(items.map(item => item.textContent?.trim())).toEqual(['编辑', '设为默认', '查看 / 解绑设备', '创建副本', '导出', '删除'])
    items.at(-1)!.click()
    await flushPromises()
    expect(profileApi.agentBindings).toHaveBeenCalledWith('outside')
    expect(wrapper.getComponent(ProfileAgentBindings).props('deleteRequested')).toBe(true)
  })
})
