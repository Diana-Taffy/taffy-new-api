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
import { z } from 'zod'

import type { Model, VideoLimits } from '../types'
import { parseModelTags as parseTagsFromUtils } from './model-utils'

const optionalNonNegativeIntString = z
  .string()
  .default('')
  .refine(
    (value) => value.trim() === '' || (/^\d+$/.test(value.trim()) && Number(value.trim()) <= 1000),
    'Enter an integer between 0 and 1000'
  )

const optionalPositiveIntString = (max: number) =>
  z
    .string()
    .default('')
    .refine(
      (value) =>
        value.trim() === '' ||
        (/^\d+$/.test(value.trim()) &&
          Number(value.trim()) >= 1 &&
          Number(value.trim()) <= max),
      `Enter an integer between 1 and ${max}`
    )

// ============================================================================
// Model Form Schema
// ============================================================================

/**
 * Model form validation schema
 */
export const modelFormSchema = z
  .object({
    id: z.number().optional(),
    model_name: z.string().min(1, 'Model name is required'),
    description: z.string().default(''),
    icon: z.string().default(''),
    tags: z.array(z.string()).default([]),
    vendor_id: z.number(),
    endpoints: z.string().default(''),
    name_rule: z.number().min(0).max(3).default(0),
    status: z.boolean().default(true),
    sync_official: z.boolean().default(true),
    enable_groups: z.array(z.string()).default([]),
    quota_types: z.array(z.number()).default([]),
    video_max_reference_images: optionalNonNegativeIntString,
    video_max_reference_videos: optionalNonNegativeIntString,
    video_max_reference_audios: optionalNonNegativeIntString,
    video_min_seconds: optionalPositiveIntString(86400),
    video_max_seconds: optionalPositiveIntString(86400),
    video_max_prompt_length: optionalPositiveIntString(1000000),
  })
  .superRefine((values, ctx) => {
    const minStr = values.video_min_seconds.trim()
    const maxStr = values.video_max_seconds.trim()
    if (minStr && maxStr && Number(minStr) > Number(maxStr)) {
      ctx.addIssue({
        code: 'custom',
        path: ['video_max_seconds'],
        message: 'Max seconds must be greater than or equal to min seconds',
      })
    }
  })

export type ModelFormValues = z.infer<typeof modelFormSchema>

export const MODEL_FORM_DEFAULT_VALUES: ModelFormValues = {
  model_name: '',
  description: '',
  icon: '',
  tags: [],
  vendor_id: 0,
  endpoints: '',
  name_rule: 0,
  status: true,
  sync_official: true,
  enable_groups: [],
  quota_types: [],
  video_max_reference_images: '',
  video_max_reference_videos: '',
  video_max_reference_audios: '',
  video_min_seconds: '',
  video_max_seconds: '',
  video_max_prompt_length: '',
}

// ============================================================================
// Vendor Form Schema
// ============================================================================

/**
 * Vendor form validation schema
 */
export const vendorFormSchema = z.object({
  id: z.number().optional(),
  name: z.string().min(1, 'Vendor name is required'),
  description: z.string().default(''),
  icon: z.string().default(''),
  status: z.number().default(1),
})

export type VendorFormValues = z.infer<typeof vendorFormSchema>

// ============================================================================
// Form Data Transformation
// ============================================================================

function intToInput(value: number | undefined): string {
  return typeof value === 'number' && Number.isFinite(value)
    ? String(Math.trunc(value))
    : ''
}

function inputToInt(value: string | undefined): number | undefined {
  const trimmed = (value ?? '').trim()
  if (!trimmed) return undefined
  const parsed = Number.parseInt(trimmed, 10)
  return Number.isFinite(parsed) ? parsed : undefined
}

function buildVideoLimitsPayload(
  formData: ModelFormValues
): VideoLimits | null {
  const limits: VideoLimits = {}
  const maxImages = inputToInt(formData.video_max_reference_images)
  const maxVideos = inputToInt(formData.video_max_reference_videos)
  const maxAudios = inputToInt(formData.video_max_reference_audios)
  const minSeconds = inputToInt(formData.video_min_seconds)
  const maxSeconds = inputToInt(formData.video_max_seconds)
  const maxPromptLength = inputToInt(formData.video_max_prompt_length)
  if (maxImages !== undefined) limits.max_reference_images = maxImages
  if (maxVideos !== undefined) limits.max_reference_videos = maxVideos
  if (maxAudios !== undefined) limits.max_reference_audios = maxAudios
  if (minSeconds !== undefined) limits.min_seconds = minSeconds
  if (maxSeconds !== undefined) limits.max_seconds = maxSeconds
  if (maxPromptLength !== undefined) limits.max_prompt_length = maxPromptLength
  return Object.keys(limits).length > 0 ? limits : null
}

/**
 * Transform model to form default values
 */
export function transformModelToFormDefaults(model: Model): ModelFormValues {
  const limits = model.video_limits ?? undefined
  return {
    id: model.id,
    model_name: model.model_name,
    description: model.description || '',
    icon: model.icon || '',
    tags: parseTagsFromUtils(model.tags),
    vendor_id: model.vendor_id ?? 0,
    endpoints: model.endpoints || '',
    name_rule: model.name_rule || 0,
    status: model.status === 1,
    sync_official: model.sync_official === 1,
    enable_groups: model.enable_groups || [],
    quota_types: model.quota_types || [],
    video_max_reference_images: intToInput(limits?.max_reference_images),
    video_max_reference_videos: intToInput(limits?.max_reference_videos),
    video_max_reference_audios: intToInput(limits?.max_reference_audios),
    video_min_seconds: intToInput(limits?.min_seconds),
    video_max_seconds: intToInput(limits?.max_seconds),
    video_max_prompt_length: intToInput(limits?.max_prompt_length),
  }
}

/**
 * Transform form data to model create/update payload
 */
export function transformFormDataToModelPayload(
  formData: ModelFormValues
): Partial<Model> {
  return {
    id: formData.id,
    model_name: formData.model_name,
    description: formData.description || '',
    icon: formData.icon || '',
    tags: formatTagsArray(formData.tags),
    vendor_id: formData.vendor_id,
    endpoints: formData.endpoints || '',
    video_limits: buildVideoLimitsPayload(formData),
    name_rule: formData.name_rule,
    status: formData.status ? 1 : 0,
    sync_official: formData.sync_official ? 1 : 0,
    enable_groups: formData.enable_groups,
    quota_types: formData.quota_types,
  }
}

// ============================================================================
// Parsing and Formatting Helpers
// ============================================================================

/**
 * Format tags array to string
 */
export function formatTagsArray(tags: string[]): string {
  return tags.filter(Boolean).join(',')
}

/**
 * Validate JSON string
 */
export function validateJSON(value: string): boolean {
  if (!value || value.trim() === '') return true

  try {
    JSON.parse(value)
    return true
  } catch {
    return false
  }
}

/**
 * Validate endpoints JSON
 */
export function validateEndpoints(endpoints: string): boolean {
  return validateJSON(endpoints)
}
