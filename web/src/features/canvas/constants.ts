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
 * Shared constants for the embedded infinite-canvas workspace.
 *
 * The canvas bundle is served from `/canvas-app/` on this origin, so the page and the
 * iframe share `window.location.origin`. That is what allows a postMessage handshake
 * without ever putting the API key into a URL.
 */

/**
 * Legacy token name reserved for the canvas workspace.
 *
 * New deployments provision one token per group (see `CANVAS_PLATFORM_CHANNELS`); this
 * name is only kept so an upgraded deployment can still recognise the older token.
 */
export const CANVAS_TOKEN_NAME = 'canvas-default'

/** What a provisioned token is used for inside the canvas. */
export type CanvasChannelPurpose = 'text' | 'image' | 'video'

/**
 * One platform channel the console provisions for the canvas workspace.
 *
 * A token's `group` field decides which models `/v1/models` reports, so the canvas needs
 * one token per group instead of a single shared key. The group name doubles as the
 * channel name shown inside the canvas.
 */
export type CanvasChannelPlan = {
  /** Primary new-api group whose channels/models this token can reach. */
  group: string
  /**
   * Optional fallback group names checked in order after `group` when the
   * deployment uses a different naming convention (e.g. `画图组` vs `生图组`).
   */
  groupAliases?: readonly string[]
  /** Canvas side purpose; every model of the channel inherits it. */
  purpose: CanvasChannelPurpose
  /** Stable token name, so usage logs stay attributable per purpose. */
  tokenName: string
  /** Lower wins when several channels serve the same purpose. */
  priority: number
}

/**
 * Groups the canvas imports as platform channels.
 *
 * Groups without channels or without billing-configured models simply produce an empty
 * channel: the canvas keeps it and fills the models in on the next refresh, so adding a
 * channel on the console side needs no front-end change.
 *
 * Keep this list in sync with the groups that actually exist in the console: a name that
 * does not resolve makes the canvas token point at a group with no channels, and every
 * model list under that purpose comes back empty.
 */
export const CANVAS_PLATFORM_CHANNELS: readonly CanvasChannelPlan[] = [
  { group: 'ChatGPT', purpose: 'text', tokenName: 'canvas-text-chatgpt', priority: 0 },
  { group: 'Claude', purpose: 'text', tokenName: 'canvas-text-claude', priority: 1 },
  { group: 'claude-kiro', purpose: 'text', tokenName: 'canvas-text-kiro', priority: 2 },
  { group: '视频组', purpose: 'video', tokenName: 'canvas-video', priority: 0 },
  { group: '低价组', purpose: 'video', tokenName: 'canvas-video-low', priority: 1 },
  {
    group: '画图组',
    groupAliases: ['生图组'],
    purpose: 'image',
    tokenName: 'canvas-image',
    priority: 0,
  },
]

/** Public path of the embedded canvas app (must match the build `VITE_BASE`). */
export const CANVAS_APP_PATH = '/canvas-app/'

/** postMessage type sent by the canvas once it can accept credentials. */
export const CANVAS_READY_MESSAGE = 'newapi:ready'

/** postMessage type used to hand the API key to the canvas. */
export const CANVAS_CREDENTIALS_MESSAGE = 'newapi:credentials'

/** How long to wait for the canvas handshake before offering a reload. */
export const CANVAS_HANDSHAKE_TIMEOUT_MS = 20000

/** i18n keys for failures raised while preparing the canvas token. */
export const CANVAS_ERROR_MESSAGES = {
  loadTokens: 'Failed to load API keys',
  createToken: 'Failed to create the canvas API key',
  readToken: 'Failed to read the canvas API key',
} as const
