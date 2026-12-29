/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { create } from 'zustand'

import type { SelfConcurrency } from '../types'

/** Error code the relay answers with when every concurrency slot is taken. */
export const CONCURRENCY_LIMIT_CODE = 'concurrency_limit_exceeded'

/** The same account is told about a full allowance at most once a minute. */
const LIMIT_DIALOG_THROTTLE_MS = 60_000

/** Numbers the 429 payload carries next to the error code. */
export type ConcurrencyLimitPayload = {
  limit: number
  in_use: number
  expire_at: number
}

export type { SelfConcurrency }

export const EMPTY_SELF_CONCURRENCY: SelfConcurrency = {
  limit: 0,
  in_use: 0,
  expire_at: 0,
  enforced: false,
}

/** localStorage key of the "you could buy a day pass" prompt (once per user). */
export function concurrencyNoticeKey(userId: number): string {
  return `concurrency-notice:v1:${userId}`
}

/** localStorage key of the first-visit prompt of the video studio. */
export function videoStudioConcurrencyNoticeKey(userId: number): string {
  return `video-studio:concurrency-notice:v1:${userId}`
}

/** Reads the allowance out of the self payload, tolerating older servers. */
export function readSelfConcurrency(value: unknown): SelfConcurrency {
  if (!isRecord(value) || !isRecord(value.concurrency)) {
    return EMPTY_SELF_CONCURRENCY
  }
  const concurrency = value.concurrency
  return {
    limit: toCount(concurrency.limit) ?? 0,
    in_use: toCount(concurrency.in_use) ?? 0,
    expire_at: toCount(concurrency.expire_at) ?? 0,
    enforced: concurrency.enforced === true,
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object'
}

function toCount(value: unknown): number | undefined {
  if (typeof value === 'number' && Number.isFinite(value) && value >= 0) {
    return Math.trunc(value)
  }
  if (typeof value === 'string' && value.trim()) {
    const parsed = Number.parseInt(value, 10)
    return Number.isFinite(parsed) && parsed >= 0 ? parsed : undefined
  }
  return undefined
}

/** Every record that may hold the payload: axios response, body, error, cause. */
function collectCandidateRecords(
  value: unknown,
  records: Record<string, unknown>[],
  seen: Set<object>,
  depth = 0
): void {
  if (depth > 4 || !isRecord(value) || seen.has(value)) return
  seen.add(value)
  records.push(value)
  collectCandidateRecords(value.response, records, seen, depth + 1)
  collectCandidateRecords(value.error, records, seen, depth + 1)
  collectCandidateRecords(value.cause, records, seen, depth + 1)
  collectCandidateRecords(value.data, records, seen, depth + 1)
}

/**
 * True when the failure is the relay refusing the request for a full
 * concurrency allowance. Works for a bare API body, an axios error and an Error
 * that wraps either of them.
 */
export function isConcurrencyLimitError(value: unknown): boolean {
  const records: Record<string, unknown>[] = []
  collectCandidateRecords(value, records, new Set<object>())
  return records.some((record) => record.code === CONCURRENCY_LIMIT_CODE)
}

/**
 * Extracts limit/in_use/expire_at from a refused request. The numbers live in
 * `error` inside the response body, so both shapes are accepted.
 */
export function parseConcurrencyLimitPayload(
  value: unknown
): ConcurrencyLimitPayload | null {
  const records: Record<string, unknown>[] = []
  collectCandidateRecords(value, records, new Set<object>())
  for (const record of records) {
    const limit = toCount(record.limit)
    const inUse = toCount(record.in_use)
    const expireAt = toCount(record.expire_at)
    if (limit === undefined || inUse === undefined) continue
    if (record.code !== CONCURRENCY_LIMIT_CODE && limit === 0) continue
    return { limit, in_use: inUse, expire_at: expireAt ?? 0 }
  }
  return null
}

type ConcurrencyLimitState = {
  open: boolean
  payload: ConcurrencyLimitPayload | null
  /** Opens the dialog unless it was shown for this account a minute ago. */
  show: (payload: ConcurrencyLimitPayload | null) => void
  dismiss: () => void
}

let lastShownAt = 0

export const useConcurrencyLimitStore = create<ConcurrencyLimitState>()(
  (set, get) => ({
    open: false,
    payload: null,
    show: (payload) => {
      const now = Date.now()
      if (get().open) return
      if (now - lastShownAt < LIMIT_DIALOG_THROTTLE_MS) return
      lastShownAt = now
      set({ open: true, payload })
    },
    dismiss: () => set({ open: false }),
  })
)

/**
 * Entry point for every failure path: extracts the payload and shows the
 * dialog. Throttled in memory, so a burst of 429s opens it once.
 */
export function reportConcurrencyLimit(value: unknown): void {
  const payload = parseConcurrencyLimitPayload(value)
  if (!payload) {
    if (!isConcurrencyLimitError(value)) return
    useConcurrencyLimitStore.getState().show(null)
    return
  }
  useConcurrencyLimitStore.getState().show(payload)
}

/** Test seam: forget the throttle window. */
export function resetConcurrencyLimitThrottle(): void {
  lastShownAt = 0
  useConcurrencyLimitStore.setState({ open: false, payload: null })
}
