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
import { getUserGroups } from '@/lib/api'
import {
  createApiKey,
  fetchTokenKey,
  fetchTokenKeysBatch,
  searchApiKeys,
  updateApiKey,
  updateApiKeyStatus,
} from '@/features/keys/api'
import type { ApiKey, ApiKeyFormData, ApiResponse } from '@/features/keys/types'

import {
  CANVAS_ERROR_MESSAGES,
  CANVAS_PLATFORM_CHANNELS,
  type CanvasChannelPlan,
  type CanvasChannelPurpose,
} from './constants'

/** One provisioned canvas channel: what it is for, and the key the canvas uses. */
export type CanvasChannel = {
  /** new-api group, also the channel name inside the canvas. */
  group: string
  purpose: CanvasChannelPurpose
  /** Stable token name, used to attribute usage logs. */
  tokenName: string
  /** The token id, kept for traceability. */
  tokenId: number
  /** Full (unmasked) key. Never leaves memory, never enters a URL. */
  apiKey: string
  /** Lower wins when several channels serve the same purpose. */
  priority: number
}

/** A planned channel that could not be provisioned; the workspace still opens without it. */
export type CanvasChannelFailure = {
  group: string
  purpose: CanvasChannelPurpose
  tokenName: string
  reason: string
}

/** Result of preparing every platform channel. */
export type CanvasChannelsResult = {
  channels: CanvasChannel[]
  failures: CanvasChannelFailure[]
}

const TOKEN_STATUS_ENABLED = 1

type ResolvedChannelPlan = {
  plan: CanvasChannelPlan
  group: string
}

type PreparedChannelToken = {
  group: string
  purpose: CanvasChannelPurpose
  tokenName: string
  tokenId: number
  priority: number
}

/** Throw the server-provided reason when an API call reports `success: false`. */
function ensureSuccess(
  response: ApiResponse<unknown>,
  fallbackMessage: string
): void {
  if (!response.success) {
    throw new Error(response.message || fallbackMessage)
  }
}

/** New tokens must be unlimited and non-expiring so the canvas never stops working. */
function buildCanvasTokenPayload(
  tokenName: string,
  group: string
): ApiKeyFormData {
  return {
    name: tokenName,
    remain_quota: 0,
    expired_time: -1,
    unlimited_quota: true,
    model_limits_enabled: false,
    model_limits: '',
    allow_ips: '',
    allow_user_quota_query: true,
    // The group is what makes `/v1/models` report this purpose's models.
    group,
    auto_groups: [],
    cross_group_retry: false,
  }
}

/**
 * Resolve which configured plans apply to the current user based on their usable groups.
 *
 * When `/api/user/self/groups` succeeds, plans whose primary group and aliases do not
 * exist for the user are skipped up front so we do not waste token-creation requests on
 * forbidden or non-existent groups. If the group lookup fails, we degrade gracefully to
 * each plan's primary group.
 */
async function resolveApplicablePlans(): Promise<ResolvedChannelPlan[]> {
  let usableGroups: Set<string> | null = null
  try {
    const response = await getUserGroups()
    if (response.success && response.data && typeof response.data === 'object') {
      const keys = Object.keys(response.data)
      if (keys.length > 0) {
        usableGroups = new Set(keys)
      }
    }
  } catch {
    usableGroups = null
  }

  const resolved: ResolvedChannelPlan[] = []
  for (const plan of CANVAS_PLATFORM_CHANNELS) {
    if (!usableGroups) {
      resolved.push({ plan, group: plan.group })
      continue
    }
    const candidates = [plan.group, ...(plan.groupAliases ?? [])]
    const matchedGroup = candidates.find((name) => usableGroups.has(name))
    if (matchedGroup) {
      resolved.push({ plan, group: matchedGroup })
    }
  }
  return resolved
}

/**
 * Load all existing `canvas-*` tokens in a single search request to avoid triggering
 * `SearchRateLimit` with one search per channel.
 */
async function loadExistingCanvasTokens(): Promise<Map<string, ApiKey>> {
  const response = await searchApiKeys({
    keyword: 'canvas-',
    p: 1,
    size: 50,
  })
  ensureSuccess(response, CANVAS_ERROR_MESSAGES.loadTokens)
  const items = response.data?.items ?? []
  const byName = new Map<string, ApiKey>()
  for (const item of items) {
    const existing = byName.get(item.name)
    if (!existing || item.id > existing.id) {
      byName.set(item.name, item)
    }
  }
  return byName
}

/**
 * Find a canvas token by exact name (used only as a fallback when `createApiKey`
 * does not return the newly created token record directly).
 */
async function findCanvasToken(tokenName: string): Promise<ApiKey | null> {
  const response = await searchApiKeys({
    keyword: tokenName,
    p: 1,
    size: 50,
  })
  ensureSuccess(response, CANVAS_ERROR_MESSAGES.loadTokens)
  const items = response.data?.items ?? []
  const matches = items.filter((item) => item.name === tokenName)
  matches.sort((left, right) => right.id - left.id)
  return matches[0] ?? null
}

/**
 * Ensure a dedicated, enabled, unlimited token exists for a single resolved channel plan.
 */
async function ensureChannelTokenRecord(
  resolved: ResolvedChannelPlan,
  existingTokens: Map<string, ApiKey>
): Promise<PreparedChannelToken> {
  const { plan, group } = resolved
  let token = existingTokens.get(plan.tokenName) ?? null

  if (!token) {
    const created = await createApiKey(
      buildCanvasTokenPayload(plan.tokenName, group)
    )
    ensureSuccess(created, CANVAS_ERROR_MESSAGES.createToken)
    if (created.data && typeof created.data.id === 'number' && created.data.id > 0) {
      token = created.data
    } else {
      token = await findCanvasToken(plan.tokenName)
    }
  } else {
    const needsConfigUpdate =
      (token.group ?? '') !== group ||
      !token.unlimited_quota ||
      token.expired_time !== -1
    if (needsConfigUpdate) {
      // Re-point tokens left over from an older group name (e.g. `生图组` -> `画图组`)
      // and ensure quota/expiry settings remain canvas-safe.
      const updated = await updateApiKey({
        ...buildCanvasTokenPayload(plan.tokenName, group),
        id: token.id,
      })
      ensureSuccess(updated, CANVAS_ERROR_MESSAGES.createToken)
      token = updated.data ?? {
        ...token,
        group,
        unlimited_quota: true,
        expired_time: -1,
      }
    }

    if (token.status !== TOKEN_STATUS_ENABLED) {
      const enabled = await updateApiKeyStatus(token.id, TOKEN_STATUS_ENABLED)
      ensureSuccess(enabled, CANVAS_ERROR_MESSAGES.createToken)
      token = enabled.data ?? { ...token, status: TOKEN_STATUS_ENABLED }
    }
  }

  if (!token) {
    throw new Error(CANVAS_ERROR_MESSAGES.createToken)
  }

  existingTokens.set(plan.tokenName, token)

  return {
    group,
    purpose: plan.purpose,
    tokenName: plan.tokenName,
    tokenId: token.id,
    priority: plan.priority,
  }
}

/**
 * Fetch unmasked API keys for all prepared tokens, preferring the batch endpoint
 * (one `CriticalRateLimit` request instead of N) with sequential fallback.
 */
async function resolveTokenKeys(
  prepared: PreparedChannelToken[]
): Promise<{ channels: CanvasChannel[]; failures: CanvasChannelFailure[] }> {
  const channels: CanvasChannel[] = []
  const failures: CanvasChannelFailure[] = []
  if (prepared.length === 0) {
    return { channels, failures }
  }

  let batchKeys: Record<number, string> = {}
  try {
    const batchResp = await fetchTokenKeysBatch(
      prepared.map((item) => item.tokenId)
    )
    if (batchResp.success && batchResp.data?.keys) {
      batchKeys = batchResp.data.keys
    }
  } catch {
    batchKeys = {}
  }

  for (const item of prepared) {
    const keyFromBatch = batchKeys[item.tokenId]
    if (keyFromBatch) {
      channels.push({ ...item, apiKey: keyFromBatch })
      continue
    }

    try {
      const keyResponse = await fetchTokenKey(item.tokenId)
      const apiKey = keyResponse.data?.key
      if (!keyResponse.success || !apiKey) {
        throw new Error(keyResponse.message || CANVAS_ERROR_MESSAGES.readToken)
      }
      channels.push({ ...item, apiKey })
    } catch (error) {
      failures.push({
        group: item.group,
        purpose: item.purpose,
        tokenName: item.tokenName,
        reason: error instanceof Error ? error.message : String(error),
      })
    }
  }

  return { channels, failures }
}

/**
 * Prepare one channel per applicable configured group.
 *
 * Plans are processed sequentially after a single token search and resolved via a single
 * batch key lookup so opening the canvas does not burst into rate limits. A group that
 * fails (revoked permission, token cap reached) is recorded in `failures` while the
 * remaining channels continue working.
 */
export async function ensureCanvasChannels(): Promise<CanvasChannelsResult> {
  const plans = await resolveApplicablePlans()
  if (plans.length === 0) {
    throw new Error(CANVAS_ERROR_MESSAGES.createToken)
  }

  const existingTokens = await loadExistingCanvasTokens()
  const prepared: PreparedChannelToken[] = []
  const failures: CanvasChannelFailure[] = []

  for (const resolved of plans) {
    try {
      const record = await ensureChannelTokenRecord(resolved, existingTokens)
      prepared.push(record)
    } catch (error) {
      failures.push({
        group: resolved.group,
        purpose: resolved.plan.purpose,
        tokenName: resolved.plan.tokenName,
        reason: error instanceof Error ? error.message : String(error),
      })
    }
  }

  const resolvedKeys = await resolveTokenKeys(prepared)
  const channels = resolvedKeys.channels
  failures.push(...resolvedKeys.failures)

  if (channels.length === 0) {
    throw new Error(CANVAS_ERROR_MESSAGES.createToken)
  }

  return { channels, failures }
}
