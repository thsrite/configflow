<template>
  <div class="min-w-0 space-y-4 max-sm:space-y-2">
    <SectionCard title="查询趋势" :icon="ChartColumn" help="使用设备时间计算最近范围，日期和时间按浏览器本地时区显示。查询量包含异常。异常按出错、无响应、SERVFAIL 的顺序归类，每条记录只计一次。平均延迟按各时段的查询量加权计算。">
      <template #actions>
        <Select v-if="recorders.length > 1" :model-value="recorder" @update:model-value="emit('recorder', String($event))">
          <SelectTrigger aria-label="分析数据来源" class="min-h-11 max-w-48"><SelectValue /></SelectTrigger>
          <SelectContent><SelectItem v-for="tag in recorders" :key="tag" :value="tag">{{ tag }}</SelectItem></SelectContent>
        </Select>
        <div class="flex flex-wrap items-center gap-1 max-sm:gap-0" role="group" aria-label="查询时间范围">
          <Button v-for="span in presets" :key="span" variant="ghost" size="sm" class="min-h-11 px-2 text-xs max-sm:px-1"
            :class="{ 'bg-primary-soft text-primary-accent': live && duration === span }"
            :aria-pressed="live && duration === span" @click="recent(span)">{{ durationLabel(span) }}</Button>
          <Button variant="outline" size="sm" class="min-h-11 text-xs max-sm:size-11 max-sm:p-0" title="指定日期" :aria-expanded="editing" @click="toggleDates">
            <CalendarDays aria-hidden="true" /><span class="max-sm:sr-only">指定日期</span>
          </Button>
        </div>
      </template>
      <form v-if="editing" class="mb-4 flex flex-wrap items-end gap-2 rounded-lg bg-muted p-3" @submit.prevent="applyDates">
        <label class="min-w-0 text-xs max-sm:w-full">开始时间<Input v-model="from" class="mt-1 min-h-11" type="datetime-local" step="1" required /></label>
        <label class="min-w-0 text-xs max-sm:w-full">结束时间<Input v-model="to" class="mt-1 min-h-11" type="datetime-local" step="1" required /></label>
        <Button class="min-h-11" type="submit">应用范围</Button>
        <p class="m-0 w-full text-xs" :class="invalid ? 'text-destructive-accent' : 'text-muted-foreground'" :role="invalid ? 'alert' : undefined">
          {{ invalid || '本地时间，单次范围最长 24 小时，含开始时间，不含结束时间。' }}
        </p>
      </form>
      <div class="mb-3 flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-border pb-2 text-xs text-muted-foreground">
        <span class="num">{{ live ? '最近' : '固定' }} · {{ timeLabel(range.since_ms) }} – {{ timeLabel(range.until_ms) }}</span>
        <span v-if="live && autoRefresh">每分钟刷新</span>
        <span v-if="loading" role="status">正在读取…</span>
        <div class="ml-auto flex items-center gap-1">
          <Button variant="ghost" size="icon" class="size-11" aria-label="上一时段" :disabled="range.since_ms <= 0" @click="pan(-duration)"><ChevronLeft /></Button>
          <Button variant="ghost" size="icon" class="size-11" aria-label="下一时段" :disabled="live" @click="pan(duration)"><ChevronRight /></Button>
          <Button variant="ghost" size="sm" class="min-h-11 text-xs" :disabled="live" @click="recent(duration)">回到最新</Button>
        </div>
      </div>
      <p v-if="timelineError" role="alert" class="text-sm text-destructive-accent">{{ timelineError }}</p>
      <LoadingRows v-else-if="!timeline && loading" :rows="4" />
      <EmptyState v-else-if="!timeline?.sample_size" title="这个时段没有查询记录" description="请切换日期、时间范围或数据来源。" />
      <template v-else>
        <OxiDNSInsightChart v-model:metric="metric" :data="timeline" :range="range" @pan="pan" @drill="emit('drill', $event)" />
        <p class="num mt-2 mb-0 text-xs" :class="sampleTone(timeline)">{{ coverage(timeline) }}</p>
      </template>
    </SectionCard>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <Segmented v-model="panel" :options="panels" label="分析项目" class="max-w-full max-sm:[&_button]:px-2 max-sm:[&_button]:text-xs" />
      <span v-if="detailLoading" class="text-xs text-muted-foreground" role="status">正在读取{{ panelLabels[panel] }}…</span>
    </div>
    <LoadingRows v-if="!details && (loading || detailLoading)" :rows="3" />
    <p v-if="detailError && detailError !== timelineError" role="alert" class="text-sm text-destructive-accent">{{ detailError }}</p>
    <div v-if="details?.rows.length" class="grid min-w-0 gap-4 max-sm:gap-2 lg:grid-cols-2">
      <OxiDNSInsightBreakdown v-for="item in details.rows" :key="item.view" :view="item.view" :data="item.data"
        :notes="notes" :range="range" @drill="emit('drill', $event)" />
    </div>
    <OxiDNSInsightLatency v-if="details?.latency" :data="details.latency" :range="range" @drill="emit('drill', $event)" />
    <SectionCard v-if="matchers" title="匹配器" :icon="ListFilter" help="名称和处理方式按这台设备当前已应用的配置解析，规则库名称随改名更新。顺序为执行链内的规则序号和条件序号，均从 0 开始。多个条件需全部匹配才执行该动作。命中率 = 命中次数 ÷ 检查次数。经过覆盖率 = 经过此匹配器的不同查询数 ÷ 样本查询总数，包含未命中。">
      <p v-if="matchers.sample_size" class="num mt-0 mb-2 text-xs" :class="sampleTone(matchers)">{{ coverage(matchers) }}</p>
      <p v-if="!rows.length" class="m-0 py-3 text-sm text-muted-foreground">这个时段没有记录匹配器步骤。</p>
      <template v-else>
        <p v-if="changed" class="mt-0 mb-2 text-xs text-warning-accent">配置已变更，样本含旧配置的记录，仅显示匹配器标签。</p>
        <p class="mt-0 mb-2 text-xs text-muted-foreground">点击有命中的行查看记录。一次查询可以检查多次，经过覆盖率按查询去重。</p>
        <div class="sm:max-h-96 sm:overflow-y-auto" role="region" aria-label="匹配器统计" tabindex="0">
          <table class="w-full table-fixed text-left text-[13px] max-sm:block">
            <thead class="sticky top-0 z-10 bg-card text-xs text-muted-foreground max-sm:hidden">
              <tr>
                <th class="w-[10%] py-2 font-medium">顺序</th>
                <th class="font-medium">匹配规则</th>
                <th class="w-[19%] font-medium">处理方式</th>
                <th class="w-[20%] text-right font-medium">命中率<br />命中 / 检查</th>
                <th class="w-[21%] text-right font-medium">经过覆盖率<br />经过 / 查询</th>
              </tr>
            </thead>
            <tbody class="max-sm:grid max-sm:gap-2">
              <tr v-for="row in rows" :key="row.tag ?? ''" :title="row.tag || undefined"
                class="relative border-border sm:border-t max-sm:grid max-sm:grid-cols-[minmax(0,1fr)_auto] max-sm:gap-x-2 max-sm:gap-y-1 max-sm:rounded-lg max-sm:border max-sm:px-3 max-sm:py-2"
                :class="{ 'sm:hover:bg-accent': row.tag && row.matched }">
                <td class="break-all font-mono text-xs text-muted-foreground sm:pr-2 max-sm:order-last max-sm:col-span-2" :class="{ 'max-sm:hidden': row.unknown }">
                  <span class="max-sm:hidden">{{ row.order }}</span>
                  <span class="sm:hidden">{{ row.short }}</span>
                </td>
                <td class="min-w-0 break-words font-medium sm:py-2 sm:pr-3">
                  <button v-if="row.tag && row.matched" type="button" class="absolute inset-0 min-h-11 w-full cursor-pointer rounded-lg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary-accent"
                    :aria-label="'查看命中记录 ' + row.name" @click="drillMatcher(row.tag)" />
                  <span :class="{ 'text-primary-accent': row.tag && row.matched, 'font-mono': row.unknown }">{{ row.name }}</span>
                  <a v-if="row.editId" :href="'/rule-library?rule=' + encodeURIComponent(row.editId) + '&section=settings'"
                    target="_blank" rel="noopener" :aria-label="'编辑规则 ' + row.name + '（新标签页）'"
                    class="relative ml-1 inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg hover:underline">
                    <span class="chip chip-acc">规则</span>
                  </a>
                  <span v-else-if="row.library" class="chip ml-1">规则</span>
                  <span v-else-if="row.unknown && !changed" class="chip chip-warn ml-1">未识别</span>
                </td>
                <td class="break-all max-sm:max-w-32 max-sm:text-right"><span v-if="row.action !== '—'" class="text-muted-foreground sm:hidden">→ </span>{{ row.action }}</td>
                <td v-for="metric in [
                  { label: '命中率', count: row.matched, total: row.checked },
                  { label: '经过覆盖率', count: row.query_total, total: matchers.sample_size }
                ]" :key="metric.label" class="num min-w-0 text-right sm:py-2 max-sm:col-span-2 max-sm:flex max-sm:items-baseline max-sm:gap-2">
                  <span class="mr-auto shrink-0 text-xs text-muted-foreground sm:hidden">{{ metric.label }}</span>
                  {{ ratio(metric.count, metric.total) }}
                  <span class="min-w-0 break-words text-xs text-muted-foreground sm:block">{{ format(metric.count) }} / {{ format(metric.total) }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </SectionCard>
    <Button v-if="timelineError || detailError" variant="outline" class="min-h-11" :disabled="loading || detailLoading" @click="timelineError ? refresh() : loadDetails()">重试分析</Button>
  </div>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useIntervalFn } from '@vueuse/core'
import { CalendarDays, ChartColumn, ChevronLeft, ChevronRight, ListFilter } from '@lucide/vue'
import api from '@/api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import Segmented from '@/components/common/Segmented.vue'
import OxiDNSInsightBreakdown from './OxiDNSInsightBreakdown.vue'
import OxiDNSInsightLatency from './OxiDNSInsightLatency.vue'
import SectionCard from '@/components/common/SectionCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingRows from '@/components/common/LoadingRows.vue'
import { useOxiDNSClock } from '@/composables/useOxiDNSClock'
import { formatMonitorNumber as format, type OxiDNSQueryDrill } from '@/types/oxidnsMonitor'
import {
  coverage, dateInput, durationLabel, matcherRows, sampleRange, sampleTone, timeLabel, type Breakdown, type BreakdownView,
  type InsightRange, type InsightSample, type InsightTimeline, type LatencyStats, type MatcherStats
} from '@/lib/oxidnsInsights'
import OxiDNSInsightChart from './OxiDNSInsightChart.vue'

const props = defineProps<{
  agentId: string; instanceId: string | null; collectedAt: string; recorder: string; recorders: string[]
  refreshKey?: number; autoRefresh?: boolean; notes?: Record<string, string>
}>()
const emit = defineEmits<{ recorder: [value: string]; drill: [filter: OxiDNSQueryDrill] }>()
const clock = useOxiDNSClock(computed(() => props.collectedAt))
const presets = [900000, 3600000, 21600000, 86400000]
const duration = ref(3600000)
const live = ref(true)
const range = ref<InsightRange>({ since_ms: 0, until_ms: 0 })
const editing = ref(false)
const from = ref('')
const to = ref('')
const invalid = ref('')
const timeline = ref<InsightTimeline>()
const metric = ref<'avg_ms' | 'p95_ms'>('avg_ms')
const timelineError = ref('')
const loading = ref(false)
let request: AbortController | undefined
const panelLabels = { matchers: '匹配器', ranking: '排行', codes: '类型与响应', latency: '延迟与慢查询' }
type Panel = keyof typeof panelLabels
const panels = (Object.keys(panelLabels) as Panel[]).map(value => ({ value, label: panelLabels[value] }))
const panel = ref<Panel>('matchers')
interface Details {
  matchers?: MatcherStats
  latency?: LatencyStats
  rows: { view: BreakdownView; data: Breakdown }[]
}
const details = ref<Details>()
const matchers = computed(() => details.value?.matchers)
const changed = computed(() => {
  const data = matchers.value
  return !!data?.pushed_at && Date.parse(data.pushed_at) > (data.sample_since_ms ?? range.value.since_ms)
})
const rows = computed(() => {
  const data = matchers.value
  if (!data) return []
  return matcherRows(changed.value ? { ...data, matcher_info: undefined } : data)
})
const detailLoading = ref(false)
const detailError = ref('')
const ratio = (n: number, total: number) => total ? format(n / total * 100, 2) + '%' : '—'
function drillMatcher(tag: string) {
  if (matchers.value) emit('drill', { ...sampleRange(matchers.value, range.value), matcher_tag: tag })
}
function toggleDates() {
  editing.value = !editing.value
  invalid.value = ''
  from.value = dateInput(range.value.since_ms)
  to.value = dateInput(range.value.until_ms + 1)
}
function applyDates() {
  const start = Date.parse(from.value)
  const end = Date.parse(to.value)
  if (!(start >= 0 && start < end && end - start <= 86400000 && end <= clock.now())) {
    invalid.value = '请选择先后有序、已结束且不超过 24 小时的时段。'
    return
  }
  duration.value = end - start
  live.value = false
  load({ since_ms: start, until_ms: end - 1 })
}
function recent(span: number) {
  duration.value = span
  live.value = true
  refresh(false)
}
function pan(shift: number) {
  const until = Math.max(duration.value - 1, range.value.until_ms + shift)
  if (until >= clock.now()) return recent(duration.value)
  live.value = false
  load({ since_ms: until - duration.value + 1, until_ms: until })
}
function refresh(keep = true) {
  const until = Math.floor(clock.now())
  load(live.value ? { since_ms: Math.max(0, until - duration.value + 1), until_ms: until } : range.value, keep)
}
const message = (e: any) => e?.response?.data?.message || e?.message || '读取失败，请重试。'
async function read<T extends InsightSample>(view: 'timeline' | 'matchers' | 'latency' | BreakdownView, bounds: InsightRange, signal: AbortSignal) {
  const { data } = await api.get<T>('/agents/' + encodeURIComponent(props.agentId) + '/oxidns/insights', {
    params: { recorder: props.recorder, view, ...bounds }, signal
  })
  if (data.recorder !== props.recorder) throw new Error('数据来源已更改，请重试。')
  return data
}

// The recorder limits simultaneous reads. Finish the trend first, then
// read only the currently selected panels, one at a time, for that same range.
async function load(next: InsightRange, keep = false) {
  request?.abort()
  const { signal } = request = new AbortController()
  editing.value = false
  loading.value = true
  detailLoading.value = false
  timelineError.value = detailError.value = ''
  if (!keep) {
    details.value = timeline.value = undefined
    range.value = next
  }
  let series: InsightTimeline | undefined
  try {
    series = await read<InsightTimeline>('timeline', next, signal)
  } catch (error) {
    if (!signal.aborted) timelineError.value = message(error)
  }
  if (signal.aborted) return
  timeline.value = series
  range.value = next
  loading.value = false
  details.value = undefined
  void loadDetails()
}
async function loadDetails() {
  request?.abort()
  const { signal } = request = new AbortController()
  detailLoading.value = true
  detailError.value = ''
  const result: Details = { rows: [] }
  try {
    if (panel.value === 'matchers') result.matchers = await read<MatcherStats>('matchers', range.value, signal)
    else if (panel.value === 'latency') result.latency = await read<LatencyStats>('latency', range.value, signal)
    else {
      const views: BreakdownView[] = panel.value === 'ranking' ? ['top_clients', 'top_qnames'] : ['qtype', 'rcode']
      for (const view of views) {
        if (signal.aborted) return
        result.rows.push({ view, data: await read<Breakdown>(view, range.value, signal) })
      }
    }
  } catch (error) {
    if (!signal.aborted) detailError.value = message(error)
  }
  if (signal.aborted) return
  details.value = result
  detailLoading.value = false
}
watch(panel, () => {
  details.value = undefined
  if (!loading.value) void loadDetails()
})
watch(() => [props.agentId, props.instanceId, props.recorder], () => {
  refresh(false)
}, { immediate: true })
watch(() => props.refreshKey, () => refresh())
useIntervalFn(() => {
  if (props.autoRefresh && live.value && !editing.value && !loading.value && !detailLoading.value && !document.hidden) refresh()
}, 60000)
onUnmounted(() => request?.abort())
</script>
