import { buildVideoBody, type Role } from '../references'
import { getModel } from './catalog'
import type { GenerationPlane, MediaRole } from './catalog/types'

const ROLE_MAP: Record<MediaRole, Role> = {
  start: 'first',
  end: 'last',
  reference: 'image',
  video: 'video',
  audio: 'audio',
}

export function toVideoRequest(plane: GenerationPlane): {
  model: string
  body: Record<string, unknown>
} {
  const entry = getModel(plane.model)
  const assets: { role: Role; url: string }[] = []
  for (const role of Object.keys(plane.media) as MediaRole[]) {
    for (const item of plane.media[role] ?? []) {
      assets.push({ role: ROLE_MAP[role], url: item.url })
    }
  }
  const body = buildVideoBody({
    model: entry.id,
    prompt: plane.prompt.text,
    seconds: String(plane.settings.duration ?? ''),
    ratio: String(plane.settings.aspectRatio ?? ''),
    resolution: String(plane.settings.resolution ?? ''),
    audio: plane.settings.generateAudio === true,
    assets,
  })
  return { model: entry.id, body }
}
