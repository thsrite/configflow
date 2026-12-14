<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { ArrowUpRight, Search, X } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import FieldHelp from '@/components/common/FieldHelp.vue'
import OxidnsDirectInput from './OxidnsDirectInput.vue'
import OxidnsEditorModeToggle from './OxidnsEditorModeToggle.vue'
import { directInstances, matchesDirectField, type DirectField, type DirectInstance } from '@/lib/oxidnsDirectFields'
import type { ConfigValueNode } from '@/lib/oxidnsConfigEditor'
import { oxidnsFeatureCategories, type OxidnsFeatureCategoryId } from '@/lib/oxidnsFeatureNavigation'

const props = defineProps<{ root: ConfigValueNode; created: ReadonlySet<string>; disabled?: boolean }>()
const emit = defineEmits<{ change: [field: DirectField, value: string | undefined]; structure: [scope: string] }>()
const instances = computed(() => directInstances(props.root, props.created))
const category = ref<OxidnsFeatureCategoryId>('runtime')
const group = computed(() => instances.value.filter(item => item.category === category.value))
const selected = ref('')
const instance = computed(() => group.value.find(item => item.id === selected.value) ?? group.value[0])
const compare = ref(false)
const term = ref('')
const searching = ref(false)
const searchBox = ref<HTMLElement>()
function toggleSearch(open: boolean) {
  searching.value = open
  if (open) nextTick(() => searchBox.value?.querySelector('input')?.focus())
  else term.value = ''
}
const query = computed(() => term.value.trim())
const scroll = ref<HTMLElement>()
const limit = ref(40)
const parameter = ref('')
const addressIndex = ref(0)
const addresses = computed(() => instance.value?.fields.filter(field => field.upstream && field.key === 'addr') ?? [])
const activeAddress = computed(() => addresses.value.find(item => item.upstream?.index === addressIndex.value)?.upstream?.index
  ?? addresses.value[0]?.upstream?.index ?? 0)
const options = computed(() => {
  const counts = new Map<string, { label: string; key: string; count: number }>()
  for (const item of group.value) {
    for (const field of item.fields) {
      const entry = counts.get(field.comparison)
      if (entry) entry.count++
      else counts.set(field.comparison, { label: field.label, key: field.key, count: 1 })
    }
  }
  return [...counts].filter(([, field]) => field.count > 1)
})
const parameterId = computed(() => options.value.find(([id]) => id === parameter.value)?.[0]
  ?? options.value.find(([, field]) => field.key === 'bootstrap')?.[0] ?? options.value[0]?.[0])
const compareLabel = computed(() => options.value.find(([id]) => id === parameterId.value)?.[1].label)

interface Row { owner: DirectInstance; field: DirectField; heading: string }
const rows = computed(() => {
  const result: Row[] = []
  const owners = query.value ? instances.value : compare.value ? group.value : instance.value ? [instance.value] : []
  for (const owner of owners) {
    for (const field of owner.fields) {
      if (query.value) {
        if (!matchesDirectField(owner, field, query.value)) continue
      } else if (compare.value) {
        if (field.comparison !== parameterId.value) continue
      } else if (field.upstream && field.upstream.index !== activeAddress.value) continue
      const heading = field.upstream && !['addr', 'bootstrap', 'dial_addr'].includes(field.key)
        ? field.group + ' · 更多连接参数' : field.group || (owner.type === 'forward' ? '转发设置' : '基本设置')
      result.push({ owner, field, heading })
    }
  }
  return result
})
const isList = computed(() => !!query.value || compare.value)
const title = (row: Row) => [...new Set([row.owner.label, row.field.group, row.field.label].filter(Boolean))].join(' · ')
const scope = computed(() => instance.value?.scope ?? 'category:' + category.value)
function selectCategory(id: OxidnsFeatureCategoryId) {
  category.value = id
  selected.value = ''
  parameter.value = ''
  term.value = ''
}
function switchView(view: string) {
  toggleSearch(false)
  if (view === 'structure') emit('structure', scope.value)
  else {
    compare.value = view === 'compare'
    if (compare.value && !options.value.length && instances.value.some(item => item.category === 'upstreams')) {
      selectCategory('upstreams')
    }
  }
}
watch(() => instance.value?.id, () => { addressIndex.value = 0 })
watch([query, category, selected, compare, parameter, addressIndex], () => {
  limit.value = 40
  if (scroll.value) scroll.value.scrollTop = 0
})
</script>

<template>
  <div class="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-lg border border-border max-sm:rounded-none max-sm:border-x-0" aria-label="完整参数表单">
    <div class="flex shrink-0 flex-wrap items-center justify-between gap-x-4 gap-y-1 border-b border-border bg-muted/30 px-3 py-2 max-sm:px-2 max-sm:py-1">
      <div ref="searchBox" class="relative min-w-0 flex-[1_1_16rem] md:max-w-md" :class="!searching && !term && 'max-sm:hidden'">
        <Search class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input v-model="term" class="bg-card pr-11 pl-9" type="text" aria-label="搜索全部参数" placeholder="搜索名称、参数路径或实例" @keydown.esc.stop="toggleSearch(false)" />
        <Button v-if="term || searching" variant="ghost" size="icon" type="button" aria-label="清空参数搜索" class="absolute top-1/2 right-0 -translate-y-1/2" @click="toggleSearch(false)"><X /></Button>
      </div>
      <OxidnsEditorModeToggle :class="(searching || term) && 'max-sm:hidden'" label="参数布局" :model-value="query ? '' : compare ? 'compare' : 'form'"
        :options="[{value:'form',label:'按功能'}, {value:'compare',label:'参数对照'}, {value:'structure',label:'结构编辑'}]" @update:model-value="switchView" />
      <Button v-if="!term && !searching" type="button" variant="ghost" size="sm" class="ml-auto px-1 sm:hidden" aria-label="搜索参数" @click="toggleSearch(true)"><Search />搜索</Button>
    </div>
    <div class="flex min-h-0 min-w-0 flex-1 max-md:flex-col">
      <nav v-if="!query" class="flex shrink-0 gap-1 overflow-auto border-border bg-muted/20 max-md:border-b max-md:px-2 md:w-44 md:flex-col md:border-r md:p-2" aria-label="参数分类">
        <button v-for="item in oxidnsFeatureCategories" :key="item.id" type="button" :aria-pressed="category === item.id"
          class="min-h-11 shrink-0 cursor-pointer px-2 text-left text-[13px] whitespace-nowrap hover:text-primary-accent focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring md:rounded-md md:px-3"
          :class="category === item.id ? 'font-medium text-primary-accent max-md:border-b-2 max-md:border-primary-accent md:bg-primary-soft' : 'text-muted-foreground'"
          @click="selectCategory(item.id)">{{ item.label }}</button>
      </nav>
      <div ref="scroll" class="min-h-0 min-w-0 flex-1 overflow-y-auto px-4 pb-3 max-sm:px-3">
        <div class="mx-auto max-w-5xl">
          <div v-if="query" role="status" class="flex min-h-11 items-center text-sm font-medium">找到 {{ rows.length }} 个参数</div>
          <template v-else-if="compare">
            <div v-if="options.length" class="flex flex-wrap items-center gap-2 border-b border-border py-2">
              <label class="text-sm font-medium" for="oxi-compare">对照参数</label>
              <select id="oxi-compare" :value="parameterId" @change="parameter = ($event.target as HTMLSelectElement).value" class="min-h-11 min-w-0 flex-1 rounded-md border border-input bg-card px-2 text-sm md:max-w-sm">
                <option v-for="[id, option] in options" :key="id" :value="id">{{ option.label }} · {{ option.count }} 项</option>
              </select>
            </div>
            <p v-if="compareLabel" class="mt-2 text-xs text-muted-foreground">逐项编辑{{ compareLabel }}，只会修改填过的行。</p>
          </template>
          <template v-else>
            <div class="flex min-w-0 items-center gap-2 border-b border-border">
              <div class="flex min-w-0 flex-1 items-center gap-3 overflow-x-auto" aria-label="选择实例">
                <button v-for="item in group" :key="item.id" type="button" class="min-h-11 max-w-full shrink-0 cursor-pointer truncate px-1 text-[13px] hover:text-primary-accent"
                  :class="item === instance ? 'border-b-2 border-primary-accent font-medium text-primary-accent' : 'text-muted-foreground'"
                  :title="item.code" :aria-pressed="item === instance" @click="selected = item.id">{{ item.label }}</button>
              </div>
              <Button type="button" size="sm" variant="ghost" class="px-1 text-xs text-muted-foreground" @click="emit('structure', scope)">管理结构<ArrowUpRight /></Button>
            </div>
            <div v-if="addresses.length > 1" class="mt-2 flex min-w-0 items-center gap-2">
              <label class="shrink-0 text-xs font-medium" for="oxi-address">当前上游</label>
              <select id="oxi-address" :value="activeAddress" @change="addressIndex = Number(($event.target as HTMLSelectElement).value)" class="min-h-11 min-w-0 flex-1 truncate rounded-md border border-input bg-card px-2 text-[13px]">
                <option v-for="(addr, index) in addresses" :key="addr.id" :value="addr.upstream?.index">{{ index + 1 }} · {{ addr.upstream?.address || '未填写地址' }}</option>
              </select>
            </div>
          </template>
          <div v-if="!rows.length" class="py-6 text-sm text-muted-foreground">
            <p>{{ query ? '没有匹配的参数。可搜索中文名、英文键或已配置的实例。' : compare ? '此分类中没有可对照的同类参数。' : '这里没有可直接填写的参数。可在结构编辑里添加实例、列表条目或修改自定义类型。' }}</p>
            <Button v-if="!query" type="button" variant="outline" size="sm" class="mt-3" @click="emit('structure', 'category:' + category)">查看分类结构</Button>
          </div>
          <template v-for="(row, i) in rows.slice(0, limit)" :key="row.field.id">
            <h4 v-if="!isList && (i || !row.field.upstream) && row.heading !== rows[i-1]?.heading" class="mt-4 mb-1 text-[13px] font-semibold">{{ row.heading }}</h4>
            <div :data-oxi-field="row.field.path.join('.')" class="grid min-w-0 items-center gap-x-3 border-b border-border/70 py-1 last:border-b-0 md:grid-cols-[minmax(12rem,36%)_minmax(0,1fr)]"
              :class="isList || row.field.key === 'addr' ? 'max-md:pb-2' : 'max-md:grid-cols-[minmax(0,36%)_minmax(0,1fr)] max-md:gap-x-1'">
              <div class="flex min-w-0 items-center justify-between gap-1">
                <div class="min-w-0">
                  <div class="text-[13px] wrap-anywhere">{{ isList ? title(row) : row.field.label }}<span v-if="row.field.schema.required" class="ml-1 text-xs text-warning-accent">必填</span></div>
                  <div v-if="isList" class="font-mono text-[11px] wrap-anywhere text-muted-foreground">{{ row.field.upstream?.address || row.owner.code }} · {{ row.field.key }}</div>
                  <code v-else class="block text-[11px] wrap-anywhere text-muted-foreground max-md:hidden">{{ row.field.key }}</code>
                </div>
                <FieldHelp :label="title(row)" :text="row.field.schema.help" />
              </div>
              <OxidnsDirectInput :label="title(row)" :schema="row.field.schema" :value="row.field.node?.scalar" :removable="row.field.removable"
                :disabled="disabled" :sensitive="row.field.sensitive" @change="emit('change', row.field, $event)" />
            </div>
          </template>
          <Button v-if="rows.length > limit" type="button" variant="ghost" @click="limit += 40">继续显示（剩余 {{ rows.length - limit }} 项）</Button>
          <p v-if="rows.length" class="mt-3 text-xs leading-relaxed text-muted-foreground">未设置的参数不会写入 YAML。点 × 可移除该项，清空文本会保留空字符串。增删实例、列表项及修改值类型请用「结构编辑」。</p>
        </div>
      </div>
    </div>
  </div>
</template>
