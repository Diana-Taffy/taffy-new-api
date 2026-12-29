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
import {
  createApiKey,
  fetchTokenKey,
  searchApiKeys,
  updateApiKey,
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
function buildCanvasTokenPayload(plan: CanvasChannelPlan): ApiKeyFormData {
  return {
    name: plan.tokenName,
    remain_quota: 0,
    expired_time: -1,
    unlimited_quota: true,
    model_limits_enabled: false,
    model_limits: '',
    allow_ips: '',
    allow_user_quota_query: true,
    // The group is what makes `/v1/models` report this purpose's models.
    group: plan.group,
    auto_groups: [],
    cross_group_retry: false,
  }
}

/**
 * Find a canvas token by exact name.
 *
 * The search endpoint matches substrings, so the result is filtered again: a token
 * called `canvas-image-copy` must never be reused for the image channel. Several tokens
 * can share a name (earlier builds recreated them on every handshake), so the newest one
 * wins: it is the one whose group the current plan matches.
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
 * Read (creating it when missing) the API key of a single platform channel.
 *
 * A dedicated token per group keeps canvas spending attributable in the usage logs
 * instead of mixing every purpose into the user's own keys.
 */
async function ensureChannelToken(plan: CanvasChannelPlan): Promise<CanvasChannel> {
  let token = await findCanvasToken(plan.tokenName)

  if (!token) {
    const created = await createApiKey(buildCanvasTokenPayload(plan))
    ensureSuccess(created, CANVAS_ERROR_MESSAGES.createToken)
    token = await findCanvasToken(plan.tokenName)
  } else if ((token.group ?? '') !== plan.group) {
    // The group is what decides which models `/v1/models` reports, so a token left over
    // from an older group list has to be re-pointed instead of silently reused.
    const updated = await updateApiKey({
      ...buildCanvasTokenPayload(plan),
      id: token.id,
    })
    ensureSuccess(updated, CANVAS_ERROR_MESSAGES.createToken)
    token = updated.data ?? { ...token, group: plan.group }
  }

  if (!token) {
    throw new Error(CANVAS_ERROR_MESSAGES.createToken)
  }

  const keyResponse = await fetchTokenKey(token.id)
  const apiKey = keyResponse.data?.key
  if (!keyResponse.success || !apiKey) {
    throw new Error(keyResponse.message || CANVAS_ERROR_MESSAGES.readToken)
  }

  return {
    group: plan.group,
    purpose: plan.purpose,
    tokenName: plan.tokenName,
    tokenId: token.id,
    apiKey,
    priority: plan.priority,
  }
}

/**
 * Prepare one channel per configured group.
 *
 * A group that fails (deleted group, revoked permission, token cap reached) is skipped
 * and reported in `failures`: the remaining channels still work, so a single broken
 * group can never take the whole canvas down. Only when *no* channel can be prepared is
 * the failure raised to the caller.
 */
export async function ensureCanvasChannels(): Promise<CanvasChannelsResult> {
  const results = await Promise.allSettled(
    CANVAS_PLATFORM_CHANNELS.map((plan) => ensureChannelToken(plan))
  )

  const channels: CanvasChannel[] = []
  const failures: CanvasChannelFailure[] = []

  results.forEach((result, index) => {
    const plan = CANVAS_PLATFORM_CHANNELS[index]
    if (result.status === 'fulfilled') {
      channels.push(result.value)
      return
    }
    const reason =
      result.reason instanceof Error
        ? result.reason.message
        : String(result.reason)
    failures.push({
      group: plan.group,
      purpose: plan.purpose,
      tokenName: plan.tokenName,
      reason,
    })
  })

  if (channels.length === 0) {
    throw new Error(CANVAS_ERROR_MESSAGES.createToken)
  }

  return { channels, failures }
}
