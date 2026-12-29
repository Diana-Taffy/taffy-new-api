import '@fontsource-variable/inter'
import { useEffect, useState } from 'react'

import { ConcurrencyNoticeGate } from '@/features/subscriptions/components/concurrency-limit-dialog'

import { loadCatalog } from './generation/catalog/load'
import { OpenHiggsfieldApp } from './ohf/openhiggsfield-app'

import './ohf/openhiggsfield.css'

type Boot = 'loading' | 'ready' | 'empty' | 'error'

export function VideoStudio() {
  const [boot, setBoot] = useState<Boot>('loading')
  const [message, setMessage] = useState('')

  useEffect(() => {
    let live = true
    void loadCatalog()
      .then((entries) => {
        if (!live) return
        setBoot(entries.length > 0 ? 'ready' : 'empty')
      })
      .catch((error: unknown) => {
        if (!live) return
        setMessage(error instanceof Error ? error.message : String(error))
        setBoot('error')
      })
    return () => {
      live = false
    }
  }, [])

  const content =
    boot === 'ready' ? (
      <div
        style={
          {
            height: '100%',
            '--font-ohf-inter': 'Inter Variable',
          } as React.CSSProperties
        }
      >
        <OpenHiggsfieldApp />
      </div>
    ) : (
      <div
        style={{
          height: '100%',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          background: '#0a0a0b',
          color: '#a8aeaf',
          fontFamily: 'Inter, ui-sans-serif, system-ui, sans-serif',
          fontSize: 14,
        }}
      >
        {boot === 'loading' ? '正在加载模型…' : null}
        {boot === 'empty' ? '你的账号暂时没有可用的视频模型。' : null}
        {boot === 'error' ? `模型加载失败——${message}` : null}
      </div>
    )

  return (
    <>
      {content}
      {/* The studio submits tasks without leaving the page, so the "one slot =
          one task" notice has to live here too. The refusal dialog is mounted
          once in AuthenticatedLayout — mounting it here as well would stack two
          copies of the same modal. */}
      <ConcurrencyNoticeGate variant='studio' />
    </>
  )
}
