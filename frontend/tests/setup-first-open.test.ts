import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AxiosResponse, InternalAxiosRequestConfig } from 'axios'

// The real router and Axios instance; pages are replaced so only the guards run.
vi.mock('@/views/Dashboard.vue', () => ({ default: { render: () => null } }))
vi.mock('@/views/Setup.vue', () => ({ default: { render: () => null } }))
vi.mock('@/views/Subscriptions.vue', () => ({ default: { render: () => null } }))
vi.mock('@/views/Login.vue', () => ({ default: { render: () => null } }))

let setupIndex: unknown
let setupReads = 0

async function freshRouter() {
  // The "first opening" flag lives in the router module: load a new copy per test.
  vi.resetModules()
  const { default: api } = await import('@/api')
  api.defaults.adapter = async (config: InternalAxiosRequestConfig): Promise<AxiosResponse> => {
    if (config.url === '/setup') setupReads++
    const data = config.url === '/auth/status' ? { authEnabled: false, accountSource: 'none' }
      : config.url === '/setup' ? setupIndex : { enabled: true }
    return { config, data, status: 200, statusText: 'OK', headers: {} }
  }
  const { default: router } = await import('@/router')
  return router
}

beforeEach(() => {
  localStorage.clear()
  setupReads = 0
  setupIndex = { sessions: [], suggested: true, subscriptions: [], nodes: [] }
})
afterEach(() => vi.resetModules())

describe('全新安装第一次打开首页进入首次向导', () => {
  it('打开首页时进入向导', async () => {
    const router = await freshRouter()
    await router.push('/')
    expect(router.currentRoute.value.path).toBe('/setup')
  })

  it('跳转只在第一次打开时发生，之后点「数据统计」不再跳', async () => {
    const router = await freshRouter()
    await router.push('/')
    await router.push('/dashboard')
    expect(router.currentRoute.value.path).toBe('/dashboard')
    expect(setupReads).toBe(1)
  })

  it('直接打开其他页面不跳，也不读取向导状态', async () => {
    const router = await freshRouter()
    await router.push('/subscriptions')
    await router.push('/dashboard')
    expect(router.currentRoute.value.path).toBe('/dashboard')
    expect(setupReads).toBe(0)
  })

  it.each([
    ['不再建议（已跳过或已有 Agent）', { sessions: [], suggested: false }],
    ['有未完成的向导', { sessions: [{ id: 's', completed: false, abandoned: false }], suggested: true }],
  ])('%s时留在首页', async (_name, index) => {
    setupIndex = { subscriptions: [], nodes: [], ...index }
    const router = await freshRouter()
    await router.push('/')
    expect(router.currentRoute.value.path).toBe('/dashboard')
  })
})
