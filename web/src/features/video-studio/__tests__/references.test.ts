import { describe, expect, it } from 'vitest'

import { buildVideoBody, newReference, preparePrompt } from '../references'

const image = new File(['image'], 'reference.png', { type: 'image/png' })
const a = newReference(image, 'image', 1)
const b = newReference(image, 'image', 2)

describe('video studio references', () => {
  it('remaps by the final request order without rebinding artwork in the draft', () => {
    expect(preparePrompt('用@图片1做主体，参考＠Image2的布光', [b, a])).toEqual(
      {
        text: '用@图片2做主体，参考@图片1的布光',
        missing: [],
      }
    )
    expect(preparePrompt('联系 name@Image1.example', [])).toEqual({
      text: '联系 name@Image1.example',
      missing: [],
    })
  })

  it('retains a missing label after another asset is attached', () => {
    expect(preparePrompt('参考@图片1，再用@图片2', [b])).toEqual({
      text: '参考@图片1，再用@图片1',
      missing: ['@图片1'],
    })
  })

  it('sends Seedance reference roles, duration, and audio without duplicating images', () => {
    expect(
      buildVideoBody({
        model: 'doubao-seedance-2-5-260628',
        prompt: '场景',
        seconds: '8',
        ratio: '9:16',
        resolution: '720p',
        audio: false,
        assets: [
          { role: 'image', url: 'https://example.test/a.png' },
          { role: 'video', url: 'https://example.test/b.mp4' },
        ],
      })
    ).toEqual({
      model: 'doubao-seedance-2-5-260628',
      prompt: '场景',
      seconds: 8,
      metadata: {
        ratio: '9:16',
        resolution: '720p',
        generate_audio: false,
        content: [
          {
            type: 'image_url',
            role: 'reference_image',
            image_url: { url: 'https://example.test/a.png' },
          },
          {
            type: 'video_url',
            role: 'reference_video',
            video_url: { url: 'https://example.test/b.mp4' },
          },
        ],
      },
    })
  })

  it('uses named media for Wan frames', () => {
    expect(
      buildVideoBody({
        model: 'wan3.0-video',
        prompt: '场景',
        seconds: '',
        ratio: '',
        resolution: '',
        audio: true,
        assets: [
          { role: 'first', url: 'https://example.test/first.png' },
          { role: 'last', url: 'https://example.test/last.png' },
        ],
      })
    ).toEqual({
      model: 'wan3.0-video',
      prompt: '场景',
      audio: true,
      media: [
        { type: 'first_frame', url: 'https://example.test/first.png' },
        { type: 'last_frame', url: 'https://example.test/last.png' },
      ],
    })
  })
})
