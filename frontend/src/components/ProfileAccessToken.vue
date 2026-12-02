<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { profileApi } from '@/api'
import { Button } from '@/components/ui/button'
import { copyText } from '@/lib/clipboard'
import { confirmDanger, notify } from '@/lib/feedback'

const props = defineProps<{ profileId: string; profileName: string }>()
const token = ref('')
const status = ref<'loading' | 'ready' | 'failed'>('loading')
const busy = ref(false)

async function load() {
  status.value = 'loading'
  try {
    token.value = (await profileApi.accessToken(props.profileId)).data.access_token
    status.value = 'ready'
  } catch {
    status.value = 'failed'
  }
}
onMounted(load)

async function change(clear: boolean) {
  const action = clear ? '清除' : token.value ? '重新生成' : '生成'
  if (token.value && !await confirmDanger(`${action}后，使用「${props.profileName}」旧专属令牌的链接将失效。`, {
    title: `${action}专属访问令牌`, confirmText: action,
  })) return
  busy.value = true
  try {
    const response = clear ? await profileApi.clearAccessToken(props.profileId) : await profileApi.generateAccessToken(props.profileId)
    token.value = response.data.access_token
    notify.success(`专属访问令牌已${action}`)
  } catch {
    notify.error(`${action}专属访问令牌失败`)
  } finally {
    busy.value = false
  }
}

async function copy() {
  try {
    await copyText(token.value)
    notify.success('专属访问令牌已复制')
  } catch {
    notify.error('复制专属访问令牌失败')
  }
}
</script>

<template>
  <section class="space-y-2" aria-label="专属访问令牌">
    <div class="flex flex-wrap items-baseline gap-x-2">
      <h3 class="m-0 text-[13px] font-medium">专属访问令牌</h3>
      <span class="text-xs text-muted-foreground" role="status">
        {{ status === 'failed' ? '读取失败' : status === 'loading' ? '读取中…' : token ? '已设置' : '未设置' }}
      </span>
    </div>
    <div v-if="status === 'ready'" class="flex flex-wrap gap-1.5">
      <Button v-if="token" variant="outline" size="sm" :disabled="busy" @click="copy">复制令牌</Button>
      <Button variant="outline" size="sm" :disabled="busy" @click="change(false)">{{ token ? '重新生成' : '生成令牌' }}</Button>
      <Button v-if="token" variant="ghost" size="sm" :disabled="busy" @click="change(true)">清除</Button>
    </div>
    <p v-if="status === 'ready' && !token" class="m-0 text-xs leading-relaxed text-muted-foreground">
      未开启登录且未设置主令牌时，任何人都能下载配置。
    </p>
  </section>
</template>
