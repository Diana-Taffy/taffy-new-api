import { describe, expect, it } from 'vitest'

import {
  ASPECTS,
  buildModelEntry,
  getModel,
  setCatalog,
} from '../generation/catalog'

describe('dynamic catalog', () => {
  it('keeps the raw model id so the relay receives it unchanged', () => {
    const entry = buildModelEntry({
      model: 'doubao-seedance-2-5-pro-260628',
      group: '视频组',
    })
    expect(entry.id).toBe('doubao-seedance-2-5-pro-260628')
    expect(entry.surface).toBe('video')
    expect(entry.group).toBe('视频组')
    expect(entry.label).toBe('Seedance 2.5 Pro 260628')
  })

  it('offers the full Seedance 2 media and dial set', () => {
    const { roles, settings } = buildModelEntry({
      model: 'doubao-seedance-2-5-pro',
      group: 'g',
    })
    expect(roles).toEqual({
      start: 1,
      end: 1,
      reference: 9,
      video: 3,
      audio: 3,
    })
    expect(settings.aspectRatio).toEqual({
      type: 'enum',
      values: ASPECTS,
      default: '16:9',
    })
    expect(settings.resolution).toEqual({
      type: 'enum',
      values: ['480p', '720p', '1080p'],
      default: '720p',
    })
    expect(settings.duration).toEqual({
      type: 'range',
      min: 1,
      max: 45,
      default: 5,
      step: 1,
    })
    expect(settings.generateAudio).toEqual({ type: 'boolean', default: true })
  })

  it('caps a fast Seedance 2 at 720p and keeps the 1-45s range', () => {
    const { settings } = buildModelEntry({
      model: 'doubao-seedance-2-fast',
      group: 'g',
    })
    expect(settings.resolution).toEqual({
      type: 'enum',
      values: ['480p', '720p'],
      default: '720p',
    })
    expect(settings.duration).toEqual({
      type: 'range',
      min: 1,
      max: 45,
      default: 5,
      step: 1,
    })
  })

  it('maps minimax-h3 to its own resolution scale', () => {
    const entry = buildModelEntry({ model: 'minimax-h3', group: 'g' })
    expect(entry.roles).toEqual({ start: 1, reference: 4 })
    expect(entry.settings.resolution).toEqual({
      type: 'enum',
      values: ['768P', '2K'],
      default: '768P',
    })
    expect(entry.settings.duration).toEqual({
      type: 'range',
      min: 4,
      max: 45,
      default: 6,
    })
  })

  it('maps wan3.0-video to the Wan media body', () => {
    const entry = buildModelEntry({ model: 'wan3.0-video', group: 'g' })
    expect(entry.roles).toEqual({
      start: 1,
      end: 1,
      reference: 4,
      video: 3,
      audio: 3,
    })
    expect(entry.settings.resolution).toEqual({
      type: 'enum',
      values: ['480P', '720P', '1080P'],
      default: '720P',
    })
    expect(entry.settings.duration).toEqual({
      type: 'range',
      min: 2,
      max: 45,
      default: 5,
    })
    expect(entry.settings.generateAudio).toEqual({
      type: 'boolean',
      default: true,
    })
  })

  it('gives Kling a five second duration step', () => {
    const entry = buildModelEntry({ model: 'kling-v2-5', group: 'g' })
    expect(entry.roles).toEqual({ start: 1, end: 1 })
    expect(entry.settings.aspectRatio).toEqual({
      type: 'enum',
      values: ['16:9', '9:16', '1:1'],
      default: '16:9',
    })
    expect(entry.settings.duration).toEqual({
      type: 'range',
      min: 5,
      max: 45,
      default: 5,
      step: 5,
    })
  })

  it('sends no unsupported knobs for an unknown model', () => {
    const entry = buildModelEntry({ model: 'mystery-video-1', group: 'g' })
    expect(entry.roles).toEqual({ start: 1 })
    expect(entry.settings).toEqual({})
    expect(entry.label).toBe('Mystery Video 1')
  })

  it('never throws for an id outside the catalog', () => {
    setCatalog([buildModelEntry({ model: 'wan2.6', group: 'g' })])
    expect(getModel('not-listed').id).toBe('wan2.6')
    setCatalog([buildModelEntry({ model: 'minimax-h3', group: 'g' })])
    expect(getModel('minimax-h3').id).toBe('minimax-h3')
    setCatalog([])
    expect(getModel('anything').id).toBe('')
  })
})
