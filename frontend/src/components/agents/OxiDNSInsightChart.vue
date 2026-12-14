<template>
  <div class="num text-xs text-muted-foreground">
    <div class="mb-3 flex flex-wrap items-baseline gap-x-6 gap-y-2">
      <span>查询量 <b class="font-display text-2xl text-foreground">{{ format(data.sample_size) }}</b></span>
      <span>平均延迟 <b class="font-display text-2xl text-success-accent">{{ format(average, 2) }}</b> ms</span>
      <span :class="{ 'text-destructive-accent': totals.failures }">异常 <b class="font-display text-2xl">{{ format(totals.failures) }}</b></span>
      <span class="flex flex-wrap gap-x-4 gap-y-1">
        <span>出错 {{ format(totals.errors) }}</span>
        <span>无响应 {{ format(totals.silent) }}</span>
        <span>SERVFAIL {{ format(totals.servfail) }}</span>
      </span>
    </div>
    <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
      <span class="flex items-center gap-1.5"><span class="size-2.5 rounded-xs bg-primary" />查询量（左轴）</span>
      <div class="flex items-center gap-1.5">
        <span class="h-0.5 w-4 bg-success-accent" />右轴
        <Segmented v-model="metric" label="延迟折线" :options="metrics" class="[&_button]:px-2 [&_button]:text-xs" />
      </div>
      <span class="flex items-center gap-1.5"><span class="size-2 rounded-full bg-destructive-accent" />有异常</span>
      <span class="ml-auto">每格 {{ durationLabel(data.bucket_ms) }}</span>
    </div>
    <div class="mt-3 flex justify-between">
      <span>{{ format(peakCount) }} 次</span><span>{{ format(peakDelay, 2) }} ms</span>
    </div>
    <div class="relative mt-1 overflow-hidden border-y border-border">
      <div class="absolute inset-x-0 top-1/2 border-t border-dashed border-border" />
      <div class="relative flex h-44 touch-pan-y select-none cursor-grab active:cursor-grabbing" aria-label="查询趋势，左右拖动平移时间轴"
        :style="{ transform: 'translateX(' + offset + 'px)' }"
        @pointerdown="start" @pointermove="move" @pointerup="finish" @pointercancel="cancel" @pointerleave="hover = null">
        <button v-for="(b, i) in buckets" :key="i" type="button"
          class="relative flex min-w-0 flex-1 items-end justify-center focus-visible:bg-accent focus-visible:outline-ring focus-visible:outline-1 focus-visible:-outline-offset-1"
          :class="hover === i ? 'bg-muted' : ''" :aria-label="describe(b)" :aria-disabled="!b.point" :tabindex="i === firstActive ? 0 : -1"
          @keydown.left.prevent="focusSibling($event, -1)" @keydown.right.prevent="focusSibling($event, 1)"
          @pointerenter="hover = i" @focus="hover = i" @blur="hover = null" @click="activate($event, b)">
          <span v-if="b.point" class="relative w-[72%] max-w-16 rounded-t-xs bg-primary/55"
            :class="{ 'bg-primary': hover === i }" :style="{ height: Math.max(0.8, 100 * b.point.total / peakCount) + '%' }">
            <span v-if="b.failures" class="absolute bottom-1 left-1/2 size-2 -translate-x-1/2 rounded-full bg-destructive-accent ring-1 ring-card" />
          </span>
        </button>
        <svg class="pointer-events-none absolute inset-0 h-full w-full" viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
          <path :d="line" fill="none" stroke="var(--success-accent)" stroke-width="2" vector-effect="non-scaling-stroke" />
        </svg>
        <span v-for="dot in dots" :key="dot.x" class="pointer-events-none absolute size-1.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-success-accent"
          :style="{ left: dot.x + '%', top: dot.y + '%' }" />
      </div>
    </div>
    <div class="mt-1 flex justify-between gap-1">
      <span>{{ timeLabel(visible.since_ms) }}</span>
      <span class="max-sm:hidden">{{ timeLabel((visible.since_ms + visible.until_ms) / 2, false) }}</span>
      <span>{{ timeLabel(visible.until_ms) }}</span>
    </div>
    <div class="mt-3 flex min-h-11 flex-wrap items-center justify-between gap-x-3 rounded-md bg-muted/60 px-3 py-2">
      <span v-if="focused" :class="{ 'text-destructive-accent': focused.failures }">{{ describe(focused) }}</span>
      <span v-else>左右拖动平移时间轴，点击有查询的时段查看记录。</span>
      <span v-if="!focused" class="max-sm:hidden">空白时段无记录</span>
      <div class="flex w-full items-center justify-between gap-2 sm:hidden">
        <Button variant="ghost" class="size-11" aria-label="上一格" :disabled="selected === 0" @click="step(-1)"><ChevronLeft /></Button>
        <Button variant="outline" class="min-h-11 flex-1 text-xs" :disabled="!focused?.point" @click="focused && activate($event, focused)">查看这格记录</Button>
        <Button variant="ghost" class="size-11" aria-label="下一格" :disabled="selected === buckets.length - 1" @click="step(1)"><ChevronRight /></Button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import Segmented from '@/components/common/Segmented.vue'
import { Button } from '@/components/ui/button'
import { formatMonitorNumber as format } from '@/types/oxidnsMonitor'
import { durationLabel, insightBuckets, sampleRange, timeLabel, type InsightRange, type InsightTimeline } from '@/lib/oxidnsInsights'

const props = defineProps<{ data: InsightTimeline; range: InsightRange }>()
const emit = defineEmits<{ drill: [range: InsightRange]; pan: [shift: number] }>()
const visible = computed(() => sampleRange(props.data, props.range))
const buckets = computed(() => insightBuckets(props.data, props.range))
type Bucket = ReturnType<typeof insightBuckets>[number]
const hover = ref<number | null>(null)
const firstActive = computed(() => buckets.value.findIndex(b => b.point))
const selected = ref<number | null>(null)
const focused = computed(() => buckets.value[hover.value ?? selected.value ?? -1])
watch(buckets, () => { selected.value = hover.value = null })
function step(direction: number) {
  const i = selected.value
  selected.value = i === null ? (direction < 0 ? buckets.value.length - 1 : 0) : i + direction
}
function focusSibling(event: KeyboardEvent, direction: number) {
  const button = event.currentTarget as HTMLElement
  const sibling = direction < 0 ? button.previousElementSibling : button.nextElementSibling
  if (sibling instanceof HTMLButtonElement) sibling.focus()
}
const totals = computed(() => props.data.points.reduce((sum, point) => ({
  errors: sum.errors + point.error_count, silent: sum.silent + point.no_response_count,
  servfail: sum.servfail + point.servfail_count, elapsed: sum.elapsed + point.avg_ms * point.total,
  failures: sum.failures + point.error_count + point.no_response_count + point.servfail_count
}), { errors: 0, silent: 0, servfail: 0, elapsed: 0, failures: 0 }))
const average = computed(() => totals.value.elapsed / props.data.sample_size)
const peakCount = computed(() => Math.max(1, ...props.data.points.map(p => p.total)))
const metrics = [{ value: 'avg_ms', label: '平均延迟' }, { value: 'p95_ms', label: 'P95 延迟' }] as const satisfies Array<{ value: string; label: string }>
const metric = defineModel<'avg_ms' | 'p95_ms'>('metric', { default: 'avg_ms' })
const peakDelay = computed(() => Math.max(1, Math.ceil(Math.max(...props.data.points.map(p => p[metric.value])) * 1.05)))
const dots = computed(() => buckets.value.flatMap(({ point }, i) => point ? [{
  x: 100 * (i + 0.5) / buckets.value.length, y: 100 - 100 * point[metric.value] / peakDelay.value,
  start: !buckets.value[i - 1]?.point
}] : []))
const line = computed(() => dots.value.map(p => (p.start ? 'M' : 'L') + p.x + ',' + p.y).join(' '))
function describe(b: Bucket) {
  const p = b.point
  const title = timeLabel(b.since_ms, false) + ' – ' + timeLabel(b.until_ms, false)
  if (!p) return title + ' · 无记录'
  return title + (p.partial ? '（部分时段）' : '') + ' · ' + format(p.total) + ' 次 · 平均 ' + format(p.avg_ms, 2)
    + ' ms · P95 ' + format(p.p95_ms) + ' ms · 出错 ' + p.error_count + ' · 无响应 ' + p.no_response_count + ' · SERVFAIL ' + p.servfail_count
}

let drag: { x: number; width: number; id: number } | undefined
let dragged = false
const offset = ref(0)
function start(event: PointerEvent) {
  if (!event.isPrimary || event.button !== 0) return
  dragged = false
  drag = { x: event.clientX, width: (event.currentTarget as HTMLElement).clientWidth, id: event.pointerId }
  const target = event.target as HTMLElement
  target.setPointerCapture(event.pointerId)
}
function move(event: PointerEvent) {
  if (!drag || event.pointerId !== drag.id) return
  const dx = event.clientX - drag.x
  if (Math.abs(dx) >= 6) dragged = true
  if (dragged) offset.value = dx
}
function finish(event: PointerEvent) {
  if (!drag || event.pointerId !== drag.id) return
  move(event)
  const distance = Math.round(-offset.value / drag.width * (visible.value.until_ms - visible.value.since_ms + 1))
  cancel()
  if (distance) emit('pan', distance)
}
function cancel() {
  drag = undefined
  offset.value = 0
}
function activate(event: MouseEvent, b: Bucket) {
  if (b.point && (!dragged || event.detail === 0)) emit('drill', { since_ms: b.since_ms, until_ms: b.until_ms })
}
</script>
