<template>
  <div v-if="error" role="alert" class="mb-4 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-destructive-accent/30 bg-destructive-soft px-4 py-2 text-sm">
    <p class="m-0 min-w-0 flex-1 basis-40 break-words text-destructive-accent">
      {{ error }}<span v-if="loaded">，保留上次读取的结果</span>
    </p>
    <Button type="button" variant="outline" class="min-h-11" :disabled="loading" @click="emit('retry')">
      {{ loading ? '正在重试…' : '重试' }}
    </Button>
  </div>
  <LoadingRows v-else-if="!loaded" :rows="4" />
</template>

<script setup lang="ts">
import { Button } from '@/components/ui/button'
import LoadingRows from './LoadingRows.vue'

defineProps<{ error: string; loading: boolean; loaded: boolean }>()
const emit = defineEmits<{ retry: [] }>()
</script>
