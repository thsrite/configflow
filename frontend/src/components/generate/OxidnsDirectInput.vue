<script setup lang="ts">
import { computed } from 'vue'
import { X } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import type { OxidnsSchema } from '@/lib/oxidnsSchema'

const props = defineProps<{
  schema: OxidnsSchema
  value?: string
  label: string
  disabled?: boolean
  sensitive?: boolean
  removable?: boolean
}>()
const emit = defineEmits<{ change: [value: string | undefined] }>()

// Reka Select reserves ''. Native scalar values, including numeric zero, are always strings.
const emptyOption = 0
const options = computed(() => {
  const isBoolean = props.schema.type === 'boolean'
  const values = isBoolean ? ['true', 'false'] : props.schema.enum?.map(String)
  if (!values?.length || props.sensitive) return []
  if (props.value !== undefined && !values.includes(props.value)) values.unshift(props.value)
  return values.map(value => ({
    key: value === '' ? emptyOption : value,
    text: isBoolean && value === 'true' ? '开' : isBoolean && value === 'false' ? '关' : value || '空字符串',
  }))
})

function update(value: string | number) {
  if (!props.disabled) emit('change', String(value))
}
</script>

<template>
  <div class="grid min-w-0 items-start gap-1" :class="removable ? 'grid-cols-[minmax(0,1fr)_var(--cf-touch)] md:grid-cols-[minmax(0,1fr)_2.25rem]' : 'grid-cols-1'">
    <Select
      v-if="options.length"
      :model-value="value === '' ? emptyOption : value ?? null"
      :disabled="disabled"
      @update:model-value="$event != null && update($event === emptyOption ? '' : String($event))"
    >
      <SelectTrigger data-oxi-input :aria-label="label" class="w-full bg-card px-2.5 md:text-[13px]">
        <SelectValue placeholder="未设置" />
      </SelectTrigger>
      <SelectContent class="max-w-[calc(100vw-2rem)]">
        <SelectItem v-for="option in options" :key="option.key" :value="option.key" class="wrap-anywhere">
          {{ option.text }}
        </SelectItem>
      </SelectContent>
    </Select>
    <Input
      v-else-if="sensitive || schema.type === 'number'"
      data-oxi-input
      :aria-label="label"
      :type="sensitive ? 'password' : 'text'"
      :autocomplete="sensitive ? 'new-password' : 'off'"
      :inputmode="sensitive ? undefined : 'decimal'"
      :model-value="value ?? ''"
      :disabled="disabled"
      :placeholder="value === undefined ? '未设置' : undefined"
      class="px-2.5 font-mono md:text-[13px]"
      @update:model-value="update"
    />
    <Textarea
      v-else
      data-oxi-input
      :aria-label="label"
      :rows="value?.includes('\n') ? 3 : 1"
      autocomplete="off"
      spellcheck="false"
      :model-value="value ?? ''"
      :disabled="disabled"
      :placeholder="value === undefined ? '未设置' : value === '' ? '空字符串' : undefined"
      class="max-h-40 min-h-11 min-w-0 resize-y bg-card px-2.5 font-mono md:min-h-9 md:py-1.5 md:text-[13px]"
      @update:model-value="update"
    />
    <Button
      v-if="removable && value !== undefined"
      type="button"
      variant="ghost"
      size="icon"
      class="text-muted-foreground hover:text-destructive-accent"
      :disabled="disabled"
      title="移除设置，从 YAML 删除此字段"
      :aria-label="`移除 ${label}`"
      @click="emit('change', undefined)"
    >
      <X class="size-4" />
    </Button>
  </div>
</template>
