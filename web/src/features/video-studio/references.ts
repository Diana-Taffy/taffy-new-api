export const roles = ['first', 'last', 'image', 'video', 'audio'] as const
export type Role = (typeof roles)[number]
export type Reference = { id: string; label: string; role: Role; file: File }

export const roleNames = {
  first: 'First frame',
  last: 'Last frame',
  image: 'Reference image',
  video: 'Reference video',
  audio: 'Reference audio',
} as const
const names = {
  first: '首帧',
  last: '尾帧',
  image: '图片',
  video: '视频',
  audio: '音频',
}
export const fileTypes: Record<Role, string> = {
  first: 'image/png,image/jpeg,image/webp,image/gif',
  last: 'image/png,image/jpeg,image/webp,image/gif',
  image: 'image/png,image/jpeg,image/webp,image/gif',
  video: 'video/mp4,video/quicktime,video/webm',
  audio: 'audio/mpeg,audio/wav,audio/x-wav,audio/mp4,audio/x-m4a',
}

export function modelOptions(model: string) {
  const name = model.toLowerCase()
  if (/^(doubao-)?seedance-2/.test(name)) {
    return {
      family: 'seedance',
      roles,
      ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'],
      resolutions: /fast|mini/.test(name)
        ? ['480p', '720p']
        : ['480p', '720p', '1080p'],
      min: 1,
      max: 30,
      audio: true,
    }
  }
  if (name === 'minimax-h3') {
    return {
      family: 'h3',
      roles,
      ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'],
      resolutions: ['768P', '2K'],
      min: 4,
      max: 15,
      audio: false,
    }
  }
  if (/^wan3\.0-video(?:-prime)?$/.test(name)) {
    return {
      family: 'wan',
      roles,
      ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'],
      resolutions: ['480P', '720P', '1080P'],
      min: 2,
      max: 30,
      audio: true,
    }
  }
  if (/^(doubao-)?seedance-1/.test(name)) {
    return {
      family: 'seedance',
      roles: ['first', 'last'] as readonly Role[],
      ratios: ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'],
      resolutions: ['480p', '720p', '1080p'],
      min: 2,
      max: 12,
      audio: /1-5|1\.5/.test(name),
    }
  }
  return {
    family: 'generic',
    roles: [] as readonly Role[],
    ratios: [],
    resolutions: [],
    min: 0,
    max: 0,
    audio: false,
  }
}

const mentionPattern =
  /(?<![\w@＠])[@＠](首帧|尾帧|图片|视频|音频|FirstFrame|LastFrame|Image|Video|Audio)([1-9]\d*)(?!\w)/gi
const tokens = ['FirstFrame', 'LastFrame', 'Image', 'Video', 'Audio']
function key(name: string, number: string) {
  const role = roles.find(
    (value, index) =>
      name === names[value] ||
      name.toLowerCase() === tokens[index].toLowerCase()
  )
  return `${role}:${number}`
}

export function newReference(file: File, role: Role, next: number): Reference {
  return {
    id: crypto.randomUUID(),
    label: `@${names[role]}${next}`,
    role,
    file,
  }
}

export function preparePrompt(prompt: string, references: Reference[]) {
  const bindings = new Map<string, string>()
  const counts: Record<Role, number> = {
    first: 0,
    last: 0,
    image: 0,
    video: 0,
    audio: 0,
  }
  for (const reference of references) {
    const source = [...reference.label.matchAll(mentionPattern)][0]
    if (!source) continue
    const role = reference.role
    counts[role]++
    const target =
      role === 'first' || role === 'last'
        ? names[role]
        : `@${names[role]}${counts[role]}`
    bindings.set(key(source[1], source[2]), target)
  }
  const missing = new Set<string>()
  const text = prompt.replace(
    mentionPattern,
    (label: string, name: string, number: string) => {
      const target = bindings.get(key(name, number))
      if (!target) missing.add(label)
      return target ?? label
    }
  )
  return { text: text.trim(), missing: [...missing] }
}

export function buildVideoBody(params: {
  model: string
  prompt: string
  seconds: string
  ratio: string
  resolution: string
  audio: boolean
  assets: { role: Role; url: string }[]
}) {
  const options = modelOptions(params.model)
  const seconds = Number(params.seconds)
  const roleByName = {
    first: 'first_frame',
    last: 'last_frame',
    image: 'reference_image',
    video: 'reference_video',
    audio: 'reference_audio',
  }
  const body: Record<string, unknown> = {
    model: params.model,
    prompt: params.prompt,
  }
  if (
    options.max &&
    Number.isInteger(seconds) &&
    seconds >= options.min &&
    seconds <= options.max
  ) {
    body.seconds = seconds
  }
  const ratio = options.ratios.includes(params.ratio) ? params.ratio : undefined
  const resolution = options.resolutions.includes(params.resolution)
    ? params.resolution
    : undefined
  if (options.family === 'wan') {
    if (params.assets.length) {
      body.media = params.assets.map(({ role, url }) => ({
        type: roleByName[role],
        url,
      }))
    }
    if (ratio) body.ratio = ratio
    if (resolution) body.resolution = resolution
    body.audio = params.audio
  } else if (options.family === 'seedance' || options.family === 'h3') {
    body.metadata = {
      ...(ratio ? { ratio } : {}),
      ...(resolution ? { resolution } : {}),
      ...(options.audio ? { generate_audio: params.audio } : {}),
      ...(params.assets.length
        ? {
            content: params.assets.map(({ role, url }) => {
              const mediaTypes = {
                first: 'image_url',
                last: 'image_url',
                image: 'image_url',
                video: 'video_url',
                audio: 'audio_url',
              }
              const type = mediaTypes[role]
              return { type, role: roleByName[role], [type]: { url } }
            }),
          }
        : {}),
    }
  }
  return body
}
