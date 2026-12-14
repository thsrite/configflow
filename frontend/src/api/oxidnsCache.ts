import api from '@/api'

export interface OxiDNSCacheListResponse { success: boolean; caches: string[]; code?: string; message?: string }
export interface OxiDNSCacheFlushResponse { success: boolean; flushed: string[]; code?: string; message?: string }

export interface CacheFilter { qname?: string; answer_ip?: string }
export interface CacheEntry {
  id: string
  domain: string
  record_type: string
  rcode: string
  remaining_ttl: number
  stale: boolean
  answers_json: { rr_type: string; payload_text: string }[]
}
export interface CachePage { ok: true; entries: CacheEntry[]; next_cursor: string | null; total_entries: number }
export type CacheSelection = { ids: string[] } | { filter: CacheFilter }

const path = (agentId: string) => `/agents/${encodeURIComponent(agentId)}/oxidns/cache`
export const oxidnsCacheApi = {
  list: (agentId: string, signal?: AbortSignal) => signal
    ? api.get<OxiDNSCacheListResponse>(path(agentId), { signal })
    : api.get<OxiDNSCacheListResponse>(path(agentId)),
  entries: (agentId: string, tag: string, filter?: CacheFilter, cursor?: string, signal?: AbortSignal) =>
    api.post<CachePage>(path(agentId) + '/entries', { tag, filter, cursor }, { signal }),
  remove: (agentId: string, tag: string, selection: CacheSelection) =>
    api.post<{ ok: true; deleted_entries: number }>(path(agentId) + '/entries/delete', { tag, ...selection }),
  flush: (agentId: string, tags: string[]) => api.post<OxiDNSCacheFlushResponse>(path(agentId) + '/flush', { tags }),
}
