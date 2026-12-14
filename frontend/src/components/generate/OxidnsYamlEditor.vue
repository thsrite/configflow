<template>
  <div ref="container" class="flex min-h-0 min-w-0 flex-1 flex-col gap-1">
    <Textarea :model-value="modelValue" :disabled="disabled" :rows="20" aria-label="OxiDNS 完整配置 YAML"
      :aria-invalid="invalid" aria-autocomplete="list" :aria-controls="completion ? listId : undefined"
      :aria-activedescendant="completion ? listId + '-' + active : undefined"
      class="min-h-0 min-w-0 flex-1 resize-none font-mono text-xs" spellcheck="false" autocapitalize="off"
      @keydown="keyDown" @click="dismiss"
      @input="onInput" @update:model-value="$emit('update:modelValue', String($event))" />
    <div class="flex h-11 min-w-0 shrink-0 items-center gap-2">
      <Button type="button" size="sm" variant="outline" class="min-h-11 shrink-0" :disabled="disabled"
        @mousedown.prevent @click="requestCompletion">补全</Button>
      <div v-if="completion" :id="listId" role="listbox" aria-label="YAML 补全建议" class="flex min-w-0 gap-1 overflow-x-auto">
        <button v-for="(choice, index) in completion.choices" :id="listId + '-' + index" :key="choice.text"
          type="button" role="option" :aria-selected="index === active" tabindex="-1"
          class="min-h-11 shrink-0 rounded-md px-2 text-xs hover:bg-accent aria-selected:bg-primary-soft aria-selected:text-primary-accent"
          @mousedown.prevent @click="accept(index)">
          <code>{{ choice.text.trim() }}</code> {{ choice.label }}
        </button>
      </div>
      <span v-else class="text-xs text-muted-foreground" role="status">{{ empty ? '当前位置没有可补全的字段或选项。' : '输入字段名或按 Ctrl + 空格，↑↓ 选择，Tab 补全。' }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onUnmounted, ref, shallowRef, useId, watch } from 'vue'
import { Textarea } from '@/components/ui/textarea'
import { Button } from '@/components/ui/button'
import { oxidnsCompletions, type YamlCompletion } from '@/lib/oxidnsYamlCompletion'

const props = defineProps<{ modelValue: string; disabled?: boolean; invalid: boolean }>()
defineEmits<{ 'update:modelValue': [value: string] }>()
const container = ref<HTMLElement>()
const listId = useId()
const completion = shallowRef<YamlCompletion>()
const active = ref(0)
const empty = ref(false)
let editor: HTMLTextAreaElement | undefined
let timer: ReturnType<typeof setTimeout> | undefined
let snapshot = ''
let cursor = 0

function dismiss() {
  clearTimeout(timer)
  completion.value = undefined
  empty.value = false
}
function show(manual: boolean) {
  dismiss()
  if (!editor || props.disabled || editor.selectionStart !== editor.selectionEnd) return
  snapshot = editor.value
  cursor = editor.selectionStart
  completion.value = oxidnsCompletions(snapshot, cursor)
  active.value = 0
  empty.value = manual && !completion.value
}
function requestCompletion() {
  editor = container.value?.querySelector('textarea') ?? undefined
  editor?.focus()
  show(true)
}
function onInput(event: Event) {
  editor = event.target as HTMLTextAreaElement
  dismiss()
  if (!(event as InputEvent).isComposing && /[\w:]$/.test(editor.value.slice(0, editor.selectionStart))) {
    timer = setTimeout(() => show(false), 140)
  }
}
function accept(index: number) {
  const result = completion.value
  dismiss()
  if (!editor || props.disabled || !result || snapshot !== editor.value ||
    cursor !== editor.selectionStart || cursor !== editor.selectionEnd) return
  editor.focus()
  editor.setRangeText(result.choices[index].text, result.from, result.to, 'end')
  editor.dispatchEvent(new Event('input', { bubbles: true }))
}
function keyDown(e: KeyboardEvent) {
  if (e.isComposing) return
  editor = e.target as HTMLTextAreaElement
  if (e.ctrlKey && e.code === 'Space') {
    e.preventDefault()
    show(true)
  } else if (completion.value && ['ArrowUp', 'ArrowDown', 'Tab', 'Escape'].includes(e.key) && !e.shiftKey) {
    e.preventDefault()
    e.stopPropagation()
    if (e.key === 'Tab') return accept(active.value)
    if (e.key === 'Escape') return dismiss()
    const count = completion.value.choices.length
    active.value = (active.value + count + (e.key === 'ArrowDown' ? 1 : -1)) % count
    nextTick(() => document.getElementById(listId + '-' + active.value)?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' }))
  } else if (e.key !== 'Control') dismiss()
}
watch(() => props.disabled, dismiss)
watch(() => props.modelValue, value => {
  if (editor && value !== editor.value) dismiss()
})
onUnmounted(dismiss)
</script>
