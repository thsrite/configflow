<template>
  <div class="min-w-0 space-y-3">
    <form v-if="tags.length" class="grid min-w-0 grid-cols-2 items-end gap-3 md:grid-cols-[1fr_1.25fr_1.25fr_auto]" @submit.prevent="search">
      <label class="min-w-0 text-xs text-muted-foreground max-md:col-span-2">缓存实例
        <Select :model-value="tag" :disabled="busy" @update:model-value="switchTag(String($event))">
          <SelectTrigger class="mt-1.5 min-h-11 w-full bg-card text-foreground" aria-label="缓存实例"><SelectValue class="truncate" /></SelectTrigger>
          <SelectContent><SelectItem v-for="name in tags" :key="name" :value="name" class="max-w-[calc(100vw-3rem)] break-all">{{ name }}</SelectItem></SelectContent>
        </Select>
      </label>
      <label class="min-w-0 text-xs text-muted-foreground">域名包含
        <Input v-model="name" class="mt-1.5 min-h-11 bg-card text-foreground" maxlength="253" placeholder="例如 example" :disabled="busy" />
      </label>
      <label class="min-w-0 text-xs text-muted-foreground">应答 IP 精确匹配
        <Input v-model="address" class="mt-1.5 min-h-11 bg-card text-foreground" maxlength="45" placeholder="IPv4 或 IPv6" :disabled="busy" />
      </label>
      <div class="flex gap-2 max-md:col-span-2 max-md:[&>button]:flex-1">
        <Button type="submit" class="min-h-11" :disabled="busy"><Search class="size-4" />查询</Button>
        <Button type="button" variant="outline" class="min-h-11" :disabled="busy || !(filter || name || address)" @click="reset">重置</Button>
      </div>
    </form>
    <p v-if="disabled || error" class="m-0 flex flex-wrap items-center gap-2 rounded-lg bg-warning-soft px-3 py-2 text-sm text-warning-accent" role="alert">
      {{ disabled ? '请等待设备在线后再管理缓存。' : error }}
      <Button v-if="!disabled" variant="ghost" class="min-h-11" :disabled="busy" @click="reload">重试</Button>
    </p>
    <div v-if="loading" role="status" class="flex items-center justify-between gap-3 text-xs text-muted-foreground">
      正在读取缓存条目…
      <Button type="button" variant="ghost" class="min-h-11" @click="cancelRead">取消查询</Button>
    </div>
    <div v-if="cancelled" class="flex items-center gap-2 text-sm text-muted-foreground" role="status">
      已取消本次查询。<Button type="button" class="min-h-11" variant="outline" @click="reload">重新查询</Button>
    </div>
    <LoadingRows v-else-if="loading && !rows.length" :rows="5" />
    <EmptyState v-else-if="!disabled && !error && !tags.length" title="没有缓存实例" description="设备当前部署的配置中没有带标签的缓存插件。" />
    <SectionCard v-else-if="tag" title="缓存条目" :padded="false" help="按最近访问时间倒序，每次加载 50 条。剩余时间是读取列表时距条目移除的时间。过期缓存仍可能在延迟刷新期间用于应答。">
      <template #title-extra>
        <span v-if="total !== null" class="num text-xs font-normal text-muted-foreground">已加载 {{ rows.length }} / {{ total }}</span>
      </template>
      <template #actions>
        <Button variant="ghost" class="min-h-11" :disabled="busy" @click="reload"><RefreshCw class="size-4" />刷新列表</Button>
      </template>
      <div v-if="rows.length" class="flex flex-wrap items-center gap-x-4 gap-y-1 border-y bg-muted/40 px-4 py-1 text-xs max-sm:px-3">
        <label class="inline-flex min-h-11 cursor-pointer items-center gap-2">
          <Checkbox aria-label="全选已加载" :model-value="checked" :disabled="locked" @update:model-value="toggleLoaded" />
          全选已加载
        </label>
        <Button v-if="filter" variant="ghost" class="min-h-11 px-1 text-xs text-primary-accent" :disabled="locked" @click="toggleFilter">
          {{ allMatches ? '取消全选筛选结果' : '选择全部筛选结果（' + total + '）' }}
        </Button>
        <span v-if="dirty" role="status" class="text-warning-accent">条件已修改，请先查询。</span>
        <span v-else-if="allMatches" role="status" class="text-warning-accent">已选全部匹配项，含未加载条目。</span>
        <div class="ml-auto flex items-center gap-2">
          <span class="num text-muted-foreground">已选 {{ count }} 条</span>
          <Button class="min-h-11 text-destructive-accent" variant="outline" :disabled="locked || !count" @click="remove()">
            <Loader2 v-if="deleting" class="size-4 animate-spin" /><Trash2 v-else class="size-4" />{{ deleting ? '删除中…' : '删除所选' }}
          </Button>
        </div>
      </div>
      <table v-if="rows.length" class="cf-table cf-mobile-records entries" aria-label="缓存条目">
        <thead><tr><th>域名与类型</th><th>应答</th><th>状态</th><th>剩余时间</th><th class="text-right">操作</th></tr></thead>
        <tbody>
          <tr v-for="row in rows" :key="row.id" :class="{ 'bg-primary-soft': selected.has(row.id) || allMatches }">
            <td class="cf-record-wide">
              <label class="flex min-h-11 cursor-pointer items-center gap-2">
                <Checkbox :aria-label="'选择 ' + row.domain + ' ' + row.record_type" :model-value="allMatches || selected.has(row.id)"
                  :disabled="locked || allMatches" @update:model-value="value => toggle(row.id, value === true)" />
                <span class="min-w-0 break-all font-mono text-xs">{{ row.domain }}</span><span class="chip shrink-0 font-mono">{{ row.record_type }}</span>
              </label>
            </td>
            <td class="cf-record-wide break-all font-mono text-xs" data-label="应答">
              <div v-for="(answer, index) in row.answers_json" :key="index"><span class="text-muted-foreground">{{ answer.rr_type }}</span> {{ answer.payload_text }}</div>
              <span v-if="!row.answers_json.length">{{ row.rcode }} · 无应答记录</span>
            </td>
            <td data-label="状态"><span class="chip" :class="row.stale ? 'chip-warn' : 'chip-ok'">{{ row.stale ? '已过期' : '新鲜' }}</span></td>
            <td data-label="剩余时间" class="num text-xs">{{ row.remaining_ttl.toLocaleString() }} 秒</td>
            <td class="text-right"><Button variant="ghost" class="min-h-11 text-destructive-accent" :aria-label="'删除 ' + row.domain + ' ' + row.record_type" :disabled="locked" @click="remove(row)">删除</Button></td>
          </tr>
        </tbody>
      </table>
      <EmptyState v-else-if="total !== null && !error" :title="filter ? '没有匹配的缓存' : '暂无缓存条目'" :description="filter ? '请调整域名或应答 IP 后重试。' : '查询写入缓存后再刷新列表。'" />
      <div v-if="next" class="flex flex-wrap items-center justify-center gap-2 border-t p-3">
        <Button variant="outline" class="min-h-11" :disabled="locked || allMatches" @click="load(true)">
          <Loader2 v-if="loading" class="size-4 animate-spin" />{{ loading ? '加载中…' : '加载更多' }}
        </Button>
        <span v-if="rows.length > 450" class="text-xs text-muted-foreground">继续加载会清除已选项并查看下一组。每组最多 500 条。</span>
      </div>
    </SectionCard>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Loader2, RefreshCw, Search, Trash2 } from '@lucide/vue'
import { oxidnsCacheApi, type CacheEntry, type CacheFilter, type CacheSelection } from '@/api/oxidnsCache'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingRows from '@/components/common/LoadingRows.vue'
import SectionCard from '@/components/common/SectionCard.vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { confirm, notify } from '@/lib/feedback'

const props = defineProps<{ agentId: string; deviceName: string; disabled?: boolean; refreshKey?: number }>()
const emit = defineEmits<{ changed: [agentId: string] }>()
const tags = ref<string[]>([])
const tag = ref('')
const name = ref('')
const address = ref('')
const filter = ref<CacheFilter>()
const rows = ref<CacheEntry[]>([])
const total = ref<number | null>(null)
const next = ref<string | null>(null)
const selected = ref(new Set<string>())
const allMatches = ref(false)
const error = ref('')
const loading = ref(false)
const deleting = ref(false)
const confirming = ref(false)
let generation = 0
let request: AbortController | undefined
const cancelled = ref(false)
function cancelRead() {
  if (!loading.value) return
  ++generation
  request?.abort()
  request = undefined
  loading.value = false
  cancelled.value = !rows.value.length
}
const busy = computed(() => props.disabled || !props.agentId || loading.value || deleting.value || confirming.value)
const dirty = computed(() => name.value.trim() !== (filter.value?.qname || '') || address.value.trim() !== (filter.value?.answer_ip || ''))
const locked = computed(() => busy.value || dirty.value || !!error.value)
const count = computed(() => allMatches.value ? total.value : selected.value.size)
const checked = computed(() => allMatches.value || selected.value.size === rows.value.length ? true : selected.value.size ? 'indeterminate' : false)

function clearSelection() {
  selected.value.clear()
  allMatches.value = false
}
function toggleLoaded() {
  const clear = checked.value === true
  clearSelection()
  if (!clear) selected.value = new Set(rows.value.map(row => row.id))
}
function toggleFilter() {
  selected.value.clear()
  allMatches.value = !allMatches.value
}
function toggle(id: string, checked: boolean) {
  if (checked) selected.value.add(id)
  else selected.value.delete(id)
}
function clearRows() {
  rows.value = []
  next.value = null
  total.value = null
  clearSelection()
}
function switchTag(value: string) {
  if (busy.value || !tags.value.includes(value)) return
  tag.value = value
  search()
}
function reset() {
  name.value = address.value = ''
  search()
}
function search() {
  if (busy.value) return
  const qname = name.value.trim()
  const answer_ip = address.value.trim()
  filter.value = qname || answer_ip ? { qname: qname || undefined, answer_ip: answer_ip || undefined } : undefined
  void load()
}
function reload() {
  void load(false, true)
}

async function load(more = false, discover = false) {
  request?.abort()
  const controller = request = new AbortController()
  cancelled.value = false
  const id = ++generation
  error.value = ''
  if (!more) clearRows()
  loading.value = true
  try {
    if (discover) {
      const { data } = await oxidnsCacheApi.list(props.agentId, controller.signal)
      if (id !== generation) return
      tags.value = data.caches
      if (!tags.value.includes(tag.value)) tag.value = tags.value[0] || ''
    }
    if (!tag.value) return
    const { data } = await oxidnsCacheApi.entries(props.agentId, tag.value, filter.value, next.value || undefined, controller.signal)
    if (id !== generation) return
    // Last-access ordering can change between pages. Keep IDs unique.
    const merged = new Map(rows.value.map(row => [row.id, row]))
    for (const row of data.entries) merged.set(row.id, row)
    if (rows.value.length > 450) {
      clearSelection()
      rows.value = data.entries
    } else rows.value = [...merged.values()]
    total.value = data.total_entries
    next.value = data.next_cursor
  } catch (err: any) {
    if (id === generation) error.value = err?.response?.data?.message || '无法读取缓存条目，请检查设备和核心版本。'
  } finally {
    if (id === generation) { loading.value = false; request = undefined }
  }
}

async function remove(row?: CacheEntry) {
  if (locked.value || (!row && !count.value)) return
  const id = generation
  const device = props.deviceName || props.agentId
  const agent = props.agentId
  const target = tag.value
  const selection: CacheSelection = !row && allMatches.value && filter.value
    ? { filter: { ...filter.value } }
    : { ids: row ? [row.id] : [...selected.value] }
  let scope = row ? row.domain + '（' + row.record_type + '）' : '勾选的 ' + count.value + ' 条缓存'
  if ('filter' in selection) {
    const { qname, answer_ip } = selection.filter
    const conditions = [qname && '域名包含「' + qname + '」', answer_ip && '应答 IP 为 ' + answer_ip].filter(Boolean).join('且')
    scope = conditions + '的全部缓存，含未加载条目。当前匹配 ' + total.value + ' 条，执行时会重新匹配，实际数量可能变化'
  }
  confirming.value = true
  const accepted = await confirm('将从「' + device + '」的「' + target + '」中删除' + scope + '。删除后无法恢复。', {
    title: '删除 DNS 缓存条目？', confirmText: '确认删除', danger: true,
  })
  if (generation !== id) return
  confirming.value = false
  if (!accepted || locked.value) return
  deleting.value = true
  try {
    const { data } = await oxidnsCacheApi.remove(agent, target, selection)
    notify.success('已删除 ' + data.deleted_entries + ' 条缓存', device + ' · ' + target)
    emit('changed', agent)
  } catch (err: any) {
    notify.error('缓存删除未确认', err?.response?.data?.message || '请刷新列表确认实际结果。')
  } finally {
    if (generation === id) {
      deleting.value = false
      void load()
    }
  }
}

watch([() => props.agentId, () => props.disabled, () => props.refreshKey], ([agent, disabled], old) => {
  ++generation
  request?.abort()
  cancelled.value = false
  confirming.value = deleting.value = loading.value = false
  if (agent !== old?.[0] || disabled) {
    tags.value = []
    tag.value = name.value = address.value = error.value = ''
    filter.value = undefined
    clearRows()
  }
  if (agent && !disabled) reload()
}, { immediate: true })
onBeforeUnmount(() => { ++generation; request?.abort() })
</script>

<style scoped>
@media (min-width: 768px) {
  .entries { table-layout: fixed; }
  .entries th:first-child { width: 32%; }
  .entries th:nth-child(3), .entries th:last-child { width: 6rem; }
  .entries th:nth-child(4) { width: 8rem; }
  .entries td { padding-block: 3px; }
}
@media (max-width: 767px) {
  .entries tbody tr { align-items: center; gap: 8px; }
  .entries td:first-child { grid-area: 1 / 1 / 2 / -1; padding-right: 4rem; }
  .entries td:last-child { grid-area: 1 / 2; justify-self: end; }
  .entries td:nth-child(2) { grid-row: 2; }
}
</style>
