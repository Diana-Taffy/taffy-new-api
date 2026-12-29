import axios from 'axios'

import { createApiKey, fetchTokenKey, searchApiKeys } from '@/features/keys/api'
import { getUserGroups } from '@/features/playground/api'
import { getPricing } from '@/features/pricing/api'
import { getTaskArtifacts } from '@/features/usage-logs/api'
import type { TaskLog } from '@/features/usage-logs/types'
import { reportConcurrencyLimit } from '@/features/subscriptions/lib/concurrency'
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import type { GenerationStatus } from './generation/platform'
import { buildVideoBody, type Reference } from './references'

export type VideoModel = {
  group: string
  model: string
  /** What one billing unit costs, in the display currency. Absent when the
      catalog prices the model by an expression the studio cannot show. */
  price?: number
  /** The unit that price is for: a second of render, or one request. */
  priceUnit?: 'second' | 'request'
}
export type VideoAsset = { role: Reference['role']; url: string }

const PAGE_SIZE = 12
const MAX_PAGES = 5
const MAX_TASKS = 60

/**
 * Pulls a per-second unit price out of a tiered billing expression.
 *
 * The catalog prices renders two ways: a fixed `model_price` (one clip, one
 * charge) or a `billing_expr` that meters by usage. Only the plain linear form
 * is understood here —
 *
 *     tier("base", u("seconds") * 1.04)   →  1.04 per second
 *
 * Anything with a conditional branch or token arithmetic has no single number
 * to show, so it returns undefined rather than inventing a price.
 */
export function perSecondFromExpr(expr?: string): number | undefined {
  if (!expr) return undefined
  const match =
    /^\s*tier\(\s*["'][^"']*["']\s*,\s*u\(\s*["']seconds["']\s*\)\s*\*\s*(\d+(?:\.\d+)?)\s*\)\s*$/.exec(
      expr
    )
  if (!match) return undefined
  const perSecond = Number(match[1])
  return Number.isFinite(perSecond) && perSecond > 0 ? perSecond : undefined
}

/**
 * Video models the signed-in account may use, paired with each group they are
 * enabled for. The pricing catalog already filters by the caller's usable
 * groups, so no group name is hard-coded here.
 */
export async function fetchVideoModels(): Promise<VideoModel[]> {
  const [availableGroups, pricing] = await Promise.all([
    getUserGroups(),
    getPricing(),
  ])
  requireServerSuccess(pricing)
  const usable = new Set(availableGroups.map((group) => group.value))
  const seen = new Set<string>()
  const options: VideoModel[] = []
  for (const item of pricing.data) {
    if (!item.supported_endpoint_types?.includes('openai-video')) continue
    for (const group of item.enable_groups ?? []) {
      if (!usable.has(group) || seen.has(`${group}:${item.model_name}`)) {
        continue
      }
      seen.add(`${group}:${item.model_name}`)
      /* The picker is where a model is chosen, so the price belongs there:
         without it the only way to compare two models is to submit one and read
         the bill. Two billing shapes reach us with the same quota_type, so the
         name decides: a model fixed to a length ("-30s") is sold as one clip, a
         model without one meters the render by the second. Anything priced by
         ratio alone has no single number to show.

         Models billed through a tiered expression carry no `model_price` at
         all — they land here only if the expression reduces to a flat
         per-second rate. */
      const fixedLength = /-\d+s$/i.test(item.model_name)
      const billed: 'second' | 'request' =
        fixedLength || item.quota_type !== 1 ? 'request' : 'second'
      const fixedPrice =
        typeof item.model_price === 'number' && item.model_price > 0
          ? item.model_price
          : undefined
      const meteredPrice =
        fixedPrice === undefined
          ? perSecondFromExpr(item.billing_expr)
          : undefined
      const amount = fixedPrice ?? meteredPrice
      options.push({
        group,
        model: item.model_name,
        price: amount,
        priceUnit:
          amount === undefined
            ? undefined
            : fixedPrice !== undefined
              ? billed
              : 'second',
      })
    }
  }
  return options
}

async function videoKey(group: string, account: number) {
  const name = `video-studio:${group}`
  const findKey = async () => {
    const response = requireServerSuccess(
      await searchApiKeys({ keyword: name, size: 100 })
    )
    return response.data?.items
      .filter((item) => item.name === name && item.group === group)
      .sort((a, b) => b.id - a.id)[0]
  }
  const checkAccount = () => {
    if (useAuthStore.getState().auth.user?.id !== account) {
      throw new Error('Session expired!')
    }
  }
  checkAccount()
  let token = await findKey()
  checkAccount()
  if (!token) {
    requireServerSuccess(
      await createApiKey({
        name,
        group,
        remain_quota: 0,
        expired_time: -1,
        unlimited_quota: true,
        model_limits_enabled: false,
        model_limits: '',
        allow_ips: '',
        allow_user_quota_query: false,
        auto_groups: [],
        cross_group_retry: false,
      })
    )
    checkAccount()
    token = await findKey()
  }
  checkAccount()
  if (!token || token.status !== 1) {
    throw new Error('视频创作台的中转令牌不可用')
  }
  const response = requireServerSuccess(await fetchTokenKey(token.id))
  checkAccount()
  if (!response.data?.key) {
    throw new Error('视频创作台的中转令牌不可用')
  }
  return response.data.key
}

// Keep the relay credential off the session client, which attaches a dashboard token.
const relay = axios.create({
  baseURL: '/',
  headers: { 'Cache-Control': 'no-store' },
})

/**
 * The relay answers a refused request with its own reason — an upstream
 * rejection, a quota, a missing model. That sentence is the only thing the
 * visitor can act on, so it travels through instead of being flattened into
 * axios' status line.
 */
function relayFailure(error: unknown): Error {
  if (axios.isAxiosError(error)) {
    const body = error.response?.data as
      | { message?: unknown; error?: { message?: unknown } }
      | undefined
    // The relay refuses a request whose day pass has no free slot with its own
    // code; that case belongs in the concurrency dialog, not in a toast.
    reportConcurrencyLimit(body)
    const message = body?.message ?? body?.error?.message
    if (typeof message === 'string' && message.trim()) {
      return new Error(message.trim())
    }
  }
  return error instanceof Error ? error : new Error(String(error))
}

/** Uploads one reference file through the relay and returns its public URL. */
export async function uploadStudioAsset(
  file: File,
  group: string
): Promise<string> {
  const account = useAuthStore.getState().auth.user?.id
  if (!account) throw new Error('Session expired!')
  const key = await videoKey(group, account)
  const data = new FormData()
  data.append('file', file)
  const response = await relay
    .post<{ success: boolean; data?: { url: string } }>(
      '/v1/studio/assets',
      data,
      { headers: { Authorization: `Bearer ${key}` } }
    )
    .catch((error: unknown) => {
      throw relayFailure(error)
    })
  const url = response.data.data?.url
  if (!response.data.success || !url || !/^https:\/\//i.test(url)) {
    throw new Error('参考素材上传失败')
  }
  return url
}

export async function submitVideo(input: {
  account: number
  selected: VideoModel
  prompt: string
  assets: VideoAsset[]
  seconds: string
  ratio: string
  resolution: string
  audio: boolean
  signal: AbortSignal
}): Promise<string> {
  const key = await videoKey(input.selected.group, input.account)
  input.signal.throwIfAborted()
  if (useAuthStore.getState().auth.user?.id !== input.account) {
    throw new Error('Session expired!')
  }
  const body = buildVideoBody({
    model: input.selected.model,
    prompt: input.prompt,
    seconds: input.seconds,
    ratio: input.ratio,
    resolution: input.resolution,
    audio: input.audio,
    assets: input.assets,
  })
  const response = await relay
    .post<{ id?: string }>('/v1/videos', body, {
      headers: { Authorization: `Bearer ${key}` },
      signal: input.signal,
    })
    .catch((error: unknown) => {
      throw relayFailure(error)
    })
  if (!response.data.id) throw new Error('没有拿到视频任务 ID')
  return response.data.id
}

function isSafeArtifactUrl(raw: unknown): raw is string {
  if (typeof raw !== 'string') return false
  const trimmed = raw.trim()
  if (!trimmed) return false
  if (trimmed.startsWith('/') && !trimmed.startsWith('//')) return true
  try {
    const parsed = new URL(trimmed)
    return parsed.protocol === 'https:' || parsed.protocol === 'http:'
  } catch {
    return false
  }
}

/** The video URL a finished task produced, or null once its files are gone. */
export async function fetchVideoArtifactUrl(
  taskId: string
): Promise<string | null> {
  try {
    const projection = await getTaskArtifacts(taskId)
    const artifacts = projection.artifacts
    const artifact =
      artifacts.find((item) => item.type === 'video') ?? artifacts[0]
    const contentUrl = artifact?.content_url
    return isSafeArtifactUrl(contentUrl) ? contentUrl : null
  } catch {
    return null
  }
}

export async function fetchVideoStatus(
  taskId: string
): Promise<GenerationStatus> {
  const response = await api.get<{
    success: boolean
    data: { items: TaskLog[] | null; total: number }
  }>('/api/task/self', {
    params: { kind: 'video', task_id: taskId, p: 1, page_size: 1 },
    disableDuplicate: true,
  })
  const task = requireServerSuccess(response.data).data.items?.[0]
  if (!task) throw new Error('找不到这个任务')
  if (task.status === 'SUCCESS') {
    const url = await fetchVideoArtifactUrl(taskId)
    if (url) return { status: 'completed', requestId: taskId, video: { url } }
    return {
      status: 'failed',
      requestId: taskId,
      error: '产物已不可用',
    }
  }
  if (task.status === 'FAILURE') {
    return {
      status: 'failed',
      requestId: taskId,
      error: task.fail_reason || '任务失败',
    }
  }
  return { status: 'running', requestId: taskId }
}

/** The studio's recent video runs, newest first, capped so the gallery starts
    fast even on an account with a long history. */
export async function fetchAllVideoTasks(): Promise<TaskLog[]> {
  const all: TaskLog[] = []
  for (let page = 1; page <= MAX_PAGES; page++) {
    const { items } = await fetchVideoTasks(page, new AbortController().signal)
    if (!items?.length) break
    all.push(...items.slice(0, MAX_TASKS - all.length))
    if (all.length >= MAX_TASKS || items.length < PAGE_SIZE) break
  }
  return all
}

export async function fetchVideoTasks(page: number, signal: AbortSignal) {
  const response = await api.get<{
    success: boolean
    data: { items: TaskLog[] | null; total: number }
  }>('/api/task/self', {
    params: { kind: 'video', p: page, page_size: PAGE_SIZE },
    disableDuplicate: true,
    signal,
  })
  return requireServerSuccess(response.data).data
}
