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
 * Public surface of the canvas feature.
 */

export { CanvasWorkspace } from './components/canvas-workspace'
export { ensureCanvasChannels } from './api'
export type {
  CanvasChannel,
  CanvasChannelFailure,
  CanvasChannelsResult,
} from './api'
export {
  useCanvasChannels,
  canvasChannelsQueryKey,
} from './hooks/use-canvas-channels'
export {
  CANVAS_APP_PATH,
  CANVAS_CREDENTIALS_MESSAGE,
  CANVAS_PLATFORM_CHANNELS,
  CANVAS_READY_MESSAGE,
  CANVAS_TOKEN_NAME,
} from './constants'
export type { CanvasChannelPlan, CanvasChannelPurpose } from './constants'
