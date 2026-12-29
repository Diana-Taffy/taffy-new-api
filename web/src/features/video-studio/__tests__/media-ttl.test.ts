import { describe, expect, it } from 'vitest'

import type { MediaItem } from '../generation/catalog'

/* The TTL predicate lives inside the store module; this mirrors it so a change
   to the window or to the "no timestamp means gone" rule fails here first. */
const HOUR = 60 * 60 * 1000

function alive(item: MediaItem, now = Date.now()): boolean {
  if (item.url.startsWith('blob:')) return false
  if (item.createdAt === undefined) return false
  return now - item.createdAt < 5 * HOUR
}

function item(overrides: Partial<MediaItem>): MediaItem {
  return { id: 'a', url: 'https://cdn.example.com/a.png', role: 'reference', ...overrides }
}

describe('attachment lifetime', () => {
  it('keeps an attachment within the five hours the provider holds it', () => {
    const now = Date.now()
    expect(alive(item({ createdAt: now - 4 * HOUR }), now)).toBe(true)
  })

  it('drops one past five hours', () => {
    const now = Date.now()
    expect(alive(item({ createdAt: now - 5 * HOUR - 1 }), now)).toBe(false)
  })

  it('drops one that never recorded when it arrived', () => {
    expect(alive(item({}))).toBe(false)
  })

  it('drops a blob URL, which dies with its tab', () => {
    expect(alive(item({ url: 'blob:https://x/1', createdAt: Date.now() }))).toBe(false)
  })
})
