import { parseSettings } from './parse-settings'
import type { MediaRole, ModelEntry, SettingField } from './types'

export const ASPECTS = ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'] as const

const PLACEHOLDER: ModelEntry = {
  id: '',
  surface: 'video',
  label: '未选择模型',
  roles: { start: 1 },
  settings: {},
}

/** Live binding: the UI reads `MODELS` directly, and `setCatalog` swaps the
    list once the account's models arrive from New API. */
export let MODELS: readonly ModelEntry[] = []

export function setCatalog(entries: ModelEntry[]): void {
  MODELS = entries
}

export function catalogEntries(): ModelEntry[] {
  return [...MODELS]
}

export function getModel(id: string): ModelEntry {
  return MODELS.find((entry) => entry.id === id) ?? MODELS[0] ?? PLACEHOLDER
}

function prettyLabel(id: string): string {
  const bare = id.replace(/^(?:doubao|volc|ali|minimax|kwai)[-_]/i, '')
  return bare
    .split(/[-_]+/)
    .filter(Boolean)
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(' ')
    /* Version pairs are written with a dot in every catalog this studio serves
       — "2 5" is "2.5" — while a trailing date run has no space to match on. */
    .replaceAll(/\b(\d+) (\d{1,2})\b/g, '$1.$2')
}

function aspectRatioField(): SettingField {
  return { type: 'enum', values: ASPECTS, default: '16:9' }
}

function resolutionField(
  values: readonly string[],
  fallback: string
): SettingField {
  return { type: 'enum', values, default: fallback }
}

function durationField(
  min: number,
  max: number,
  fallback: number,
  step?: number
): SettingField {
  return {
    type: 'range',
    min,
    max,
    default: fallback,
    ...(step ? { step } : {}),
  }
}

type Profile = {
  roles: Partial<Record<MediaRole, number>>
  settings: Record<string, SettingField>
}

/** Matched in order against the lower-cased model id; the first hit wins. */
function profileFor(name: string): Profile {
  if (name.includes('seedance-2') || name.includes('seedance2')) {
    const light = /fast|mini/.test(name)
    return {
      roles: { start: 1, end: 1, reference: 9, video: 3, audio: 3 },
      settings: {
        aspectRatio: aspectRatioField(),
        resolution: resolutionField(
          light ? ['480p', '720p'] : ['480p', '720p', '1080p'],
          '720p'
        ),
        duration: durationField(1, 45, 5, 1),
        generateAudio: { type: 'boolean', default: true },
      },
    }
  }
  if (name.includes('seedance-1')) {
    return {
      roles: { start: 1, end: 1 },
      settings: {
        aspectRatio: aspectRatioField(),
        resolution: resolutionField(['480p', '720p', '1080p'], '720p'),
        duration: durationField(2, 45, 5),
        ...(/1-5|1\.5/.test(name)
          ? {
              generateAudio: { type: 'boolean', default: true } as SettingField,
            }
          : {}),
      },
    }
  }
  if (
    name.includes('minimax-h3') ||
    name.includes('hailuo') ||
    name.includes('minimax')
  ) {
    return {
      roles: { start: 1, reference: 4 },
      settings: {
        aspectRatio: aspectRatioField(),
        resolution: resolutionField(['768P', '2K'], '768P'),
        duration: durationField(4, 45, 6),
      },
    }
  }
  if (
    name.includes('wan3.0-video') ||
    name.includes('wan-3') ||
    name.includes('wan3')
  ) {
    return {
      roles: { start: 1, end: 1, reference: 4, video: 3, audio: 3 },
      settings: {
        aspectRatio: aspectRatioField(),
        resolution: resolutionField(['480P', '720P', '1080P'], '720P'),
        duration: durationField(2, 45, 5),
        generateAudio: { type: 'boolean', default: true },
      },
    }
  }
  if (name.includes('wan2') || name.includes('wan-2')) {
    return {
      roles: { start: 1 },
      settings: {
        aspectRatio: aspectRatioField(),
        resolution: resolutionField(['480P', '720P', '1080P'], '720P'),
        duration: durationField(2, 45, 5),
      },
    }
  }
  if (name.includes('kling')) {
    return {
      roles: { start: 1, end: 1 },
      settings: {
        aspectRatio: {
          type: 'enum',
          values: ['16:9', '9:16', '1:1'],
          default: '16:9',
        },
        duration: durationField(5, 45, 5, 5),
      },
    }
  }
  return { roles: { start: 1 }, settings: {} }
}

export function buildModelEntry(input: {
  model: string
  group: string
  price?: number
  priceUnit?: 'second' | 'request'
}): ModelEntry {
  const id = input.model
  const profile = profileFor(id.toLowerCase())
  return {
    id,
    surface: 'video',
    label: prettyLabel(id),
    group: input.group,
    roles: profile.roles,
    settings: profile.settings,
    price: input.price,
    priceUnit: input.priceUnit,
  }
}

export { parseSettings }
export type {
  GenerationPlane,
  MediaItem,
  MediaRole,
  ModelEntry,
  PlatformPaths,
  Surface,
} from './types'
