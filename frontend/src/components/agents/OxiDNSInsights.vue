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
        <label class="min-w-0 text-xs max-sm:w-full">开始时间<Input v-model="from" class="mt-1 min-h-11" type="datetime-local" required /></label>
        <label class="min-w-0 text-xs max-sm:w-full">结束时间<Input v-model="to" class="mt-1 min-h-11" type="datetime-local" required /></label>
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
        <OxiDNSInsightChart :data="timeline" :range="range" @pan="pan" @drill="emit('drill', $event)" />
        <p class="num mt-2 mb-0 text-xs" :class="sampleTone(timeline)">{{ coverage(timeline) }}</p>
      </template>
    </SectionCard>
    <SectionCard title="Matcher 匹配器" :icon="ListFilter" help="命中率 = 命中次数 ÷ 检查次数。一次查询可能重复检查。经过覆盖率 = 经过此匹配器的不同查询数 ÷ 样本查询总数，包含未命中。没有标签的匹配器无法筛选。">
      <p v-if="matcherError" role="alert" class="text-sm text-destructive-accent">{{ matcherError }}</p>
      <LoadingRows v-else-if="!matchers && loading" :rows="2" />
      <template v-else-if="matchers">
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
      </template>
    </SectionCard>
    <Button v-if="timelineError || matcherError" variant="outline" class="min-h-11" :disabled="loading" @click="refresh()">重试分析</Button>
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
import SectionCard from '@/components/common/SectionCard.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import LoadingRows from '@/components/common/LoadingRows.vue'
import { useOxiDNSClock } from '@/composables/useOxiDNSClock'
import { formatMonitorNumber as format } from '@/types/oxidnsMonitor'
import { dateInput, durationLabel, sampleRange, timeLabel, type InsightRange, type InsightSample, type InsightTimeline, type MatcherStats } from '@/lib/oxidnsInsights'
import OxiDNSInsightChart from './OxiDNSInsightChart.vue'

const props = defineProps<{
  agentId: string; instanceId: string | null; collectedAt: string; recorder: string; recorders: string[]
  refreshKey?: number; autoRefresh?: boolean
}>()
const emit = defineEmits<{ recorder: [value: string]; drill: [filter: InsightRange & { matcher_tag?: string }] }>()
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
const matchers = ref<MatcherStats>()
const timelineError = ref('')
const matcherError = ref('')
const loading = ref(false)
let request: AbortController | undefined

const ratio = (n: number, total: number) => total ? format(n / total * 100, 2) + '%' : '—'
const sampleTone = (sample: InsightSample) => sample.sample_truncated ? 'text-warning-accent' : 'text-muted-foreground'
function coverage(sample: InsightSample) {
  const summary = '实际记录 ' + timeLabel(sample.sample_since_ms!) + ' – ' + timeLabel(sample.sample_until_ms!)
  return sample.sample_truncated
    ? summary + ' · 已截断，仅统计最新 ' + format(sample.sample_size) + ' 条。可缩短范围或前移查看更早记录。'
    : summary + ' · 共 ' + format(sample.sample_size) + ' 条'
}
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
function load(next: InsightRange, keep = false) {
  request?.abort()
  const controller = request = new AbortController()
  editing.value = false
  loading.value = true
  if (!keep) {
    timeline.value = matchers.value = undefined
    timelineError.value = matcherError.value = ''
    range.value = next
  }
  const read = async <T extends InsightSample>(view: 'timeline' | 'matchers') => {
    const { data } = await api.get<T>('/agents/' + encodeURIComponent(props.agentId) + '/oxidns/insights', {
      params: { recorder: props.recorder, view, ...next }, signal: controller.signal
    })
    if (data.recorder !== props.recorder) throw new Error('数据来源已更改，请重试。')
    return data
  }
  const message = (e: any) => e?.response?.data?.message || e?.message || '读取失败，请重试。'
  void Promise.allSettled([read<InsightTimeline>('timeline'), read<MatcherStats>('matchers')]).then(([series, stats]) => {
    if (controller.signal.aborted) return
    range.value = next
    timeline.value = series.status === 'fulfilled' ? series.value : undefined
    matchers.value = stats.status === 'fulfilled' ? stats.value : undefined
    timelineError.value = series.status === 'rejected' ? message(series.reason) : ''
    matcherError.value = stats.status === 'rejected' ? message(stats.reason) : ''
    loading.value = false
  })
}
watch(() => [props.agentId, props.instanceId, props.recorder], () => {
  refresh(false)
}, { immediate: true })
watch(() => props.refreshKey, () => refresh())
useIntervalFn(() => {
  if (props.autoRefresh && live.value && !editing.value && !loading.value && !document.hidden) refresh()
}, 60000)
onUnmounted(() => request?.abort())
</script>
