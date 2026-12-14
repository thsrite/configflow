<template>
  <div class="min-w-0 space-y-2 max-sm:mt-3 max-sm:space-y-1" role="group" :aria-label="label + '上游权重'">
    <div class="grid grid-cols-[minmax(0,1fr)_7rem_4rem] max-sm:grid-cols-[minmax(0,1fr)_6rem_3.5rem] items-center gap-2 text-xs text-muted-foreground">
      <span>上游地址</span><span>权重</span><span class="text-right">预计占比</span>
    </div>
    <div v-for="(addr, i) in addresses" :key="i" class="grid grid-cols-[minmax(0,1fr)_7rem_4rem] max-sm:grid-cols-[minmax(0,1fr)_6rem_3.5rem] items-center gap-2">
      <span class="truncate font-mono text-xs max-sm:break-all max-sm:whitespace-normal" :title="addr">{{ addr }}</span>
      <Input :id="inputId + i" :aria-label="label + '上游 ' + (i + 1) + ' 权重'" class="min-h-11 font-mono" inputmode="numeric"
        :disabled="disabled" :aria-invalid="!valid(values[i])" :model-value="values[i]" @update:model-value="update(i, String($event))" />
      <span class="text-right text-xs tabular-nums">{{ total ? (Number(values[i]) / total * 100).toFixed(1) + '%' : '—' }}</span>
    </div>
    <p v-if="!total && addresses.length" role="alert" class="text-xs text-destructive-accent">{{ message }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch, onUnmounted } from 'vue'
import { Input } from '@/components/ui/input'
const props = defineProps<{ label: string; inputId: string; addresses: string[]; weights: number[]; disabled?: boolean }>()
const emit = defineEmits<{ change: [weights: number[]]; error: [message: string] }>()
const values = ref<string[]>([])
const message = '权重必须是 1 到 4294967295 之间的整数。'
const valid = (value: string) => /^\d+$/.test(value) && Number(value) >= 1 && Number(value) <= 4294967295
const total = computed(() => values.value.every(valid) ? values.value.reduce((sum, v) => sum + Number(v), 0) : 0)
watch(() => JSON.stringify([props.addresses, props.weights]), () => {
  values.value = props.addresses.map((_, i) => String(props.weights[i] ?? 1))
  emit('error', '')
}, { immediate: true })
function update(i: number, value: string) {
  values.value[i] = value
  if (!total.value) return emit('error', message)
  emit('change', values.value.map(Number))
  emit('error', '')
}
onUnmounted(() => emit('error', ''))
</script>
