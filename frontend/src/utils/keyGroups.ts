import type { ApiKey } from '@/types'

/** A present (even empty) membership list is authoritative. Never infer membership from available options. */
export function getKeyGroupIds(key: Pick<ApiKey, 'group_ids' | 'group_id'>): number[] {
  return [...new Set(key.group_ids ?? (key.group_id ? [key.group_id] : []))]
}

export function sameKeyGroups(left: number[], right: number[]): boolean {
  return left.length === right.length && left.every((id, i) => id === right[i])
}

/** Mirror the default for existing clients, without inventing an ID for an unbound key. */
export function keyGroupBinding(ids: number[]) {
  return { group_ids: [...ids], ...(ids.length ? { group_id: ids[0] } : {}) }
}
