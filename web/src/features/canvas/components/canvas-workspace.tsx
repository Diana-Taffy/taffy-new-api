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
/* eslint-disable react/iframe-missing-sandbox */
// The canvas app is part of this deployment and runs on this origin: it reads and writes
// its projects in localStorage, uses same-origin history routing, and completes the
// credential handshake with postMessage. An opaque-origin sandbox would break all three,
// so the frame is intentionally not sandboxed here.
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { useSidebar } from '@/components/ui/sidebar'

import type { CanvasChannel } from '../api'
import {
  CANVAS_APP_PATH,
  CANVAS_CREDENTIALS_MESSAGE,
  CANVAS_HANDSHAKE_TIMEOUT_MS,
  CANVAS_READY_MESSAGE,
} from '../constants'
import { useCanvasChannels } from '../hooks/use-canvas-channels'

/** Narrow an unknown postMessage payload to the canvas readiness signal. */
function isCanvasReadyMessage(payload: unknown): boolean {
  if (!payload || typeof payload !== 'object') return false
  return (payload as { type?: unknown }).type === CANVAS_READY_MESSAGE
}

/**
 * Pick the channel the legacy single-key payload should point at.
 *
 * Text channels are ordered by priority, so the primary assistant channel wins; any
 * remaining channel is used as a fallback for a canvas build that only reads the
 * top-level `apiKey`.
 */
function pickLegacyChannel(channels: CanvasChannel[]): CanvasChannel | null {
  const ordered = [...channels].sort((a, b) => a.priority - b.priority)
  return ordered.find((channel) => channel.purpose === 'text') ?? ordered[0] ?? null
}

/**
 * Full-viewport host for the embedded infinite-canvas app.
 *
 * The console sidebar collapses while the workspace is open so the canvas gets the
 * whole viewport, and the per-group API keys are handed over through a same-origin
 * postMessage handshake once the canvas reports that it is ready to accept them.
 */
export function CanvasWorkspace() {
  const { t } = useTranslation()
  const channels = useCanvasChannels()
  const iframeRef = useRef<HTMLIFrameElement | null>(null)
  const channelsRef = useRef(channels.data)
  const readyRef = useRef(false)
  const initialSidebarOpenRef = useRef<boolean | null>(null)
  const [credentialsSent, setCredentialsSent] = useState(false)
  const [reloadToken, setReloadToken] = useState(0)
  const [handshakeTimedOut, setHandshakeTimedOut] = useState(false)
  const { open, setOpen } = useSidebar()

  useEffect(() => {
    channelsRef.current = channels.data
  }, [channels.data])

  // Collapse the console sidebar for the whole visit and restore the previous state
  // afterwards, so leaving the canvas does not permanently change the user's layout.
  useEffect(() => {
    if (initialSidebarOpenRef.current === null) {
      initialSidebarOpenRef.current = open
    }
    setOpen(false)
  }, [open, setOpen])

  useEffect(() => {
    return () => {
      if (initialSidebarOpenRef.current !== null) {
        setOpen(initialSidebarOpenRef.current)
      }
    }
  }, [setOpen])

  const sendCredentials = useCallback((target: Window | null): boolean => {
    const current = channelsRef.current
    if (!target || !current || current.channels.length === 0) return false
    const baseUrl = window.location.origin
    const legacy = pickLegacyChannel(current.channels)
    target.postMessage(
      {
        type: CANVAS_CREDENTIALS_MESSAGE,
        // Legacy top-level credentials: an older canvas bundle only reads these.
        baseUrl,
        apiKey: legacy?.apiKey ?? '',
        channels: current.channels.map((channel) => ({
          group: channel.group,
          purpose: channel.purpose,
          tokenName: channel.tokenName,
          baseUrl,
          apiKey: channel.apiKey,
        })),
      },
      baseUrl
    )
    return true
  }, [])

  useEffect(() => {
    const handleMessage = (event: MessageEvent) => {
      if (event.origin !== window.location.origin) return
      const frame = iframeRef.current
      if (!frame || event.source !== frame.contentWindow) return
      if (!isCanvasReadyMessage(event.data)) return
      readyRef.current = true
      setHandshakeTimedOut(false)
      if (sendCredentials(frame.contentWindow)) {
        setCredentialsSent(true)
      }
    }

    window.addEventListener('message', handleMessage)
    return () => window.removeEventListener('message', handleMessage)
  }, [sendCredentials])

  // The canvas may finish loading before the channel query resolves; send as soon as both
  // sides are ready. Re-sending on cache updates is safe, the canvas deduplicates it.
  useEffect(() => {
    if (!channels.data || !readyRef.current) return
    const frame = iframeRef.current
    if (sendCredentials(frame?.contentWindow ?? null)) {
      setCredentialsSent(true)
    }
  }, [channels.data, sendCredentials, reloadToken])

  useEffect(() => {
    if (credentialsSent) return
    const timer = window.setTimeout(
      () => setHandshakeTimedOut(true),
      CANVAS_HANDSHAKE_TIMEOUT_MS
    )
    return () => window.clearTimeout(timer)
  }, [credentialsSent, reloadToken])

  const handleRetry = () => {
    readyRef.current = false
    setCredentialsSent(false)
    setHandshakeTimedOut(false)
    setReloadToken((current) => current + 1)
    void channels.refetch()
  }

  const failureDescription = (): string | undefined => {
    if (channels.error instanceof Error) {
      return t(channels.error.message)
    }
    if (handshakeTimedOut) {
      return t('The canvas workspace is not responding. Reload to try again.')
    }
    return undefined
  }

  const hasFailure = Boolean(channels.error) || handshakeTimedOut

  return (
    <div className='bg-background relative h-full w-full overflow-hidden'>
      <iframe
        key={reloadToken}
        ref={iframeRef}
        src={CANVAS_APP_PATH}
        title={t('Infinite Canvas')}
        allow='clipboard-read; clipboard-write; fullscreen'
        className='h-full w-full border-0'
      />
      {hasFailure ? (
        <div className='bg-background absolute inset-0 flex items-center justify-center'>
          <ErrorState
            title={t('The canvas workspace could not be prepared.')}
            description={failureDescription()}
            onRetry={handleRetry}
          />
        </div>
      ) : null}
      {!hasFailure && !credentialsSent ? (
        <div className='bg-background absolute inset-0 flex items-center justify-center'>
          <LoadingState message={t('Preparing the canvas workspace...')} />
        </div>
      ) : null}
    </div>
  )
}
