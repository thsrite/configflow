<template>
  <fieldset class="min-w-0 space-y-3 max-sm:space-y-0" :disabled="disabled">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h4 class="text-sm font-medium max-sm:font-semibold">上游分组</h4>
      <Button type="button" :variant="phone ? 'ghost' : 'outline'" class="min-h-11 max-sm:text-primary-accent max-sm:has-[>svg]:px-0" :disabled="adding || invalid" @click="adding = true; report(-1, '')"><Plus />添加分组</Button>
    </div>
    <div v-if="adding" class="space-y-2 max-sm:pb-2">
      <Label :for="id + '-new'">新组的第一个 DNS 地址</Label>
      <div class="flex min-w-0 flex-wrap gap-2">
        <Input :id="id + '-new'" v-model="newAddress" @keydown.enter.prevent="add" class="min-h-11 min-w-0 flex-1 basis-48 font-mono" placeholder="例如 119.29.29.29" />
        <Button type="button" @click="add" class="min-h-11" :disabled="!newAddress.trim() || invalid">创建</Button>
        <Button type="button" variant="ghost" class="min-h-11" @click="reset">取消</Button>
      </div>
    </div>
    <div class="grid min-w-0 items-start gap-3 @3xl:grid-cols-2">
      <section v-for="(group, i) in blocks" :key="i" class="min-w-0 space-y-3 rounded-lg border border-border bg-card p-3 max-sm:space-y-0 max-sm:p-0" :aria-label="name(i)">
        <div class="flex flex-wrap items-center gap-2 max-sm:gap-1 max-sm:rounded-t-lg max-sm:bg-muted/60 max-sm:px-3">
          <h5 class="mr-auto text-sm font-semibold">第 {{ i + 1 }} 组</h5>
          <Label :for="id + '-parallel-' + i" class="text-xs">组内并发<span class="max-sm:hidden">数</span></Label>
          <Select :model-value="String(group.concurrent)" :disabled="disabled" @update:model-value="editConcurrency(i, Number($event))">
            <SelectTrigger :id="id + '-parallel-' + i" class="min-h-11 w-20 max-sm:w-11 max-sm:gap-1 max-sm:dark:bg-transparent max-sm:border-0 max-sm:bg-transparent max-sm:px-1 max-sm:text-[13px] max-sm:shadow-none" :aria-label="name(i) + '并发数'"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem v-for="n in group.choices" :key="n" :value="String(n)">{{ n }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <OxidnsEntryEditor :id="id + '-group-' + i" :model-value="group.yaml" kind="upstreams" :label="name(i)" @update:model-value="editEntries(i, String($event))" @error="report(i, $event)">
          <template #group-actions>
            <DropdownMenuItem v-if="blocks.length > 1" class="min-h-11" :disabled="invalid || disabled" @select="merge(i)">
              <Merge />合入第 {{ i ? i : 2 }} 组并保留地址
            </DropdownMenuItem>
          </template>
          <template #row-actions="{ index }">
            <template v-if="group.entries.length > 1">
              <template v-for="target in blocks.length" :key="target">
                <DropdownMenuItem v-if="target !== i + 1" class="min-h-11" :disabled="invalid || disabled" @select="move(i, index, target - 1)">移至第 {{ target }} 组</DropdownMenuItem>
              </template>
              <DropdownMenuItem class="min-h-11" :disabled="invalid || disabled" @select="move(i, index, -1)">移至新组</DropdownMenuItem>
            </template>
          </template>
          <template #after-row="{ index }">
            <div v-if="group.entries.length > 1" class="col-span-2 col-start-1 row-start-2 z-10 justify-self-end max-sm:row-start-4">
              <Select :model-value="''" :disabled="invalid || disabled" @update:model-value="target => move(i, index, Number(target))">
                <SelectTrigger class="h-9 w-auto border-none bg-transparent px-2 text-xs shadow-none max-sm:min-h-11" :aria-label="name(i) + '第 ' + (index + 1) + ' 项移至其他组'"><SelectValue placeholder="移至其他组" /></SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="target in blocks.length" :key="target" :value="String(target - 1)" :disabled="target === i + 1">第 {{ target }} 组</SelectItem>
                  <SelectItem value="-1">移至新组</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </template>
        </OxidnsEntryEditor>
        <div v-if="blocks.length > 1" class="border-t border-border pt-1 max-sm:hidden">
          <Button type="button" class="min-h-11 text-xs" variant="ghost" :disabled="invalid" @click="merge(i)">
            <Merge />合入第 {{ i ? i : 2 }} 组并保留地址
          </Button>
        </div>
      </section>
    </div>
  </fieldset>
</template>

<script setup lang="ts">
import { computed, ref, reactive, onUnmounted } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { Plus, Merge } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { DropdownMenuItem } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { parseUpstreams, entryYaml, type EntryValue } from '@/lib/oxidnsEntries'
import type { UpstreamGroup } from '@/lib/oxidnsUpstreamStrategy'
import OxidnsEntryEditor from './OxidnsEntryEditor.vue'

const phone = useMediaQuery('(width < 640px)')
const props = defineProps<{ id: string; label: string; dns: string; groups: UpstreamGroup[]; weights?: number[]; disabled?: boolean }>()
const emit = defineEmits<{ change: [dns: string, groups: UpstreamGroup[], weights: number[]]; error: [error: string] }>()
const name = (i: number) => props.label + '第 ' + (i + 1) + ' 组'
const adding = ref(false)
const newAddress = ref('')
const errors = reactive<Record<number, string>>({})
const invalid = computed(() => Object.values(errors).some(Boolean))
function report(i: number, message: string) {
  errors[i] = message ? name(i) + ' ' + message : ''
  emit('error', Object.values(errors).find(Boolean) || (adding.value ? '请创建或取消新增分组。' : ''))
}
onUnmounted(() => emit('error', ''))
const blocks = computed(() => {
  const entries = parseUpstreams(props.dns)
  let start = 0
  return props.groups.map(({ size, concurrent }, i) => {
    const list = entries.slice(start, start + size)
    start += size
    const choices = Array.from({ length: Math.min(32, size) }, (_, j) => j + 1)
    if (!choices.includes(concurrent)) choices.push(concurrent)
    return { entries: list, concurrent, weight: props.weights?.[i] ?? 1, yaml: entryYaml(list), choices }
  })
})
function editable() {
  return blocks.value.map(({ entries, concurrent, weight }) => ({ entries: [...entries], concurrent, weight }))
}
function commit(next: { entries: EntryValue[]; concurrent: number; weight: number }[]) {
  if (props.disabled) return
  emit('change', entryYaml(next.flatMap(g => g.entries)), next.map(g => ({size: g.entries.length, concurrent: g.concurrent})), next.map(g => g.weight))
}
function editConcurrency(i: number, value: number) {
  const next = editable()
  next[i].concurrent = value
  commit(next)
}
function editEntries(i: number, value: string) {
  const next = editable()
  const entries = parseUpstreams(value)
  if (!entries.length) {
    if (next.length === 1) return emit('change', '', [], [])
    next.splice(i, 1)
  } else {
    next[i].entries = entries
    if (entries.length < blocks.value[i].entries.length) next[i].concurrent = Math.min(next[i].concurrent, entries.length)
  }
  commit(next)
}
function move(i: number, index: number, target: number) {
  if (i === target || invalid.value) return
  const next = editable()
  const entries = next[i].entries.splice(index, 1)
  if (target === -1) next.push({ entries, concurrent: 1, weight: 1 })
  else next[target].entries.push(...entries)
  next[i].concurrent = Math.min(next[i].concurrent, next[i].entries.length)
  commit(next)
}
function merge(i: number) {
  const next = editable()
  const left = Math.max(i - 1, 0)
  next[left].entries.push(...next[left + 1].entries)
  next[left].weight += next[left + 1].weight
  if (next[left].weight > 4294967295) next[left].weight = 4294967295
  if (!i) next[left].concurrent = next[1].concurrent
  next.splice(left + 1, 1)
  commit(next)
}
function reset() {
  adding.value = false
  newAddress.value = ''
  report(-1, '')
}
function add() {
  if (!newAddress.value.trim() || invalid.value) return
  const next = editable()
  next.push({ entries: [{ addr: newAddress.value.trim() }], concurrent: 1, weight: 1 })
  commit(next)
  reset()
}
</script>
