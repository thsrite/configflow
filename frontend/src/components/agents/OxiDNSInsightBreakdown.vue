<template>
  <SectionCard class="min-w-0" :title="title" :help="help">
    <p class="num mt-0 mb-2 text-xs" :class="sampleTone(data)">{{ coverage(data) }}</p>
    <template v-if="data.rows.length">
      <div class="flex items-center justify-between gap-2 border-b border-border py-2 text-xs text-muted-foreground">
        <span>{{ ranked ? '按次数排序 · 最多 100 项' : '点击分类查看记录' }}</span>
        <span>次数 / 占比</span>
      </div>
      <div class="max-h-[28rem] overflow-y-auto" role="region" :aria-label="title">
        <button v-for="(row, i) in data.rows.slice(0, expanded ? undefined : 10)" :key="row.key" type="button"
          class="group flex min-h-11 w-full items-center gap-2 rounded-md px-1 py-1 text-left text-[13px] hover:bg-muted focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
          :aria-label="'查看查询记录 ' + label(row.key)" @click="select(row.key)">
          <span v-if="ranked" class="num w-6 shrink-0 text-xs text-muted-foreground">{{ i + 1 }}</span>
          <span class="min-w-0 flex-1 break-all">
            <span v-if="view === 'top_clients' && notes?.[row.key]" class="block">{{ notes[row.key] }}</span>
            <span class="font-mono text-primary-accent underline-offset-4 group-hover:underline">{{ label(row.key) }}</span>
            <span class="mt-1 block h-1 overflow-hidden rounded-full bg-secondary" aria-hidden="true">
              <span class="block h-full rounded-full bg-primary/70" :style="{ width: row.share * 100 + '%' }" />
            </span>
          </span>
          <span class="num text-right">{{ format(row.count) }}<span class="ml-2 inline-block w-16 text-xs text-muted-foreground">{{ format(row.share * 100, 2) }}%</span></span>
        </button>
      </div>
      <Button v-if="data.rows.length > 10" variant="ghost" class="mt-1 min-h-11 w-full text-xs" :aria-expanded="expanded"
        :aria-label="title + (expanded ? '收起' : '查看更多')" @click="expanded = !expanded">
        {{ expanded ? '收起' : '查看更多（共 ' + format(data.rows.length) + ' 项）' }}
        <ChevronDown class="size-4" :class="{ 'rotate-180': expanded }" />
      </Button>
    </template>
    <p v-else-if="data.sample_size" class="text-sm text-muted-foreground">没有可统计的项目。</p>
  </SectionCard>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { ChevronDown } from '@lucide/vue'
import SectionCard from '@/components/common/SectionCard.vue'
import { Button } from '@/components/ui/button'
import { coverage, sampleRange, sampleTone, type Breakdown, type BreakdownView, type InsightRange } from '@/lib/oxidnsInsights'
import { bucketLabels, isResponseBucket, formatDNSCode, formatMonitorNumber as format, type OxiDNSQueryDrill } from '@/types/oxidnsMonitor'

const props = defineProps<{ view: BreakdownView; data: Breakdown; range: InsightRange; notes?: Record<string, string> }>()
const emit = defineEmits<{ drill: [filter: OxiDNSQueryDrill] }>()
const expanded = ref(false)
const ranked = computed(() => props.view === 'top_clients' || props.view === 'top_qnames')
const title = computed(() => ({
  top_clients: '客户端排行', top_qnames: '域名排行', qtype: '查询类型 · QTYPE', rcode: '响应码 · RCODE'
})[props.view])
const help = computed(() => (props.view === 'qtype' || props.view === 'top_qnames'
  ? '逐个问题计数，占比以查询记录数为分母。一条记录可有多个问题，合计可能超过 100%。'
  : '按查询记录计数，占比以样本查询总数为分母。') + '点击一行查看该时段的对应记录。')
function label(key: string) {
  if (props.view !== 'rcode') return key
  return isResponseBucket(key) ? bucketLabels[key] : formatDNSCode(key)
}
function select(key: string) {
  const range = sampleRange(props.data, props.range)
  switch (props.view) {
    case 'top_clients': return emit('drill', { ...range, client_ip: key })
    case 'top_qnames': return emit('drill', { ...range, qname_exact: key })
    case 'qtype': return emit('drill', { ...range, qtype: key })
    case 'rcode': return emit('drill', isResponseBucket(key) ? { ...range, rcode_bucket: key } : { ...range, rcode: key })
  }
}
</script>
