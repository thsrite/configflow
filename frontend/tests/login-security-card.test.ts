import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import LoginSecurityCard from '@/components/auth/LoginSecurityCard.vue'
import { AUTH_CHANGED_EVENT, authApi } from '@/api/auth'

vi.mock('@/api/auth', async importOriginal => ({ ...(await importOriginal<typeof import('@/api/auth')>()), authApi: { status: vi.fn(), saveAccount: vi.fn(), clearAccount: vi.fn() } }))
vi.mock('@/lib/feedback', () => ({ notify: { success: vi.fn(), error: vi.fn() } }))

let wrapper: VueWrapper | undefined
const changed = vi.fn()
async function open(source: 'env' | 'panel' | 'none') {
  vi.mocked(authApi.status).mockResolvedValue({ data: { authEnabled: source !== 'none', accountSource: source } } as never)
  wrapper = mount(LoginSecurityCard)
  await flushPromises()
  return wrapper
}
const button = (text: string) => wrapper!.findAll('button').find(item => item.text() === text)

beforeEach(() => {
  vi.clearAllMocks()
  localStorage.clear()
  window.addEventListener(AUTH_CHANGED_EVENT, changed)
})
afterEach(() => {
  window.removeEventListener(AUTH_CHANGED_EVENT, changed)
  wrapper?.unmount()
  wrapper = undefined
})

describe('登录与安全', () => {
  it('账号由环境变量管理时只说明，不能修改', async () => {
    const view = await open('env')
    expect(view.text()).toContain('ADMIN_USERNAME')
    expect(view.find('form').exists()).toBe(false)
  })

  it('未开启登录时可以设置账号，保存后保持登录', async () => {
    vi.mocked(authApi.saveAccount).mockResolvedValue({ data: { success: true, token: 't1', username: 'owner', expiresIn: 86400 } } as never)
    const view = await open('none')
    expect(view.text()).toContain('当前未开启登录')
    await view.find('#settings-account-username').setValue('owner')
    await view.find('#settings-account-password').setValue('first-password')
    await view.find('#settings-account-confirmation').setValue('first-password')
    await view.find('form').trigger('submit')
    await flushPromises()
    expect(authApi.saveAccount).toHaveBeenCalledWith({ username: 'owner', password: 'first-password' })
    expect(localStorage.getItem('token')).toBe('t1')
    expect(changed).toHaveBeenCalled()
    expect(view.text()).toContain('已开启登录，用户名 owner')
  })

  it('修改账号需要当前密码', async () => {
    localStorage.setItem('username', 'owner')
    vi.mocked(authApi.saveAccount).mockResolvedValue({ data: { success: true, token: 't2', username: 'owner', expiresIn: 86400 } } as never)
    const view = await open('panel')
    await view.find('#settings-account-password').setValue('second-password')
    await view.find('#settings-account-confirmation').setValue('second-password')
    expect(button('保存修改')!.attributes('disabled')).toBeDefined()
    await view.find('#settings-account-current').setValue('first-password')
    await view.find('form').trigger('submit')
    await flushPromises()
    expect(authApi.saveAccount).toHaveBeenCalledWith({ username: 'owner', password: 'second-password', current_password: 'first-password' })
    expect(localStorage.getItem('token')).toBe('t2')
    expect(view.text()).toContain('configflow reset-password')
    expect(view.text()).toContain('configflow reset-username')
  })

  it('关闭登录需要当前密码，关闭后退出会话', async () => {
    localStorage.setItem('token', 't')
    localStorage.setItem('username', 'owner')
    vi.mocked(authApi.clearAccount).mockResolvedValue({ data: { success: true, message: '' } } as never)
    const view = await open('panel')
    await button('关闭登录')!.trigger('click')
    await view.find('#settings-account-disable').setValue('first-password')
    await view.findAll('form').at(-1)!.trigger('submit')
    await flushPromises()
    expect(authApi.clearAccount).toHaveBeenCalledWith('first-password')
    expect(localStorage.getItem('token')).toBeNull()
    expect(view.text()).toContain('当前未开启登录')
  })
})
