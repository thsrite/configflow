<script lang="ts">
export interface OxidnsNavigationItem {
  id: string
  label: string
  displayName?: string
  code?: string
  children?: OxidnsNavigationItem[]
  available?: boolean
  help?: string
  disabled?: boolean
}
</script>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ChevronRight, Plus, Search, X } from '@lucide/vue'
import FieldHelp from '@/components/common/FieldHelp.vue'
import { Input } from '@/components/ui/input'

const props = defineProps<{
  items: OxidnsNavigationItem[]
  selectedId: string
  disabled?: boolean
}>()
const emit = defineEmits<{ select: [id: string] }>()
const search = defineModel<string>('search', { default: '' })
const query = computed(() => search.value.trim().toLowerCase())
const limit = ref(20)
const results = ref<HTMLElement>()
const categories = ref<HTMLElement>()
function contains(item: OxidnsNavigationItem): boolean {
  return item.id === props.selectedId || !!item.children?.some(contains)
}
const current = computed(() => props.items.find(contains))
const matches = computed(() => {
  const found: { item: OxidnsNavigationItem; path: string }[] = []
  function visit(items: OxidnsNavigationItem[], parents: string[], blocked = false) {
    for (const item of items) {
      if ([item.label, item.displayName, item.code, item.available ? item.help : undefined].some(text => text?.toLowerCase().includes(query.value))) {
        found.push({ item: blocked ? { ...item, disabled: true } : item, path: [...parents, item.code].filter(Boolean).join(' / ') })
      }
      if (item.children) visit(item.children, [...parents, item.label], blocked || item.disabled)
    }
  }
  if (query.value) visit(props.items, [])
  return found
})
watch(query, () => {
  limit.value = 20
  if (results.value) results.value.scrollTop = 0
})
watch([() => current.value?.id, () => !!query.value], () => {
  if (!query.value) categories.value?.querySelector('[aria-current]')?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
}, { flush: 'post' })
function select(item: OxidnsNavigationItem) {
  if (props.disabled || item.disabled) return
  search.value = ''
  emit('select', item.id)
}
</script>

<template>
  <div aria-label="完整参数表单" class="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-lg border border-border max-sm:rounded-none max-sm:border-x-0">
    <div class="flex shrink-0 items-center gap-2 border-b border-border px-2 py-1.5">
      <div class="relative min-w-0 flex-1 md:max-w-lg">
        <Search class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input v-model="search" class="bg-card pr-11 pl-9" aria-label="搜索全部参数" placeholder="搜索参数、路径或插件" @keydown.esc.stop="search = ''" />
        <button v-if="search" type="button" aria-label="清空参数搜索" class="absolute top-1/2 right-0 flex size-11 -translate-y-1/2 items-center justify-center text-muted-foreground hover:text-foreground" @click="search = ''"><X class="size-4" /></button>
      </div>
    </div>
    <div v-if="query" ref="results" class="min-h-0 flex-1 overflow-y-auto px-3 py-2 md:px-5" aria-label="参数搜索结果">
      <slot name="results" :has-groups="!!matches.length" />
      <h4 v-if="matches.length" class="py-2 text-xs font-medium text-muted-foreground">相关分组与插件</h4>
      <div v-for="{ item, path } in matches.slice(0, limit)" :key="item.id" class="flex min-w-0 items-center gap-1">
        <button type="button" :disabled="disabled || item.disabled"
          class="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-md px-2 py-1 text-left text-[13px] wrap-anywhere hover:bg-accent disabled:opacity-50"
          :aria-label="(item.available ? '添加 ' : '编辑 ') + item.label + (item.code ? '（' + item.code + '）' : '')" @click="select(item)">
          <span class="min-w-0 flex-1">{{ item.label }}<span class="block text-xs text-muted-foreground">{{ path }}</span></span>
          <template v-if="item.available"><Plus class="size-4" />添加</template>
          <ChevronRight v-else class="size-4 text-muted-foreground" />
        </button>
        <FieldHelp v-if="item.help" :label="item.label" :text="item.help" />
      </div>
      <button v-if="matches.length > limit" class="min-h-11 text-xs text-primary-accent" @click="limit += 20">更多分组（剩余 {{ matches.length - limit }} 项）</button>
      <p v-if="!matches.length && !$slots.results" role="status" class="py-5 text-center text-xs text-muted-foreground">没有匹配的配置分组</p>
    </div>
    <div v-show="!query" class="flex min-h-0 min-w-0 flex-1 max-md:flex-col">
      <nav ref="categories" aria-label="参数分类" class="flex shrink-0 gap-1 overflow-auto border-border bg-muted/20 max-md:border-b max-md:px-2 md:w-40 md:flex-col md:border-r md:p-2">
        <button v-for="item in items" :key="item.id" type="button" :disabled="disabled || item.disabled" :aria-current="item.id === current?.id ? 'true' : undefined"
          class="min-h-11 shrink-0 px-2 text-left text-[13px] whitespace-nowrap hover:text-primary-accent focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring md:rounded-md md:px-3 md:pointer-fine:min-h-9"
          :class="item.id === current?.id ? 'font-semibold text-primary-accent max-md:border-b-2 max-md:border-primary-accent md:bg-primary-soft' : 'text-muted-foreground'"
          @click="select(item)">{{ item.label }}</button>
      </nav>
      <slot />
    </div>
  </div>
</template>
