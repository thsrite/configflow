<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { LoaderCircle, LockKeyhole } from '@lucide/vue'
import { authApi, endSession, type AccountSource } from '@/api/auth'
import { notify } from '@/lib/feedback'
import SectionCard from '@/components/common/SectionCard.vue'
import FormField from '@/components/common/FormField.vue'
import AccountForm from './AccountForm.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

const source = ref<AccountSource>()
const failed = ref('')
const username = ref(localStorage.getItem('username') || '')
const disabling = ref(false)
const currentForDisable = ref('')
const turningOff = ref(false)
const disableError = ref('')
const resetCommand = 'docker exec -it config-flow configflow reset-password'
const renameCommand = 'docker exec -it config-flow configflow reset-username 新用户名'

async function load() {
  failed.value = ''
  try {
    const { data } = await authApi.status()
    source.value = data.accountSource ?? (data.authEnabled ? 'env' : 'none')
  } catch (failure: any) {
    failed.value = failure?.response?.data?.message || '读取登录设置失败。'
  }
}

function saved(name: string) {
  const first = source.value === 'none'
  username.value = name
  source.value = 'panel'
  notify.success(first ? '已开启登录' : '已更新登录账号，其他已登录的浏览器需要重新登录')
}

async function turnOff() {
  disableError.value = ''
  if (!currentForDisable.value) { disableError.value = '请输入当前密码。'; return }
  turningOff.value = true
  try {
    await authApi.clearAccount(currentForDisable.value)
    endSession()
    source.value = 'none'
    disabling.value = false
    currentForDisable.value = ''
    notify.success('已关闭登录')
  } catch (failure: any) {
    disableError.value = failure?.response?.data?.message || '关闭失败，请重试。'
  } finally {
    turningOff.value = false
  }
}

onMounted(load)
</script>

<template>
  <SectionCard title="登录与安全" :icon="LockKeyhole" class="min-w-0" data-login-security>
    <p v-if="failed" role="alert" class="m-0 text-sm text-destructive-accent">{{ failed }}</p>
    <p v-else-if="!source" role="status" class="m-0 flex items-center gap-2 text-sm text-muted-foreground"><LoaderCircle class="size-4 animate-spin" />正在读取…</p>
    <div v-else-if="source === 'env'" class="grid gap-2 text-sm leading-relaxed">
      <p class="m-0">已开启登录。账号由环境变量 <code class="font-mono text-xs">ADMIN_USERNAME</code>、<code class="font-mono text-xs">ADMIN_PASSWORD</code> 管理，这里不能修改。</p>
      <p class="m-0 text-xs text-muted-foreground">要改用这里管理：从容器配置中删除这两项并重建容器，再回到这里设置账号。</p>
    </div>
    <div v-else-if="source === 'none'" class="grid gap-4">
      <p role="status" class="m-0 rounded-lg border border-warning-accent/30 bg-warning-soft px-3 py-2 text-sm text-warning-accent">当前未开启登录：能打开面板的人都可以直接使用。</p>
      <AccountForm mode="create" id-prefix="settings-account" submit-label="开启登录" @saved="saved" />
    </div>
    <div v-else class="grid gap-5">
      <p class="m-0 text-sm">已开启登录，用户名 <span class="font-mono">{{ username || '（已设置）' }}</span>。修改后，其他已登录的浏览器需要重新登录。</p>
      <AccountForm mode="change" id-prefix="settings-account" :username="username" submit-label="保存修改" @saved="saved" />
      <div class="grid gap-3 border-t border-border pt-4">
        <Button v-if="!disabling" variant="outline" class="min-h-11" @click="disabling = true">关闭登录</Button>
        <form v-else class="grid max-w-md gap-3" @submit.prevent="turnOff">
          <FormField label="输入当前密码以关闭登录" html-for="settings-account-disable" hint="关闭后，能打开面板的人都可以直接使用。" persistent-hint>
            <Input id="settings-account-disable" v-model="currentForDisable" type="password" autocomplete="current-password" class="min-h-11" :disabled="turningOff" />
          </FormField>
          <p v-if="disableError" role="alert" class="m-0 text-sm text-destructive-accent">{{ disableError }}</p>
          <div class="flex flex-wrap gap-2">
            <Button type="submit" variant="destructive" class="min-h-11" :disabled="turningOff"><LoaderCircle v-if="turningOff" class="size-4 animate-spin" />关闭登录</Button>
            <Button type="button" variant="ghost" class="min-h-11" :disabled="turningOff" @click="disabling = false; disableError = ''">取消</Button>
          </div>
        </form>
      </div>
      <p class="m-0 text-xs leading-relaxed text-muted-foreground">忘记密码：在运行面板的机器上执行 <code class="font-mono break-all">{{ resetCommand }}</code>，会生成新密码并显示出来；忘记或想改用户名：执行 <code class="font-mono break-all">{{ renameCommand }}</code>。</p>
    </div>
  </SectionCard>
</template>
