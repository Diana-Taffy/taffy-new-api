export type Surface = 'image' | 'video'
export type MediaRole = 'start' | 'end' | 'reference' | 'video' | 'audio'

export type MediaItem = {
  id: string
  url: string
  role: MediaRole
  /** Upload time (ms), used to drop items past the five-hour TTL. */
  createdAt?: number
  /** The file's own name, or the tail of a pasted link's path. The mention
      panel shows it beside the slot number so a person who names their
      references can tell them apart without decoding 参考图1/参考图2. */
  name?: string
}

export type SettingField =
  | { type: 'enum'; values: readonly string[]; default: string }
  | { type: 'range'; min: number; max: number; default: number; step?: number }
  | { type: 'boolean'; default: boolean }

export type PlatformPaths = {
  text?: string
  image?: string
  firstLast?: string
  reference?: string
}

export type ModelEntry = {
  id: string
  surface: Surface
  label: string
  roles: Partial<Record<MediaRole, number>>
  settings: Record<string, SettingField>
  /** Submit paths when the shared mapper is enough. */
  paths?: PlatformPaths
  /** The New API group this model was listed under. */
  group?: string
  /** Price of one billing unit, so the picker can rank models by cost instead
      of making the visitor buy one to find out. */
  price?: number
  priceUnit?: 'second' | 'request'
}

export type GenerationPlane = {
  model: string
  prompt: { text: string }
  media: Partial<Record<MediaRole, MediaItem[]>>
  settings: Record<string, unknown>
}
