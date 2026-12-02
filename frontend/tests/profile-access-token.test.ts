import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, shallowMount } from '@vue/test-utils'
import { defineComponent } from 'vue'
import api, { profileApi } from '@/api'
import ProfileAccessToken from '@/components/ProfileAccessToken.vue'
import RadioChips from '@/components/common/RadioChips.vue'
import Generate from '@/views/Generate.vue'
import * as clipboard from '@/lib/clipboard'
import * as feedback from '@/lib/feedback'
import { setActiveProfileId } from '@/profileContext'

vi.mock('@/router', () => ({ default: { currentRoute: { value: { query: {} } } } }))

const originalAdapter = api.defaults.adapter
afterEach(() => {
  api.defaults.adapter = originalAdapter
  vi.restoreAllMocks()
})

describe('配置空间的专属访问令牌', () => {
  it('生成并复制令牌，只在确认后轮换或清除当前空间的令牌', async () => {
    const id = 'synthetic-profile'
    vi.spyOn(profileApi, 'accessToken').mockResolvedValue({ data: { access_token: '' } } as any)
    const generate = vi.spyOn(profileApi, 'generateAccessToken')
      .mockResolvedValueOnce({ data: { access_token: 'synthetic-first' } } as any)
      .mockResolvedValueOnce({ data: { access_token: 'synthetic-second' } } as any)
    const clear = vi.spyOn(profileApi, 'clearAccessToken').mockResolvedValue({ data: { access_token: '' } } as any)
    const confirm = vi.spyOn(feedback, 'confirmDanger').mockResolvedValue(false)
    const copy = vi.spyOn(clipboard, 'copyText').mockResolvedValue()
    vi.spyOn(feedback.notify, 'success').mockImplementation(() => 0)
    const card = mount(ProfileAccessToken, { props: { profileId: id, profileName: '演示空间' } })
    const click = async (name: string) => {
      await card.findAll('button').find(button => button.text() === name)!.trigger('click')
      await flushPromises()
    }
    try {
      await flushPromises()
      expect(profileApi.accessToken).toHaveBeenCalledWith(id)
      expect(card.text()).toContain('未开启登录且未设置主令牌')
      await click('生成令牌')
      expect(generate).toHaveBeenCalledExactlyOnceWith(id)
      expect(card.text()).toContain('已设置')
      await click('复制令牌')
      expect(copy).toHaveBeenLastCalledWith('synthetic-first')
      await click('重新生成')
      expect(generate).toHaveBeenCalledTimes(1)
      expect(confirm.mock.calls.at(-1)?.[0]).toContain('旧专属令牌的链接将失效')
      confirm.mockResolvedValueOnce(true)
      await click('重新生成')
      await click('复制令牌')
      expect(copy).toHaveBeenLastCalledWith('synthetic-second')
      await click('清除')
      expect(clear).not.toHaveBeenCalled()
      confirm.mockResolvedValueOnce(true)
      await click('清除')
      expect(clear).toHaveBeenCalledExactlyOnceWith(id)
      expect(card.text()).toContain('未设置')
    } finally {
      card.unmount()
    }
  })

  const studio = defineComponent({
    name: 'GenerateStudio', props: ['targets'], emits: ['copy'],
    template: '<div><slot name="link-token"/><button v-for="t in targets" @click="$emit(\'copy\', t.url, t.title)">{{t.urlDisplay}}</button></div>',
  })

  it.each([false, true])('根据空间是否有令牌显示链接选择（%s）', async hasProfileToken => {
    setActiveProfileId('synthetic-profile')
    const main = 'synthetic main/token'
    const share = 'synthetic-profile-token'
    api.defaults.adapter = async config => ({
      config, status: 200, statusText: 'OK', headers: {},
      data: config.url === '/config-token' ? { config_token: main }
        : config.url?.endsWith('/access-token') ? { access_token: hasProfileToken ? share : '' }
          : { server_domain: 'https://panel.example.com' },
    })
    const copy = vi.spyOn(clipboard, 'copyText').mockResolvedValue()
    vi.spyOn(feedback.notify, 'success').mockImplementation(() => 0)
    const view = shallowMount(Generate, { global: { stubs: { GenerateStudio: studio } } })
    try {
      await flushPromises()
      const panel = view.getComponent(studio)
      const selector = view.findComponent(RadioChips)
      expect(selector.exists()).toBe(hasProfileToken)
      const links = panel.findAll('button')
      expect(links).toHaveLength(5)
      for (const link of links) expect(link.text()).toContain('?token=' + encodeURIComponent(main))
      if (hasProfileToken) {
        selector.vm.$emit('update:modelValue', 'profile')
        await flushPromises()
        for (const link of links) {
          expect(link.text()).toMatch(/^https:\/\/panel\.example\.com\/api\/config\/synthetic-profile\//)
          expect(link.text()).toContain('?token=' + share)
          await link.trigger('click')
          expect(copy).toHaveBeenLastCalledWith(link.text())
        }
        selector.vm.$emit('update:modelValue', 'main')
        await flushPromises()
        expect(links.every(link => link.text().endsWith(encodeURIComponent(main)))).toBe(true)
      }
    } finally {
      view.unmount()
    }
  })
})
