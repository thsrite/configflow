<template>
  <SectionCard title="延迟分布与慢查询" help="P95 表示 95% 的查询耗时不超过这个值。区间含下限、不含上限。慢查询按域名的平均耗时从高到低排列，按每个问题计次，一次请求可能包含多个问题。">
    <p class="num mt-0 mb-3 text-xs" :class="sampleTone(data)">{{ coverage(data) }}</p>
    <div v-if="data.sample_size" class="grid min-w-0 gap-6 lg:grid-cols-2">
      <div class="num min-w-0 text-xs">
        <dl class="m-0 mb-4 flex flex-wrap justify-between gap-3">
          <div v-for="[name, value] in metrics" :key="name">
            <dt class="text-muted-foreground">{{ name }} · ms</dt>
            <dd class="m-0 font-display text-2xl">{{ format(value, 2) }}</dd>
          </div>
        </dl>
        <h3 class="m-0 flex justify-between border-b border-border pb-2 text-xs font-medium text-muted-foreground">
          <span>耗时区间（ms）</span><span>查询次数 / 占比</span>
        </h3>
        <div v-for="(bucket, index) in data.histogram" :key="index" class="flex items-center gap-2 py-2">
          <span class="w-20">{{ interval(index) }}</span>
          <span class="h-3 flex-1 overflow-hidden rounded-xs bg-secondary" aria-hidden="true">
            <span class="block h-full rounded-xs bg-primary/70" :style="{ width: bucket.count / data.sample_size * 100 + '%' }" />
          </span>
          <span class="w-12 text-right">{{ format(bucket.count) }}</span>
          <span class="w-14 text-right text-muted-foreground">{{ format(bucket.count * 100 / data.sample_size, 2) }}%</span>
        </div>
      </div>
      <div class="min-w-0">
        <h3 class="m-0 mb-1 text-sm font-semibold">慢查询排行</h3>
        <p class="mt-0 mb-2 text-xs text-muted-foreground">按平均耗时排列，最多 100 项。点击域名查看该时段内的全部相关记录。</p>
        <div v-if="data.slow_top.length" class="max-h-96 overflow-y-auto" role="region" aria-label="慢查询排行">
          <table class="num w-full table-fixed text-right text-xs">
            <thead class="sticky top-0 bg-card text-muted-foreground">
              <tr><th class="py-2 text-left font-medium">域名</th><th class="w-[16%] font-medium">次数</th>
                <th class="w-[22%] font-medium">平均 ms</th><th class="w-[22%] font-medium">最大 ms</th></tr>
            </thead>
            <tbody>
              <tr v-for="row in data.slow_top" :key="row.qname" class="break-all border-t border-border">
                <td>
                  <button type="button" class="min-h-11 w-full text-left font-mono text-primary-accent underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
                    :aria-label="'查看查询记录 ' + row.qname" @click="emit('drill', { ...sampleRange(data, range), qname_exact: row.qname })">{{ row.qname }}</button>
                </td>
                <td>{{ format(row.count) }}</td><td>{{ format(row.avg_ms, 2) }}</td><td>{{ format(row.max_ms) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-else class="text-sm text-muted-foreground">没有可统计的域名。</p>
      </div>
    </div>
  </SectionCard>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import SectionCard from '@/components/common/SectionCard.vue'
import { coverage, sampleRange, sampleTone, type InsightRange, type LatencyStats } from '@/lib/oxidnsInsights'
import { formatMonitorNumber as format, type OxiDNSQueryDrill } from '@/types/oxidnsMonitor'

const props = defineProps<{ data: LatencyStats; range: InsightRange }>()
const emit = defineEmits<{ drill: [filter: OxiDNSQueryDrill] }>()
const metrics = computed(() => {
  const data = props.data
  return [['平均', data.avg_ms], ['P50', data.p50_ms], ['P95', data.p95_ms], ['P99', data.p99_ms], ['最大', data.max_ms]] as const
})
function interval(index: number) {
  const histogram = props.data.histogram
  const lower = histogram[index - 1]?.lt_ms ?? 0
  const upper = histogram[index].lt_ms
  return upper === null ? '≥ ' + lower : lower + ' – ' + upper
}
</script>
