import { parseUpstreams } from './oxidnsEntries'

export interface UpstreamGroup { size: number; concurrent: number }
export const upstreamSources = ['local', 'remote', 'fallback'] as const

export function upstreamAddresses(value: unknown): string[] {
  try {
    return parseUpstreams(String(value ?? '')).map(entry => typeof entry === 'object' ? entry.addr : String(entry))
  } catch {
    // The entry editor owns the YAML diagnostic. Never derive targets from broken YAML.
    return []
  }
}

export function alignWeights(before: string[], after: string[], weights: number[] = []) {
  const remaining = new Set(before.map((_, index) => index))
  const matched = after.map(addr => {
    const index = before.findIndex((old, i) => old === addr && remaining.has(i))
    remaining.delete(index)
    return index
  })
  return matched.map((index, i) => {
    if (index >= 0) return weights[index] ?? 1
    return before.length === after.length && remaining.has(i) ? weights[i] ?? 1 : 1
  })
}

// Rapid edits, a failed patch and conflict replay all share the same rules.
export function mergeCommonChanges(previous: Record<string, unknown>, next: Record<string, unknown>) {
  const changes = { ...previous, ...next }
  for (const source of upstreamSources) {
    const mode = source + '_strategy'
    if (source === 'fallback' && 'fallback_dns' in changes && !upstreamAddresses(changes.fallback_dns).length) {
      delete changes[mode]
      delete changes.fallback_groups
      delete changes.fallback_weights
    }
    if (changes[mode] === 'concurrent' && source + '_groups' in changes) changes[source + '_groups'] = []
    if (changes[mode] != null && changes[mode] !== 'weighted_random') delete changes[source + '_weights']
    if (changes[mode] != null && changes[mode] !== 'concurrent') delete changes[source + '_concurrent']
  }
  return changes
}
