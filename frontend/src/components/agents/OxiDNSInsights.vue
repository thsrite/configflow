<template>
  <div class="min-w-0 space-y-4 max-sm:space-y-2">
    <SectionCard title="查询趋势" :icon="ChartColumn" help="使用设备时间计算最近范围，日期和时间按浏览器本地时区显示。查询量包含异常。异常按出错、无响应、SERVFAIL 的顺序归类，每条记录只计一次。平均延迟按各时段的查询量加权计算。">
      <template #actions>
        <Select v-if="recorders.length > 1" :model-value="recorder" @update:model-value="emit('recorder', String($event))">
          <SelectTrigger aria-label="分析数据来源" class="min-h-11 max-w-48"><SelectValue /></SelectTrigger>
          <SelectContent><SelectItem v-for="tag in recorders" :key="tag" :value="tag">{{ tag }}</SelectItem></SelectContent>
        </Select>
        <div class="flex flex-wrap items-center gap-1">
          <Button v-for="span in presets" :key="span" variant="ghost" size="sm" class="min-h-11 px-2 text-xs"
            :class="{ 'bg-primary-soft text-primary-accent': live && duration === span }"
            :aria-pressed="live && duration === span" @click="recent(span)">{{ durationLabel(span) }}</Button>
          <Button variant="outline" size="sm" class="min-h-11 text-xs" :aria-expanded="editing" @click="toggleDates">
            <CalendarDays />指定日期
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
    <SectionCard v-if="matchers" title="Matcher 匹配器" :icon="ListFilter" help="命中率 = 命中次数 ÷ 检查次数。一次查询可能重复检查。经过覆盖率 = 经过此匹配器的不同查询数 ÷ 样本查询总数，包含未命中。没有标签的匹配器无法筛选。">
      <p v-if="matchers.sample_size" class="num mt-0 mb-2 text-xs" :class="sampleTone(matchers)">{{ coverage(matchers) }}</p>
      <p v-if="!matchers.stats.length" class="m-0 py-3 text-sm text-muted-foreground">这个时段没有记录匹配器步骤。</p>
      <template v-else>
        <p class="mt-0 mb-2 text-xs text-muted-foreground">点击标签查看命中记录。一次查询可以检查多次，经过覆盖率按查询去重。</p>
        <div class="max-h-96 overflow-y-auto" role="region" aria-label="匹配器统计" tabindex="0">
          <table class="w-full table-fixed text-left text-[13px] max-sm:text-xs">
            <thead class="sticky top-0 bg-card text-xs text-muted-foreground">
              <tr><th class="py-2 font-medium">匹配器标签</th><th class="w-[30%] text-right font-medium">命中率<br />命中 / 检查</th>
                <th class="w-[34%] text-right font-medium">经过覆盖率<br />经过 / 查询</th></tr>
            </thead>
            <tbody>
              <tr v-for="row in matchers.stats" :key="row.tag ?? ''" class="border-t border-border">
                <td class="break-all font-mono">
                  <button v-if="row.tag && row.matched" class="min-h-11 w-full text-left text-primary-accent underline-offset-4 hover:underline"
                    :aria-label="'查看命中记录 ' + row.tag" @click="drillMatcher(row.tag)">{{ row.tag }}</button>
                  <span v-else>{{ row.tag ?? '无标签' }}</span>
                </td>
                <td class="num py-2 text-right">{{ ratio(row.matched, row.checked) }}
                  <span class="block break-words text-xs text-muted-foreground">{{ format(row.matched) }} / {{ format(row.checked) }}</span></td>
                <td class="num py-2 text-right">{{ ratio(row.query_total, matchers.sample_size) }}
                  <span class="block break-words text-xs text-muted-foreground">{{ format(row.query_total) }} / {{ format(matchers.sample_size) }}</span></td>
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
  coverage, dateInput, durationLabel, sampleRange, sampleTone, timeLabel, type Breakdown, type BreakdownView,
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
