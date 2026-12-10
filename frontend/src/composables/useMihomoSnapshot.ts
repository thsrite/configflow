import { onMounted, onUnmounted, ref, watch, type Ref } from 'vue'
import { clientToolsApi, mihomoPanelApi } from '@/api'
import { panelError, type MihomoConnectionsSnapshot } from '@/types/mihomo'

const POLL_MS = 2000
/**
 * Mihomo 面板「概览」「统计」共用：所在标签可见时每 2 秒读一次连接列表，算出每条连接与总的速率，
 * 并读取客户端设备备注。标签隐藏、页面切到后台时暂停；切回时旧样本已过时，重新建立基线。
 */
export function useMihomoSnapshot(agentId: () => string, active: Ref<boolean>, reloadToken: () => number | undefined, notesActive = active) {
  const snapshot = ref<MihomoConnectionsSnapshot | null>(null)
  const error = ref('')
  const notes = ref<Record<string, string>>({})
  const speeds = ref(new Map<string, { up: number; down: number }>())
  let previous: { at: number; byId: Map<string, { up: number; down: number }> } | null = null

  function updateSpeeds(data: MihomoConnectionsSnapshot) {
    const at = Date.now()
    const byId = new Map((data.connections || []).map(c => [c.id, { up: c.upload, down: c.download }]))
    const next = new Map<string, { up: number; down: number }>()
    if (previous) {
      const seconds = Math.max((at - previous.at) / 1000, 0.5)
      for (const [id, current] of byId) {
        const before = previous.byId.get(id)
        if (before) next.set(id, { up: Math.max(0, (current.up - before.up) / seconds), down: Math.max(0, (current.down - before.down) / seconds) })
      }
    }
    speeds.value = next
    previous = { at, byId }
  }

  let timer: ReturnType<typeof setTimeout> | null = null
  let controller: AbortController | null = null
  let disposed = false

  async function load() {
    controller?.abort()
    controller = new AbortController()
    const { signal } = controller
    try {
      const { data } = await mihomoPanelApi.connections(agentId(), { signal })
      if (signal.aborted) return
      const result: MihomoConnectionsSnapshot = data.data || { connections: [], uploadTotal: 0, downloadTotal: 0 }
      updateSpeeds(result)
      snapshot.value = result
      error.value = ''
    } catch (failure: any) {
      if (signal.aborted || failure?.code === 'ERR_CANCELED') return
      error.value = panelError(failure, '暂时无法读取连接。')
    }
  }

  function schedule() {
    if (timer) clearTimeout(timer)
    timer = null
    if (disposed || !active.value) return
    timer = setTimeout(async () => {
      if (document.visibilityState === 'visible') await load()
      schedule()
    }, POLL_MS)
  }

  let notesEpoch = 0
  async function loadNotes() {
    const generation = ++notesEpoch
    try {
      const { data } = await clientToolsApi.notes(agentId())
      if (generation !== notesEpoch || disposed || !data?.success) return
      if (JSON.stringify(data.notes) !== JSON.stringify(notes.value)) notes.value = data.notes
    } catch {
      // 备注读不到时显示原始 IP
    }
  }

  watch(active, shown => {
    if (!shown) {
      previous = null
      controller?.abort()
    } else {
      void load()
    }
    schedule()
  })
  watch(notesActive, shown => { if (shown) void loadNotes() })
  watch(reloadToken, () => { if (active.value) void load() })
  onMounted(async () => {
    if (notesActive.value) void loadNotes()
    if (active.value) {
      await load()
    }
    schedule()
  })
  onUnmounted(() => {
    disposed = true
    notesEpoch++
    if (timer) clearTimeout(timer)
    controller?.abort()
  })

  return { snapshot, error, notes, speeds }
}
