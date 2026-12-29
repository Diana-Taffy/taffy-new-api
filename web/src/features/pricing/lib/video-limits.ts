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
import type { PricingModel, VideoLimits } from '../types'

const MAX_REFERENCE_COUNT = 1000
const MAX_VIDEO_SECONDS = 86400
const MAX_PROMPT_LENGTH = 1000000
const MAX_PARSE_DESCRIPTION_LEN = 2000

function validBoundedInt(
  value: unknown,
  min: number,
  max: number
): number | undefined {
  if (typeof value !== 'number' || !Number.isFinite(value)) return undefined
  const n = Math.trunc(value)
  return n >= min && n <= max ? n : undefined
}

function hasAnyLimit(limits: VideoLimits | null | undefined): boolean {
  if (!limits) return false
  return (
    limits.max_reference_images !== undefined ||
    limits.max_reference_videos !== undefined ||
    limits.max_reference_audios !== undefined ||
    limits.min_seconds !== undefined ||
    limits.max_seconds !== undefined ||
    limits.max_prompt_length !== undefined
  )
}

function cleanLimits(raw: VideoLimits | null | undefined): VideoLimits {
  if (!raw) return {}
  return {
    max_reference_images: validBoundedInt(
      raw.max_reference_images,
      0,
      MAX_REFERENCE_COUNT
    ),
    max_reference_videos: validBoundedInt(
      raw.max_reference_videos,
      0,
      MAX_REFERENCE_COUNT
    ),
    max_reference_audios: validBoundedInt(
      raw.max_reference_audios,
      0,
      MAX_REFERENCE_COUNT
    ),
    min_seconds: validBoundedInt(raw.min_seconds, 1, MAX_VIDEO_SECONDS),
    max_seconds: validBoundedInt(raw.max_seconds, 1, MAX_VIDEO_SECONDS),
    max_prompt_length: validBoundedInt(
      raw.max_prompt_length,
      1,
      MAX_PROMPT_LENGTH
    ),
  }
}

export function isVideoModel(model: PricingModel): boolean {
  if (hasAnyLimit(cleanLimits(model.video_limits))) return true
  if (
    model.billing_plugin_variants?.some((variant) =>
      variant.clmm_limits?.some((entry) => hasAnyLimit(cleanLimits(entry)))
    )
  ) {
    return true
  }
  const endpoints = model.supported_endpoint_types ?? []
  if (
    endpoints.some((ep) => {
      const lower = ep.toLowerCase()
      return lower === 'openai-video' || lower.includes('video')
    })
  ) {
    return true
  }
  const schema = model.billing_usage_schema
  if (
    schema &&
    ('video_count' in schema ||
      'video_input' in schema ||
      'reference_seconds' in schema)
  ) {
    return true
  }
  return false
}

function parseIntString(raw: string): number | undefined {
  const digits = raw.replaceAll(',', '').trim()
  if (!digits) return undefined
  const parsed = Number.parseInt(digits, 10)
  return Number.isFinite(parsed) ? parsed : undefined
}

/**
 * Fallback parser that extracts video reference/duration/prompt limits from
 * Chinese/English model descriptions and model names when structured limits
 * have not yet been entered in admin metadata.
 */
export function parseVideoLimitsFromMetadata(
  modelName: string,
  description: string | undefined
): VideoLimits {
  // Collapse whitespace and cap length before regex matching to guarantee linear-time parsing.
  const text = (description || '')
    .replaceAll('\u200b', '')
    .replaceAll(/\s+/g, ' ')
    .trim()
    .slice(0, MAX_PARSE_DESCRIPTION_LEN)
  const result: VideoLimits = {}

  if (text) {
    // Images: "30图", "9 图", "50 张参考图", "1 张图片"
    const imgMatch = /(\d{1,4})\s?(?:张\s?)?(?:参考)?图片?/.exec(text)
    if (imgMatch) {
      result.max_reference_images = parseIntString(imgMatch[1])
    } else if (text.includes('不支持参考图')) {
      result.max_reference_images = 0
    }

    // Videos: explicit unsupported or "10视频", "5个参考视频", "10视", "1 段视频"
    if (text.includes('不支持参考视频')) {
      result.max_reference_videos = 0
    } else {
      const vidMatch =
        /(\d{1,4})\s?(?:(?:个|段)\s?)?(?:参考)?视频|(\d{1,4})\s?视(?!频)/.exec(
          text
        )
      if (vidMatch) {
        result.max_reference_videos = parseIntString(vidMatch[1] ?? vidMatch[2])
      }
    }

    // Audios: explicit unsupported or "10音频", "3音频", "10音", "≤6 段音频"
    if (text.includes('不支持参考音频')) {
      result.max_reference_audios = 0
    } else {
      const audMatch =
        /(\d{1,4})\s?(?:(?:个|段)\s?)?(?:参考)?音频|(\d{1,4})\s?音(?!频)/.exec(
          text
        )
      if (audMatch) {
        result.max_reference_audios = parseIntString(audMatch[1] ?? audMatch[2])
      }
    }

    // Shorthand numeric triple: "30 10 10" or "30 0 10全参考"
    if (
      result.max_reference_images === undefined &&
      result.max_reference_audios === undefined
    ) {
      const tripleMatch =
        /(?:^|[\s，,、])(\d{1,2}) (\d{1,2}) (\d{1,2})(?:\s?全参考|$|[\s，,。])/.exec(
          text
        )
      if (tripleMatch) {
        const imgs = parseIntString(tripleMatch[1])
        const vids = parseIntString(tripleMatch[2])
        const auds = parseIntString(tripleMatch[3])
        if (imgs !== undefined && vids !== undefined && auds !== undefined) {
          result.max_reference_images = imgs
          if (result.max_reference_videos === undefined) {
            result.max_reference_videos = vids
          }
          result.max_reference_audios = auds
        }
      }
    }

    // Duration range: "4-30s", "4–30 秒", "5-30s", "2–45 秒"
    const durationMatch =
      /(\d{1,5})\s?[-–—~～至到]\s?(\d{1,5})\s?(?:s|S|秒)/.exec(text)
    if (durationMatch) {
      const minVal = parseIntString(durationMatch[1])
      const maxVal = parseIntString(durationMatch[2])
      if (minVal && maxVal && minVal <= maxVal) {
        result.min_seconds = minVal
        result.max_seconds = maxVal
      }
    } else {
      const maxOnlyMatch =
        /(?:输出视频最大|不能超过|最长|最大时长)\s?(\d{1,5})\s?(?:s|S|秒)/.exec(
          text
        )
      if (maxOnlyMatch) {
        result.max_seconds = parseIntString(maxOnlyMatch[1])
      }
    }

    // Prompt length: "18000提示词", "8000提示词", "提示词: ≤15,000 字符"
    const promptMatch =
      /(\d{3,6}(?:,\d{3})?)\s?(?:字符?\s?)?提示词|提示词\s?[:：]?\s?(?:≤|<=)?\s?(\d{3,6}(?:,\d{3})?)/.exec(
        text
      )
    if (promptMatch) {
      result.max_prompt_length = parseIntString(
        promptMatch[1] ?? promptMatch[2]
      )
    }
  }

  // Fallback duration from model name suffix such as "-15s", "-30s", "-25s"
  if (result.max_seconds === undefined) {
    const safeName = (modelName || '').slice(0, 256)
    const suffixMatch = /(?:^|[-_\s])(\d{1,5})s(?:$|[-_\s])/i.exec(safeName)
    if (suffixMatch) {
      const maxSec = parseIntString(suffixMatch[1])
      if (maxSec && maxSec >= 4) {
        result.min_seconds = result.min_seconds ?? 4
        result.max_seconds = maxSec
      }
    }
  }

  return cleanLimits(result)
}

/**
 * Resolves effective video capability limits for a Model Square card:
 * 1) Admin-configured `model.video_limits` (highest priority)
 * 2) Plugin-provided `clmm_limits`
 * 3) Auto-parsed limits from description + model name (fallback)
 */
export function resolveVideoLimits(model: PricingModel): VideoLimits | null {
  if (!isVideoModel(model)) return null

  const adminLimits = cleanLimits(model.video_limits)
  const pluginLimits = cleanLimits(
    model.billing_plugin_variants?.find((v) => v.clmm_limits?.length)
      ?.clmm_limits?.[0]
  )
  const parsedLimits = parseVideoLimitsFromMetadata(
    model.model_name,
    model.description
  )

  const merged: VideoLimits = {
    max_reference_images:
      adminLimits.max_reference_images ??
      pluginLimits.max_reference_images ??
      parsedLimits.max_reference_images,
    max_reference_videos:
      adminLimits.max_reference_videos ??
      pluginLimits.max_reference_videos ??
      parsedLimits.max_reference_videos,
    max_reference_audios:
      adminLimits.max_reference_audios ??
      pluginLimits.max_reference_audios ??
      parsedLimits.max_reference_audios,
    min_seconds:
      adminLimits.min_seconds ??
      pluginLimits.min_seconds ??
      parsedLimits.min_seconds,
    max_seconds:
      adminLimits.max_seconds ??
      pluginLimits.max_seconds ??
      parsedLimits.max_seconds,
    max_prompt_length:
      adminLimits.max_prompt_length ??
      pluginLimits.max_prompt_length ??
      parsedLimits.max_prompt_length,
  }

  if (
    merged.min_seconds !== undefined &&
    merged.max_seconds !== undefined &&
    merged.min_seconds > merged.max_seconds
  ) {
    merged.min_seconds = undefined
  }

  return hasAnyLimit(merged) ? merged : null
}
