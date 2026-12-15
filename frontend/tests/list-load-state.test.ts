import { effectScope } from 'vue'
import { mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import { useListLoad } from '@/composables/useListLoad'
import ListLoadState from '@/components/common/ListLoadState.vue'

it('keeps results after a refresh failure and ignores superseded or disposed requests', async () => {
  const scope = effectScope()
  const list = scope.run(() => useListLoad('加载失败'))!
  const apply = vi.fn()
  const stale = list.run(async () => ['old'], apply)
  const latest = list.run(async () => ['new'], apply)
  expect(list.loading.value).toBe(true)
  expect(await stale).toBe(false)
  expect(await latest).toBe(true)
  expect(apply).toHaveBeenCalledExactlyOnceWith(['new'])
  await list.run(async () => { throw new Error('offline') }, apply)
  expect(list.loaded.value).toBe(true)
  expect(list.error.value).toBe('加载失败')
  const pending = list.run(async () => ['late'], apply)
  scope.stop()
  expect(await pending).toBe(false)
  expect(await list.run(async () => ['unmounted'], apply)).toBe(false)
  expect(apply).toHaveBeenCalledTimes(1)
})

it('keeps a disabled retry button during repeated reads and removes the error on success', async () => {
  const view = mount(ListLoadState, { props: { loading: true, loaded: false, error: '' } })
  expect(view.find('[role="status"]').exists()).toBe(true)
  await view.setProps({ loaded: true, loading: false, error: '加载失败' })
  expect(view.get('[role="alert"]').text()).toContain('保留上次读取的结果')
  await view.get('button').trigger('click')
  expect(view.emitted('retry')).toHaveLength(1)
  await view.setProps({ loading: true })
  expect(view.get('button').attributes('disabled')).toBeDefined()
  await view.setProps({ loading: false, error: '' })
  expect(view.text()).toBe('')
  view.unmount()
})
