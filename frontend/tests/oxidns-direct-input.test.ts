import { afterEach, describe, expect, it } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import OxidnsDirectInput from '@/components/generate/OxidnsDirectInput.vue'
import { Select } from '@/components/ui/select'
import type { OxidnsSchema } from '@/lib/oxidnsSchema'

const wrappers: VueWrapper[] = []
afterEach(() => wrappers.splice(0).forEach(wrapper => wrapper.unmount()))

function render(schema: OxidnsSchema, props: { value?: string; removable?: boolean; sensitive?: boolean; disabled?: boolean } = {}) {
  const wrapper = mount(OxidnsDirectInput, { attachTo: document.body, props: { schema, label: '参数', ...props } })
  wrappers.push(wrapper)
  return wrapper
}

const control = '[data-oxi-input][aria-label="参数"]'
const remove = 'button[aria-label="移除 参数"]'

describe('OxiDNS direct scalar editing', () => {
  it('keeps focus across multiline edits, distinguishing an empty string from removal', async () => {
    const wrapper = render({ type: 'string', help: '', default: 'example' })
    const field = wrapper.get<HTMLTextAreaElement>(`textarea${control}`)
    expect(field.element.value).toBe('')
    expect(field.attributes('placeholder')).toBe('未设置')
    field.element.focus()
    expect(wrapper.emitted('change')).toBeUndefined()

    for (const value of ['  one', '  one\ntwo ', '']) {
      await field.setValue(value)
      await wrapper.setProps({ value, removable: true })
      expect(document.activeElement).toBe(field.element)
    }
    expect(field.attributes('placeholder')).toBe('空字符串')
    expect(wrapper.get(remove).attributes('title')).toBe('移除设置，从 YAML 删除此字段')
    await wrapper.get(remove).trigger('click')
    expect(wrapper.emitted('change')).toEqual([['  one'], ['  one\ntwo '], [''], [undefined]])
  })

  it('preserves numeric drafts verbatim without applying defaults or coercing blanks to zero', async () => {
    const wrapper = render({ type: 'number', help: '', default: 1 })
    const field = wrapper.get<HTMLInputElement>(`input${control}`)
    expect(field.element.value).toBe('')
    expect(field.attributes('inputmode')).toBe('decimal')
    for (const value of ['0', '0.', '0.50', '']) {
      await field.setValue(value)
      await wrapper.setProps({ value })
    }
    expect(wrapper.emitted('change')).toEqual([['0'], ['0.'], ['0.50'], ['']])
  })

  it('distinguishes an omitted boolean from both explicit choices', async () => {
    const wrapper = render({ type: 'boolean', help: '', default: false }, { removable: true })
    await flushPromises()
    expect(wrapper.get(control).text()).toBe('未设置')
    expect(wrapper.find(remove).exists()).toBe(false)
    expect(wrapper.emitted('change')).toBeUndefined()

    for (const [value, text] of [['true', '开'], ['false', '关']]) {
      wrapper.getComponent(Select).vm.$emit('update:modelValue', value)
      await wrapper.setProps({ value })
      expect(wrapper.get(control).text()).toBe(text)
    }
    await wrapper.get(remove).trigger('click')
    await wrapper.setProps({ value: undefined })
    expect(wrapper.get(control).text()).toBe('未设置')
    expect(wrapper.emitted('change')).toEqual([['true'], ['false'], [undefined]])
  })

  it('keeps unknown and blank enum values visible until a known value is selected', async () => {
    const wrapper = render({ type: 'number', help: '', enum: [0, 1] }, { value: '42' })
    await flushPromises()
    expect(wrapper.get(control).text()).toBe('42')
    await wrapper.setProps({ value: '' })
    await flushPromises()
    expect(wrapper.get(control).text()).toBe('空字符串')
    expect(wrapper.emitted('change')).toBeUndefined()
    wrapper.getComponent(Select).vm.$emit('update:modelValue', '0')
    expect(wrapper.emitted('change')).toEqual([['0']])
  })

  it('masks sensitive values and prevents removal or edits when unavailable', async () => {
    const wrapper = render({ type: 'string', help: '' }, { value: 'private', sensitive: true })
    expect(wrapper.get(control).attributes('type')).toBe('password')
    expect(wrapper.text()).not.toContain('private')
    expect(wrapper.find(remove).exists()).toBe(false)
    await wrapper.setProps({ removable: true, disabled: true })
    expect(wrapper.get(control).attributes('disabled')).toBeDefined()
    expect(wrapper.get(remove).attributes('disabled')).toBeDefined()
    await wrapper.get(remove).trigger('click')
    expect(wrapper.emitted('change')).toBeUndefined()
  })
})
