<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import FieldHelp from '@/components/common/FieldHelp.vue'
import OxidnsDirectInput from './OxidnsDirectInput.vue'
import { matchesDirectField, type DirectField, type DirectInstance } from '@/lib/oxidnsDirectFields'

const props = defineProps<{ instances: DirectInstance[]; query: string; disabled?: boolean; hasGroups: boolean }>()
const emit = defineEmits<{ change: [field: DirectField, value: string | undefined] }>()
const limit = ref(40)
watch(() => props.query, () => { limit.value = 40 })
const matches = computed(() => props.instances.flatMap(owner => owner.fields
  .filter(field => matchesDirectField(owner, field, props.query))
  .map(field => ({
    field, owner,
    title: [...new Set([owner.label, field.group, field.label].filter(Boolean))].join(' · '),
  }))))
// A complete key or label is a shortcut for comparing one option across instances.
const rows = computed(() => {
  const query = props.query.trim().toLowerCase()
  const exact = matches.value.filter(({ field }) => field.key.toLowerCase() === query || field.label.toLowerCase() === query)
  return exact.length ? exact : matches.value
})
</script>

<template>
  <p v-if="!rows.length && !hasGroups" role="status" class="py-5 text-center text-sm text-muted-foreground">没有匹配的参数或插件，试试中文名称或 YAML 字段名。</p>
  <h4 v-if="rows.length" class="py-2 text-xs font-medium text-muted-foreground">匹配参数 · {{ rows.length }}</h4>
  <div v-for="{ field, owner, title } in rows.slice(0, limit)" :key="field.id" :data-oxi-field="field.path.join('.')"
    class="grid min-w-0 items-center gap-x-3 border-b border-border/70 py-1 max-md:pb-2 md:grid-cols-[minmax(12rem,40%)_minmax(0,1fr)]">
    <div class="flex min-w-0 items-center justify-between gap-1">
      <div class="min-w-0">
        <div class="text-[13px] wrap-anywhere">{{ title }}<span v-if="field.schema.required" class="ml-1 text-xs text-warning-accent">必填</span></div>
        <div class="font-mono text-[11px] wrap-anywhere text-muted-foreground">{{ field.upstream?.address || owner.code }} · {{ field.key }}</div>
      </div>
      <FieldHelp :label="title" :text="field.schema.help" />
    </div>
    <OxidnsDirectInput :label="title" :schema="field.schema" :value="field.node?.scalar" :removable="field.removable"
      :disabled="disabled" :sensitive="field.sensitive" @change="emit('change', field, $event)" />
  </div>
  <Button v-if="rows.length > limit" type="button" variant="ghost" @click="limit += 40">更多参数（剩余 {{ rows.length - limit }} 项）</Button>
</template>
