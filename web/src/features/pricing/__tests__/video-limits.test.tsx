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
import { render, screen } from '@testing-library/react'
import { describe, expect, test } from 'vitest'

import { ModelCard } from '../components/model-card'
import { filterAndSortModels } from '../lib/filters'
import {
  parseVideoLimitsFromMetadata,
  resolveVideoLimits,
} from '../lib/video-limits'
import type { PricingModel } from '../types'

const baseVideoModel: PricingModel = {
  id: 1,
  model_name: '特价seedance-2.5',
  vendor_name: '即梦',
  description:
    '不支持参考视频 限时特价 满血 seedance-2.5 30图0视频10音频 自由时长，按秒计费 原生过真人脸 带数字水印 18000提示词',
  quota_type: 0,
  model_ratio: 37.5,
  completion_ratio: 1,
  enable_groups: ['default'],
  supported_endpoint_types: ['openai-video'],
  billing_mode: 'tiered_expr',
  billing_expr:
    'u("resolution") == "480p" && u("video_input") == "none" ? tier("480p·none", u("video_count") * 3.5) : u("resolution") == "480p" && u("video_input") == "video" ? tier("480p·video", u("video_count") * 0) : u("resolution") == "720p" && u("video_input") == "none" ? tier("720p·none", u("video_count") * 5.5) : u("resolution") == "1080p" && u("video_input") == "none" ? tier("1080p·none", u("video_count") * 9.5) : tier("unsupported", u("video_count") * 0)',
  billing_usage_schema: {
    resolution: {
      enum: ['480p', '720p', '1080p', '2k', '4k'],
      description: { en: 'Output video resolution', zh: '输出视频分辨率' },
    },
    video_count: {
      type: 'number',
      unit: 'count',
      description: { en: 'Video generation unit price', zh: '视频生成单价' },
    },
    video_input: {
      enum: ['none', 'video'],
      description: { en: 'Reference video input', zh: '参考视频输入' },
    },
  },
}

describe('resolveVideoLimits', () => {
  test('parses Chinese description and model suffix for video models', () => {
    const limits = resolveVideoLimits({
      ...baseVideoModel,
      model_name: 'yb-seedance-2.0-fast-15s',
      description:
        'seedance-2.0快速版 9图0视频3音频 原生过真人脸 按次计费 自由时长，不支持参考视频',
    })
    expect(limits).toEqual({
      max_reference_images: 9,
      max_reference_videos: 0,
      max_reference_audios: 3,
      min_seconds: 4,
      max_seconds: 15,
      max_prompt_length: undefined,
    })
  })

  test('prioritizes admin video_limits over plugin and description fallback', () => {
    const limits = resolveVideoLimits({
      ...baseVideoModel,
      video_limits: {
        max_reference_images: 50,
        max_reference_videos: 0,
        min_seconds: 4,
        max_seconds: 30,
      },
    })
    expect(limits).toEqual({
      max_reference_images: 50,
      max_reference_videos: 0,
      max_reference_audios: 10,
      min_seconds: 4,
      max_seconds: 30,
      max_prompt_length: 18000,
    })
  })

  test('returns null for non-video chat models', () => {
    const chatModel: PricingModel = {
      id: 2,
      model_name: 'gpt-4o',
      description: '30图10视频10音频',
      quota_type: 0,
      model_ratio: 1,
      completion_ratio: 1,
      enable_groups: ['default'],
      supported_endpoint_types: ['openai'],
    }
    expect(resolveVideoLimits(chatModel)).toBeNull()
  })

  test('parses adversarial ReDoS payloads in linear time without stalling', () => {
    const start = performance.now()
    const payload1 = `中${' '.repeat(10_000)}x`
    const payload2 = `提示词${' '.repeat(10_000)}x`
    const payload3 = `中${'1'.repeat(20_000)}x`
    parseVideoLimitsFromMetadata('seedance-2.5', payload1)
    parseVideoLimitsFromMetadata('seedance-2.5', payload2)
    parseVideoLimitsFromMetadata('seedance-2.5', payload3)
    const elapsedMs = performance.now() - start
    expect(elapsedMs).toBeLessThan(100)
  })
})

describe('ModelCard video limits & task tier breakdown', () => {
  test('renders limit pills and filters out zero-priced tiers in table mode', () => {
    render(
      <ModelCard
        model={{
          ...baseVideoModel,
          video_limits: {
            max_reference_images: 30,
            max_reference_videos: 0,
            max_reference_audios: 10,
            min_seconds: 4,
            max_seconds: 30,
            max_prompt_length: 18000,
          },
        }}
        onClick={() => undefined}
      />
    )

    expect(screen.getByText('Ref images: ≤30')).toBeInTheDocument()
    expect(screen.getByText('Ref videos: Not supported')).toBeInTheDocument()
    expect(screen.getByText('Ref audios: ≤10')).toBeInTheDocument()
    expect(
      screen.getByText('Generation duration: 4–30 seconds')
    ).toBeInTheDocument()
    expect(screen.getByText('Prompt limit: ≤18,000 chars')).toBeInTheDocument()

    expect(
      screen.getByText(/Output video resolution: 480p · No reference video/)
    ).toBeInTheDocument()
    expect(
      screen.getByText(/Output video resolution: 720p · No reference video/)
    ).toBeInTheDocument()
    expect(
      screen.getByText(/Output video resolution: 1080p · No reference video/)
    ).toBeInTheDocument()
    // Zero-priced tiers (480p·video, unsupported) must not appear.
    expect(screen.queryByText(/With reference video/)).not.toBeInTheDocument()
  })

  test('renders seconds + reference_seconds inline breakdown with formula note', () => {
    const secondsModel: PricingModel = {
      id: 3,
      model_name: 'yb-seedance-2.0-fast',
      vendor_name: '即梦',
      quota_type: 0,
      model_ratio: 37.5,
      completion_ratio: 1,
      enable_groups: ['default'],
      supported_endpoint_types: ['openai-video'],
      video_limits: {
        max_reference_images: 9,
        max_reference_videos: 3,
        max_reference_audios: 3,
        min_seconds: 4,
        max_seconds: 15,
        max_prompt_length: 15000,
      },
      billing_mode: 'tiered_expr',
      billing_expr:
        'u("resolution") == "480p" ? tier("480p", u("reference_seconds") * 0.06 + u("seconds") * 0.06) : u("resolution") == "720p" ? tier("720p", u("reference_seconds") * 0.1 + u("seconds") * 0.1) : tier("1080p", u("reference_seconds") * 0 + u("seconds") * 0)',
      billing_usage_schema: {
        resolution: {
          enum: ['480p', '720p', '1080p'],
          description: { en: 'Output video resolution', zh: '输出视频分辨率' },
        },
        seconds: {
          type: 'number',
          unit: 'second',
          description: { en: 'Base video unit price', zh: '基础价格' },
        },
        reference_seconds: {
          type: 'number',
          unit: 'second',
          description: { en: 'Reference video unit price', zh: '有参考视频/s' },
        },
      },
    }

    render(<ModelCard model={secondsModel} onClick={() => undefined} />)

    expect(screen.getByText('480p')).toBeInTheDocument()
    expect(screen.getByText('720p')).toBeInTheDocument()
    expect(screen.queryByText('1080p')).not.toBeInTheDocument()
    expect(
      screen.getByText(
        'Generated seconds × base unit price + total reference video seconds (rounded after summing) × reference unit price.'
      )
    ).toBeInTheDocument()
  })

  test('renders golden glow border and Recommended badge on pinned ModelCard and floats pinned models first globally and within group filter', () => {
    render(
      <ModelCard
        model={{
          ...baseVideoModel,
          pinned: true,
        }}
        onClick={() => undefined}
      />
    )
    expect(screen.getByText('Recommended')).toBeInTheDocument()
    expect(
      document.querySelector('[data-pinned-model="true"]')
    ).toBeInTheDocument()
    expect(
      document.querySelector('[data-pinned-model-gold-border="true"]')
    ).toBeInTheDocument()

    const models: PricingModel[] = [
      { ...baseVideoModel, id: 1, model_name: 'alpha-model', enable_groups: ['video'] },
      { ...baseVideoModel, id: 2, model_name: 'pinned-two', enable_groups: ['video'], pinned: true },
      { ...baseVideoModel, id: 3, model_name: 'pinned-one', enable_groups: ['chat'], pinned: true },
      { ...baseVideoModel, id: 4, model_name: 'beta-model', enable_groups: ['video'] },
    ]
    const allSorted = filterAndSortModels(models, {
      search: '',
      vendor: 'all',
      group: 'all',
      quotaType: 'all',
      endpointType: 'all',
      tag: 'all',
      sortBy: 'name',
      pinnedModels: ['pinned-one', 'pinned-two'],
    })
    expect(allSorted.map((m) => m.model_name)).toEqual([
      'pinned-one',
      'pinned-two',
      'alpha-model',
      'beta-model',
    ])

    const videoGroupSorted = filterAndSortModels(models, {
      search: '',
      vendor: 'all',
      group: 'video',
      quotaType: 'all',
      endpointType: 'all',
      tag: 'all',
      sortBy: 'name',
      pinnedModels: ['pinned-one', 'pinned-two'],
    })
    expect(videoGroupSorted.map((m) => m.model_name)).toEqual([
      'pinned-two',
      'alpha-model',
      'beta-model',
    ])
  })
})
