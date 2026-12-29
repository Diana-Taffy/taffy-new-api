import { describe, expect, it } from 'vitest'

import { buildMentionEntries } from '../ohf/composer'
import { nameOfLink } from '../ohf/media-tray'
import type { MediaItem } from '../generation/catalog'

const roles = { start: 1, reference: 9 }

function item(url: string, role: MediaItem['role'], name?: string): MediaItem {
  return { id: url, url, role, name }
}

describe('buildMentionEntries', () => {
  it('shows the file name beside the slot label', () => {
    const entries = buildMentionEntries(
      [item('u1', 'reference', '方晏洲'), item('u2', 'reference', '张小荷')],
      roles
    )
    expect(entries.map((entry) => entry.label)).toEqual(['参考图1', '参考图2'])
    expect(entries.map((entry) => entry.name)).toEqual(['方晏洲', '张小荷'])
  })

  it('numbers each role on its own', () => {
    const entries = buildMentionEntries(
      [item('u1', 'start', '走廊'), item('u2', 'reference', '方晏洲'), item('u3', 'reference', '张小荷')],
      roles
    )
    expect(entries.map((entry) => entry.label)).toEqual(['首帧1', '参考图1', '参考图2'])
  })

  it('finds a row by the name the person gave it', () => {
    const entries = buildMentionEntries([item('u1', 'reference', '江清煖')], roles)
    expect(entries[0]?.search).toContain('江清煖')
  })

  it('leaves the name empty when the file had none', () => {
    const entries = buildMentionEntries([item('u1', 'reference')], roles)
    expect(entries[0]?.name).toBe('')
    expect(entries[0]?.label).toBe('参考图1')
  })

  it('drops a role the model does not accept', () => {
    const entries = buildMentionEntries([item('u1', 'audio', '旁白')], roles)
    expect(entries).toEqual([])
  })
})

describe('nameOfLink', () => {
  it('reads the last path segment without its extension', () => {
    expect(nameOfLink('https://cdn.example.com/a/方晏洲.png')).toBe('方晏洲')
    expect(nameOfLink('https://cdn.example.com/x/ref-abc.jpg?sign=1')).toBe('ref-abc')
  })

  it('returns nothing for a URL with no path', () => {
    expect(nameOfLink('https://cdn.example.com/')).toBeUndefined()
  })

  it('returns nothing for a string that is not a URL', () => {
    expect(nameOfLink('not a url')).toBeUndefined()
  })
})
