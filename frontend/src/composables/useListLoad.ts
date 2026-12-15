import { onScopeDispose, ref } from 'vue'

/** 首次成功前不展示空态。后续刷新失败保留旧结果，只接受最新一次请求。 */
export function useListLoad(message: string) {
  const loading = ref(false)
  const loaded = ref(false)
  const error = ref('')
  let version = 0
  let disposed = false
  const invalidate = () => {
    version++
    loading.value = false
  }
  onScopeDispose(() => {
    disposed = true
    invalidate()
  })

  async function run<T>(read: () => Promise<T>, apply?: (data: T) => void): Promise<boolean> {
    if (disposed) return false
    const current = ++version
    loading.value = true
    try {
      const data = await read()
      if (current !== version) return false
      apply?.(data)
      loaded.value = true
      error.value = ''
      return true
    } catch {
      if (current === version) error.value = message
      return false
    } finally {
      if (current === version) loading.value = false
    }
  }

  return { loading, loaded, error, run, invalidate }
}
