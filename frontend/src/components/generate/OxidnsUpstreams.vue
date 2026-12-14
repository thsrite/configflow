<template>
  <div class="@container min-w-0 space-y-5 max-sm:space-y-0">
    <div role="group" aria-label="选择 DNS 上游" class="grid grid-cols-3 gap-1 rounded-lg bg-muted/60 p-1 max-sm:flex max-sm:gap-5 max-sm:rounded-none max-sm:border-b max-sm:border-border max-sm:bg-transparent max-sm:p-0">
      <Button v-for="group in upstreamGroups" :key="group.source" type="button" variant="ghost" :aria-pressed="active === group.source"
        class="h-auto min-w-0 flex-col items-start gap-1 border px-2 py-2 @xl:px-4 max-sm:min-h-11 max-sm:flex-row max-sm:items-center max-sm:rounded-none max-sm:border-0 max-sm:border-b-2 max-sm:bg-transparent max-sm:px-1 max-sm:text-[13px] max-sm:shadow-none max-sm:aria-pressed:border-primary-accent max-sm:aria-pressed:text-primary-accent max-sm:aria-pressed:font-semibold"
        :aria-label="phone ? group.label + ' DNS，' + group.status : undefined"
        :class="active === group.source ? 'border-border bg-card text-foreground shadow-sm' : 'border-transparent text-muted-foreground'"
        @click="active = group.source">
        <template v-if="phone">
          {{ group.label }}
          <span class="text-xs tabular-nums" :class="group.issue && 'text-destructive-accent'">{{ group.issue ? '需修正' : custom(group.dns) ? '自定义' : group.addresses.length }}</span>
        </template>
        <template v-else>
          <span :class="active === group.source && 'text-primary-accent'">{{ group.label }} DNS</span>
          <span class="max-w-full text-left text-xs font-normal whitespace-normal" :class="group.issue ? 'text-destructive-accent' : 'text-muted-foreground'">{{ group.status }}</span>
        </template>
      </Button>
    </div>
    <section v-for="group in upstreamGroups" v-show="group.source === active" :key="group.source" class="min-w-0 space-y-4 max-sm:space-y-0">
      <button v-if="phone" type="button" class="flex min-h-11 w-full items-center justify-between gap-2 rounded-sm text-[13px] hover:bg-accent focus-visible:ring-2 focus-visible:ring-primary-accent focus-visible:outline-none"
        :aria-expanded="expanded[group.source]" :aria-controls="'oxi-strategy-' + group.source" @click="expanded[group.source] = !expanded[group.source]">
        查询策略
        <span class="flex items-center gap-1 font-medium text-primary-accent">{{ group.summary }}<ChevronDown class="size-3.5" :class="expanded[group.source] && 'rotate-180'" /></span>
      </button>
      <p v-if="phone && !expanded[group.source] && group.strategyError" role="alert" class="pb-2 text-xs text-destructive-accent">{{ group.strategyError }}</p>
      <div v-show="!phone || expanded[group.source]" :id="'oxi-strategy-' + group.source" class="grid min-w-0 gap-3 max-sm:gap-1 max-sm:border-b max-sm:border-border max-sm:pb-2 @xl:grid-cols-2 max-sm:[&_.cf-form-field]:grid max-sm:[&_.cf-form-field]:grid-cols-[minmax(0,1fr)_auto] max-sm:[&_.cf-form-field>p]:col-span-2 max-sm:[&_.cf-form-field]:items-center max-sm:[&_.cf-form-field]:gap-y-0" :class="group.balanced && '@3xl:grid-cols-3'">
        <FormField v-if="!custom(group.dns)" :label="group.label + '查询方式'" :hint="group.hint" persistent-hint
          :help="optionHelp('同一类上游有多个 DNS 地址时选择。', '并发查询把地址放在一个 forward 中。负载均衡会为每个地址或每组地址自动创建一个 forward，再由 load_balance 每次选一个。')">
          <OxidnsEditorModeToggle class="self-start sm:h-11" :label="group.label + '查询方式'" :disabled="disabled || (group.grouped && !!errors[group.groups])"
            :model-value="group.balanced ? 'balance' : 'concurrent'"
            :options="[{ value: 'concurrent', label: '并发查询' }, { value: 'balance', label: '负载均衡', disabled: group.addresses.length < 2 && !group.balanced }]"
            @update:model-value="value => switchMode(group, value === 'balance')" />
        </FormField>
        <FormField v-if="group.balanced" label="分配对象" :hint="group.grouped ? '组内最多同时查 32 个地址。' : '每个地址独立参与分配。'" persistent-hint
          :help="optionHelp('需要多个上游一起处理一次查询时选按组分配。', '首次按列表顺序分成两组，可调整成员。切回按地址分配会合并列表并重置权重。')">
          <OxidnsEditorModeToggle class="self-start sm:h-11" :label="group.label + '分配对象'" :disabled="disabled || !!errors[group.dns] || !!errors[group.groups]"
            :model-value="group.grouped ? 'group' : 'address'"
            :options="[{ value: 'address', label: '按地址' }, { value: 'group', label: '按组分配', disabled: group.addresses.length < 2 }]"
            @update:model-value="value => switchGrouping(group, value === 'group')" />
        </FormField>
        <OxidnsFields :key="group.balanced ? 'strategy' : 'concurrent'" :settings="{ ...draft }" :fields="group.controlFields" v-bind="fieldProps" @change="(key, value) => edit(group, key, value)" @error="report" @navigate="navigate" />
      </div>
      <OxidnsUpstreamGroups v-if="group.grouped" :id="'oxi-' + group.source" :label="group.label" :dns="draft[group.dns]" :groups="group.partitions"
        :weights="group.weighted ? draft[group.weights] : undefined" :disabled="disabled"
        @change="(dns, groups, weights) => editGroups(group, dns, groups, weights)" @error="report(group.groups, $event)" />
      <OxidnsFields v-else :settings="{ ...draft }" :fields="group.addressFields" v-bind="fieldProps" @change="(key, value) => edit(group, key, value)" @error="report" @navigate="navigate" />
      <OxidnsUpstreamWeights v-if="group.weighted" :input-id="'oxi-' + group.weights + '-'" :label="group.label" :addresses="group.targets" :weights="draft[group.weights] || []" :disabled="disabled" @change="emit('change', group.weights, $event)" @error="report(group.weights, $event)" />
      <OxidnsFields v-if="group.extra.length" class="border-t border-border pt-4 max-sm:mt-2 max-sm:pt-2" :settings="{ ...draft }" :fields="group.extra" v-bind="fieldProps" @change="change" @error="report" @navigate="navigate" />
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { ChevronDown } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { upstreamFields as sourceUpstreamFields, type OxidnsField } from '@/lib/oxidns'
import { optionCopy, optionHelp } from '@/lib/optionCopy'
import OxidnsFields, { type OxidnsFieldCapability } from './OxidnsFields.vue'
import OxidnsUpstreamGroups from './OxidnsUpstreamGroups.vue'
import FormField from '@/components/common/FormField.vue'
import OxidnsEditorModeToggle from './OxidnsEditorModeToggle.vue'
import OxidnsUpstreamWeights from './OxidnsUpstreamWeights.vue'
import { upstreamSources, upstreamAddresses, alignWeights, type UpstreamGroup } from '@/lib/oxidnsUpstreamStrategy'

const props = defineProps<{ draft: Record<string, any>; custom: (path: string) => boolean; errors: Record<string, string>; capabilities: Record<string, OxidnsFieldCapability>; disabled?: boolean; navigationDisabled?: boolean }>()
const emit = defineEmits<{ change: [path: string, value: unknown]; batch: [patch: Record<string, unknown>]; error: [path: string, error: string]; navigate: [path: string] }>()
const change = (path: string, value: unknown) => emit('change', path, value)
const report = (path: string, message: string) => emit('error', path, message)
const navigate = (path: string) => emit('navigate', path)
const fieldProps = computed(() => ({ disabled: props.disabled, capabilities: props.capabilities, navigationDisabled: props.navigationDisabled }))
const upstreamDescriptions: Record<string, ReturnType<typeof optionCopy>> = {
  local_dns: optionCopy('为已选直连 DNS 的域名查询网站地址。', '需要设置当前配置中直连域名查询所使用的服务器。', '逐条添加正在使用的地址，展开可调整连接参数，也可切换 YAML 编辑完整上游对象。这里编辑现有配置，不会因清空列表自动补入默认地址。'),
  remote_dns: optionCopy('设置代理分流的查询上游，临时地址由它提供。', '需要调整代理分流所用上游，Fake-IP 须由外部上游提供。', '逐条填写当前上游。域名地址可用引导 DNS 或指定连接 IP，避免循环解析；标为代理 DNS 不会自动让连接走代理。'),
}
const upstreamFields = sourceUpstreamFields.map(field => upstreamDescriptions[field.path] ? { ...field, ...upstreamDescriptions[field.path], emptyHint: '尚未配置上游，点击添加上游填写地址。' } : field)
const phone = useMediaQuery('(width < 640px)')
const expanded = reactive<Record<string, boolean>>({ local: false, remote: false, fallback: false })
const active = ref<string>('local')
const upstreamGroups = computed(() => upstreamSources.map(source => {
  const draft = props.draft
  const label = { local: '直连', remote: '代理', fallback: '备用' }[source]
  const dns = source + '_dns', mode = source + '_strategy', weights = source + '_weights'
  const addresses = upstreamAddresses(draft[dns])
  const strategy = draft[mode] || 'concurrent'
  const balanced = !props.custom(dns) && strategy !== 'concurrent'
  const groups = source + '_groups'
  const partitions: UpstreamGroup[] = balanced ? draft[groups] || [] : []
  const grouped = Boolean(partitions.length)
  const target = grouped ? '组' : '个地址'
  const controlFields: OxidnsField[] = balanced ? [{
    path: mode, label: label + '分配策略', wide: true,
    options: [{ value: 'round_robin', label: '轮询' }, { value: 'random', label: '随机' }, { value: 'weighted_random', label: '加权随机' }],
    ...optionCopy(strategy === 'round_robin' ? '按顺序轮流选一' + target + '。' : strategy === 'random' ? '随机选一' + target + '，机会相同。' : '权重越高，被选中的机会越大。', '要控制多家上游如何分担查询时设置。', '轮询依次分配。随机和加权随机按概率分配，短时间内次数可能不均等。'),
  }] : upstreamFields.filter(field => field.path === source + '_concurrent').map(field => ({ ...field, wide: true }))
  const extra = upstreamFields.filter(field => source === 'remote' ? field.path === 'remote_ttl' : source === 'fallback' && ['fallback_threshold', 'always_standby'].includes(field.path))
  const count = addresses.length
  const title = { round_robin: '轮询', random: '随机', weighted_random: '加权随机' }[strategy as string]
  const concurrent = draft[source + '_concurrent']
  const summary = props.custom(dns) ? '自定义配置' : balanced
    ? ['负载均衡', grouped ? '按组' : '按地址', title].join(' · ')
    : concurrent == null || props.custom(source + '_concurrent') ? '并发查询' : '并发查询 · ' + concurrent
  const strategyError = props.errors[mode] || props.errors[source + '_concurrent']
  const issue = Object.entries(props.errors).some(([key, message]) => key.startsWith(source + '_') && message)
  const status = issue ? '请检查输入' : props.custom(dns) ? '自定义配置' : !count ? '未配置' :
    grouped ? count + ' 个地址 · ' + partitions.length + ' 组' : count + ' 个地址 · ' + (title || '并发')
  const hint = count < 2 ? '添加两个或更多地址，便可分摊查询。' : grouped ? '每次选一组，再按该组的并发数查询。' :
    balanced ? '每次只向一个地址发出查询。' : '并发数为 1 时，每次随机询问一家。'
  const targets = grouped ? partitions.map((g, i) => '第 ' + (i + 1) + ' 组 · ' + g.size + ' 个地址') : addresses
  return { source, label, dns, mode, weights, addresses, balanced, weighted: balanced && strategy === 'weighted_random', hint,
    groups, partitions, grouped, targets, status, summary, strategyError, issue, addressFields: upstreamFields.filter(field => field.path === dns), controlFields, extra }
}))
type Group = typeof upstreamGroups.value[number]

function switchMode(g: Group, balanced: boolean) {
  if (g.balanced === balanced) return
  if (g.grouped && props.errors[g.groups]) return
  if (g.grouped || props.draft[g.groups]) {
    emit('batch', { [g.mode]: balanced ? 'round_robin' : 'concurrent', [g.groups]: [] })
  } else change(g.mode, balanced ? 'round_robin' : 'concurrent')
}
function switchGrouping(g: Group, grouped: boolean) {
  if (g.grouped === grouped) return
  const count = g.addresses.length
  const sizes = [Math.ceil(count / 2), Math.floor(count / 2)]
  const groups = grouped ? sizes.map(size => ({size, concurrent: Math.min(2, size)})) : []
  const patch: Record<string, unknown> = { [g.groups]: groups, [g.dns]: props.draft[g.dns] }
  if (g.weighted) patch[g.weights] = Array(grouped ? groups.length : count).fill(1)
  emit('batch', patch)
}
function editGroups(g: Group, dns: string, groups: UpstreamGroup[], weights: number[]) {
  const patch: Record<string, unknown> = { [g.dns]: dns, [g.groups]: groups }
  if (g.weighted) patch[g.weights] = weights
  if (!dns) patch[g.mode] = 'concurrent'
  emit('batch', patch)
}
function edit(g: Group, path: string, value: unknown) {
  if (path === g.mode && value === 'weighted_random') {
    emit('batch', { [path]: value, [g.weights]: g.targets.map(() => 1) })
  } else if (path === g.dns && g.balanced && !upstreamAddresses(value).length) {
    emit('batch', { [path]: value, [g.mode]: 'concurrent', [g.groups]: [] })
  } else if (path === g.dns && g.weighted) {
    emit('batch', { [path]: value, [g.weights]: alignWeights(g.addresses, upstreamAddresses(value), props.draft[g.weights]) })
  } else change(path, value)
}
</script>
