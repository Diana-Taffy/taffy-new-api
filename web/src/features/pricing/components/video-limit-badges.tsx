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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

import { resolveVideoLimits } from '../lib/video-limits'
import type { PricingModel } from '../types'

const PILL_TONE_CLASS = {
  supported:
    'inline-flex items-center rounded-full bg-blue-50 px-2.5 py-0.5 text-xs font-medium text-blue-700 dark:bg-blue-950/60 dark:text-blue-300',
  unsupported:
    'inline-flex items-center rounded-full bg-rose-50 px-2.5 py-0.5 text-xs font-medium text-rose-600 dark:bg-rose-950/60 dark:text-rose-300',
  neutral:
    'inline-flex items-center rounded-full border border-border bg-background px-2.5 py-0.5 text-xs font-medium text-foreground/90',
} as const

type LimitPill = {
  key: string
  label: string
  tone: 'supported' | 'unsupported' | 'neutral'
}

export function VideoLimitBadges({
  model,
  className,
}: {
  model: PricingModel
  className?: string
}) {
  const { t } = useTranslation()
  const limits = useMemo(() => resolveVideoLimits(model), [model])

  if (!limits) return null

  const pills: LimitPill[] = []

  if (limits.max_reference_images !== undefined) {
    const supported = limits.max_reference_images > 0
    pills.push({
      key: 'ref-images',
      tone: supported ? 'supported' : 'unsupported',
      label: supported
        ? `${t('Ref images')}: ≤${limits.max_reference_images}`
        : `${t('Ref images')}: ${t('Not supported')}`,
    })
  }

  if (limits.max_reference_videos !== undefined) {
    const supported = limits.max_reference_videos > 0
    pills.push({
      key: 'ref-videos',
      tone: supported ? 'supported' : 'unsupported',
      label: supported
        ? `${t('Ref videos')}: ≤${limits.max_reference_videos}`
        : `${t('Ref videos')}: ${t('Not supported')}`,
    })
  }

  if (limits.max_reference_audios !== undefined) {
    const supported = limits.max_reference_audios > 0
    pills.push({
      key: 'ref-audios',
      tone: supported ? 'supported' : 'unsupported',
      label: supported
        ? `${t('Ref audios')}: ≤${limits.max_reference_audios}`
        : `${t('Ref audios')}: ${t('Not supported')}`,
    })
  }

  if (limits.min_seconds !== undefined || limits.max_seconds !== undefined) {
    let durationText: string
    if (
      limits.min_seconds !== undefined &&
      limits.max_seconds !== undefined
    ) {
      durationText =
        limits.min_seconds === limits.max_seconds
          ? `${limits.max_seconds} ${t('seconds')}`
          : `${limits.min_seconds}–${limits.max_seconds} ${t('seconds')}`
    } else if (limits.max_seconds !== undefined) {
      durationText = `≤${limits.max_seconds} ${t('seconds')}`
    } else {
      durationText = `≥${limits.min_seconds} ${t('seconds')}`
    }
    pills.push({
      key: 'duration',
      tone: 'neutral',
      label: `${t('Generation duration')}: ${durationText}`,
    })
  }

  if (limits.max_prompt_length !== undefined) {
    pills.push({
      key: 'prompt',
      tone: 'neutral',
      label: `${t('Prompt limit')}: ≤${limits.max_prompt_length.toLocaleString()} ${t('chars')}`,
    })
  }

  if (pills.length === 0) return null

  return (
    <div
      role='group'
      aria-label={t('Video Parameter Limits')}
      className={cn('flex flex-wrap items-center gap-1.5', className)}
    >
      {pills.map((pill) => (
        <span key={pill.key} className={PILL_TONE_CLASS[pill.tone]}>
          {pill.label}
        </span>
      ))}
    </div>
  )
}
