<script setup lang="ts">
import { computed, ref } from 'vue'
import { Eye, EyeOff, LoaderCircle } from '@lucide/vue'
import { accountProblem, authApi, startSession } from '@/api/auth'
import FormField from '@/components/common/FormField.vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

// create: the first account (login is off). change: needs the current password.
const props = defineProps<{ mode: 'create' | 'change'; username?: string; submitLabel: string; idPrefix: string }>()
const emit = defineEmits<{ saved: [username: string] }>()

const username = ref(props.username || 'admin')
const password = ref('')
const confirmation = ref('')
const current = ref('')
const visible = ref(false)
const saving = ref(false)
const error = ref('')
const problem = computed(() => accountProblem(username.value.trim(), password.value, confirmation.value))
const ready = computed(() => !problem.value && (props.mode === 'create' || !!current.value))

async function submit() {
  error.value = ''
  if (problem.value) { error.value = problem.value; return }
  if (props.mode === 'change' && !current.value) { error.value = '请输入当前密码。'; return }
  saving.value = true
  try {
    const { data } = await authApi.saveAccount({
      username: username.value.trim(),
      password: password.value,
      ...(props.mode === 'change' ? { current_password: current.value } : {}),
    })
    startSession(data.token, data.username)
    password.value = confirmation.value = current.value = ''
    emit('saved', data.username)
  } catch (failure: any) {
    error.value = failure?.response?.data?.message || '保存失败，请重试。'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <form class="grid max-w-md gap-4" @submit.prevent="submit">
    <FormField v-if="mode === 'change'" label="当前密码" :html-for="`${idPrefix}-current`">
      <Input :id="`${idPrefix}-current`" v-model="current" :type="visible ? 'text' : 'password'" autocomplete="current-password" class="min-h-11" :disabled="saving" />
    </FormField>
    <FormField label="用户名" :html-for="`${idPrefix}-username`" hint="1–64 个字符，不含空格。" persistent-hint>
      <Input :id="`${idPrefix}-username`" v-model="username" autocomplete="username" :spellcheck="false" :maxlength="64" class="min-h-11" :disabled="saving" />
    </FormField>
    <FormField :label="mode === 'change' ? '新密码' : '密码'" :html-for="`${idPrefix}-password`" hint="8–128 个字符。" persistent-hint>
      <div class="flex items-center gap-2">
        <Input :id="`${idPrefix}-password`" v-model="password" :type="visible ? 'text' : 'password'" autocomplete="new-password" :spellcheck="false" class="min-h-11 min-w-0" :disabled="saving" />
        <Button type="button" variant="outline" size="icon" class="size-11 shrink-0" :aria-label="visible ? '隐藏密码' : '显示密码'" @click="visible = !visible"><EyeOff v-if="visible" class="size-4" /><Eye v-else class="size-4" /></Button>
      </div>
    </FormField>
    <FormField label="再输一次密码" :html-for="`${idPrefix}-confirmation`">
      <Input :id="`${idPrefix}-confirmation`" v-model="confirmation" :type="visible ? 'text' : 'password'" autocomplete="new-password" :spellcheck="false" class="min-h-11" :disabled="saving" />
    </FormField>
    <p v-if="error" role="alert" class="m-0 text-sm text-destructive-accent">{{ error }}</p>
    <div><Button type="submit" class="min-h-11" :disabled="saving || !ready"><LoaderCircle v-if="saving" class="size-4 animate-spin" />{{ submitLabel }}</Button></div>
  </form>
</template>
