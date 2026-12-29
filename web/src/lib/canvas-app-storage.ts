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
/**
 * Cleanup for the credentials the console hands to the embedded canvas app.
 *
 * The canvas persists its channel list in `localStorage` under its own prefixed key, and
 * the channel injected by this console carries the signed-in user's API key. On a shared
 * computer that key must not survive a sign-out or an account switch, so the platform
 * channel is removed from the persisted state when the session ends.
 *
 * Only channels marked `platformManaged` (written by the canvas bridge) are touched; a
 * user's own channels and preferences stay intact.
 */

/** Storage key of the canvas configuration store (`infinite-canvas:ai_config_store`). */
export const CANVAS_CONFIG_STORAGE_KEY = 'infinite-canvas:ai_config_store'

/** Additional canvas/video-studio localStorage keys that hold user-scoped tokens or history. */
export const SHARED_APP_STORAGE_KEYS = [
  'canvas-agent-url',
  'canvas-agent-token',
  'openhiggsfield.history.v1',
  'openhiggsfield.uploads.v1',
  'video-studio.runmeta.v1',
] as const

/** Separator used by the canvas between a channel id and a model name. */
const CHANNEL_MODEL_SEPARATOR = '::'

/** Top-level canvas settings that may reference a channel-scoped model option. */
const MODEL_SELECTION_KEYS = [
  'model',
  'imageModel',
  'videoModel',
  'textModel',
  'audioModel',
] as const

type JsonRecord = Record<string, unknown>

function isRecord(value: unknown): value is JsonRecord {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** Channel id referenced by an encoded `channelId::model` option, or null. */
function channelIdOfOption(value: unknown): string | null {
  if (typeof value !== 'string') return null
  const index = value.indexOf(CHANNEL_MODEL_SEPARATOR)
  if (index <= 0) return null
  return value.slice(0, index)
}

function isPlatformChannel(channel: unknown): boolean {
  return isRecord(channel) && channel.platformManaged === true
}

function channelApiKey(channel: unknown): string {
  if (!isRecord(channel)) return ''
  return typeof channel.apiKey === 'string' ? channel.apiKey : ''
}

/**
 * Remove platform-injected canvas channels from local storage.
 *
 * Safe to call when nothing was injected, when storage is unavailable, or when the
 * stored payload is not the shape this code understands (the entry is then dropped so a
 * stale credential cannot linger).
 */
export function clearPlatformInjectedCanvasChannels(): void {
  if (typeof window === 'undefined') return

  try {
    for (const key of SHARED_APP_STORAGE_KEYS) {
      window.localStorage.removeItem(key)
    }
  } catch {
    // Ignore storage access errors in restricted browsing contexts.
  }

  let raw: string | null = null
  try {
    raw = window.localStorage.getItem(CANVAS_CONFIG_STORAGE_KEY)
  } catch {
    return
  }
  if (!raw) return

  let persisted: unknown
  try {
    persisted = JSON.parse(raw)
  } catch {
    window.localStorage.removeItem(CANVAS_CONFIG_STORAGE_KEY)
    return
  }

  if (!isRecord(persisted) || !isRecord(persisted.state)) return
  const config = persisted.state.config
  if (!isRecord(config)) return

  const channels = Array.isArray(config.channels) ? config.channels : []
  const platformChannels = channels.filter(isPlatformChannel)
  if (platformChannels.length === 0) return

  const remainingChannels = channels.filter(
    (channel) => !isPlatformChannel(channel)
  )
  if (remainingChannels.length === 0) {
    // Nothing but the injected channel was configured: drop the entry entirely so no
    // key material is left behind.
    window.localStorage.removeItem(CANVAS_CONFIG_STORAGE_KEY)
    return
  }

  const remainingIds = new Set(
    remainingChannels
      .map((channel) =>
        isRecord(channel) && typeof channel.id === 'string' ? channel.id : ''
      )
      .filter((id) => id.length > 0)
  )

  config.channels = remainingChannels

  for (const key of MODEL_SELECTION_KEYS) {
    const channelId = channelIdOfOption(config[key])
    if (channelId !== null && !remainingIds.has(channelId)) {
      config[key] = ''
    }
  }

  if (Array.isArray(config.models)) {
    config.models = config.models.filter((option) => {
      const channelId = channelIdOfOption(option)
      return channelId === null || remainingIds.has(channelId)
    })
  }

  // The canvas keeps a legacy copy of the first channel's credentials at the top level.
  const removedApiKeys = new Set(platformChannels.map(channelApiKey))
  if (typeof config.apiKey === 'string' && removedApiKeys.has(config.apiKey)) {
    config.apiKey = ''
  }

  try {
    window.localStorage.setItem(
      CANVAS_CONFIG_STORAGE_KEY,
      JSON.stringify(persisted)
    )
  } catch {
    window.localStorage.removeItem(CANVAS_CONFIG_STORAGE_KEY)
  }
}
