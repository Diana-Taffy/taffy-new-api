import type { GenerationStatus, StatusResult } from './platform'
import { getGenerationStatuses } from './status'

/** Statuses the platform never moves off again. */
const TERMINAL = new Set(['completed', 'failed', 'nsfw', 'canceled'])

export const POLL_INTERVAL_MS = 4000
/* A thirty-second render routinely outlives ten minutes upstream, and the old
   deadline was measured from the moment the run was submitted — so a reload
   inherited an already-expired window and gave up on the first sweep, which is
   why a finished video only appeared after a manual refresh. The window now
   starts when the watch does, and is long enough for the longest run the
   studio offers. */
export const POLL_DEADLINE_MS = 45 * 60_000
/** Rounds allowed to fail back to back before the watches are given up on. One
    dropped round must not end every generation in flight. */
const MAX_MISSES = 3

type Waiter = {
  deadline: number
  resolve: (status: GenerationStatus) => void
  reject: (reason: Error) => void
}

const waiting = new Map<string, Waiter>()
const inflight = new Map<string, Promise<GenerationStatus>>()
let timer: ReturnType<typeof setTimeout> | null = null
let polling = false
let misses = 0

/** Resolves when the platform reports a terminal status for this request.
    Every request in flight is asked for together, in one round trip per
    interval, so a poll per run cannot queue ahead of the next submit. */
export function watchRequest(
  requestId: string,
  opts?: { deadline?: number }
): Promise<GenerationStatus> {
  const existing = inflight.get(requestId)
  if (existing) return existing
  const promise = new Promise<GenerationStatus>((resolve, reject) => {
    waiting.set(requestId, {
      deadline: opts?.deadline ?? Date.now() + POLL_DEADLINE_MS,
      resolve: (status) => {
        inflight.delete(requestId)
        resolve(status)
      },
      reject: (reason) => {
        inflight.delete(requestId)
        reject(reason)
      },
    })
    schedule()
  })
  inflight.set(requestId, promise)
  return promise
}

/** Drops every watch without settling it: the studio unmounted and there is
    nobody left to hand a result to. In-flight jobs stay in history and the
    next mount starts a fresh watch. */
export function stopWatching(): void {
  if (timer !== null) clearTimeout(timer)
  timer = null
  misses = 0
  waiting.clear()
  inflight.clear()
}

function schedule(): void {
  if (timer !== null || polling || waiting.size === 0) return
  timer = setTimeout(() => void round(), POLL_INTERVAL_MS)
}

async function round(): Promise<void> {
  timer = null
  polling = true
  try {
    const results = await getGenerationStatuses({
      requestIds: [...waiting.keys()],
    })
    misses = 0
    for (const result of results) deliver(result)
    sweep()
  } catch (caught) {
    if (++misses < MAX_MISSES) return
    settleAll(caught instanceof Error ? caught : new Error(String(caught)))
  } finally {
    polling = false
    schedule()
  }
}

function deliver(result: StatusResult): void {
  const waiter = waiting.get(result.requestId)
  if (!waiter) return
  if ('error' in result) {
    waiting.delete(result.requestId)
    waiter.reject(new Error(result.error))
    return
  }
  if (!TERMINAL.has(result.status.status)) return
  waiting.delete(result.requestId)
  waiter.resolve(result.status)
}

/* A run the platform never finishes would otherwise hold its skeleton open for
   the rest of the session. */
function sweep(): void {
  const now = Date.now()
  const stale = [...waiting].filter(([, waiter]) => now > waiter.deadline)
  for (const [requestId, waiter] of stale) {
    waiting.delete(requestId)
    waiter.reject(new Error('timed out waiting for the platform'))
  }
}

function settleAll(reason: Error): void {
  const waiters = [...waiting.values()]
  waiting.clear()
  misses = 0
  for (const waiter of waiters) waiter.reject(reason)
}
