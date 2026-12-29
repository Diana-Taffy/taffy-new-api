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
import { useQuery } from '@tanstack/react-query'

import { ensureCanvasChannels } from '../api'

/** Query key for the workspace channel lookup; cleared with the rest of the cache on sign-out. */
export const canvasChannelsQueryKey = ['canvas', 'channels'] as const

/**
 * Load (creating on demand) the API keys used by the embedded canvas.
 *
 * Every key stays in the query cache and in memory only; they reach the iframe through
 * postMessage so they never appear in the page URL or in browser history.
 */
export function useCanvasChannels() {
  return useQuery({
    queryKey: canvasChannelsQueryKey,
    queryFn: ensureCanvasChannels,
    staleTime: 5 * 60 * 1000,
    retry: 1,
  })
}
