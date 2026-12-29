import { useAuthStore } from '@/stores/auth-store'

import { submitVideo } from '../api'
import { promptForUpstream } from '../ohf/composer'
import type { Role } from '../references'
import { getModel } from './catalog'
import type { GenerationPlane, MediaRole } from './catalog/types'

const ROLE_MAP: Record<MediaRole, Role> = {
  start: 'first',
  end: 'last',
  reference: 'image',
  video: 'video',
  audio: 'audio',
}

export async function hasPlatformCredentials(): Promise<boolean> {
  return true
}

/** The asset store keeps a file for five hours; the provider deletes it just as
    promptly. A link that outlived that window still sits on the plane if it was
    pasted by hand, and the request then fails upstream with a bare 500 — the
    person sees "Internal Server Error" for something that is only an expired
    image. Probe the images first and say what is actually wrong.

    The probe sends no Referer on purpose: the upstream fetches these URLs
    itself, so an image that only loads because the browser vouches for it —
    a hot-link-protected host — is exactly the one that fails the request. */
async function assertAssetsLive(urls: string[]): Promise<void> {
  const images = urls.filter((url) => /\.(png|jpe?g|webp|gif|bmp)(\?|$)/i.test(url));
  if (images.length === 0) return;
  const results = await Promise.all(
    images.map(
      (url) =>
        new Promise<boolean>((resolve) => {
          const probe = new Image();
          probe.referrerPolicy = "no-referrer";
          const timer = setTimeout(() => resolve(false), 8000);
          const settle = (alive: boolean) => {
            clearTimeout(timer);
            resolve(alive);
          };
          probe.addEventListener("load", () => settle(true), { once: true });
          probe.addEventListener("error", () => settle(false), { once: true });
          probe.src = url;
        })
    )
  );
  const dead = images.filter((_, index) => !results[index]);
  if (dead.length > 0) {
    const sample = dead[0] ?? "";
    throw new Error(
      `有 ${dead.length} 张参考图取不到（已过期，或外链不允许被第三方抓取）：${sample}。请重新上传到素材库后再生成。`
    );
  }
}

export async function submitGeneration(
  plane: GenerationPlane
): Promise<{ requestId: string }> {
  const account = useAuthStore.getState().auth.user?.id
  if (!account) throw new Error('Session expired!')
  const entry = getModel(plane.model)
  if (!entry.id) throw new Error('先选择模型再生成。')
  if (!plane.prompt.text.trim()) throw new Error('先写点提示词。')

  const assets: { role: Role; url: string }[] = []
  for (const role of Object.keys(plane.media) as MediaRole[]) {
    for (const item of plane.media[role] ?? []) {
      assets.push({ role: ROLE_MAP[role], url: item.url })
    }
  }

  await assertAssetsLive(assets.map((asset) => asset.url))
  const requestId = await submitVideo({
    account,
    selected: { group: entry.group ?? '', model: entry.id },
    prompt: promptForUpstream(plane.prompt.text),
    assets,
    seconds: String(plane.settings.duration ?? ''),
    ratio: String(plane.settings.aspectRatio ?? ''),
    resolution: String(plane.settings.resolution ?? ''),
    audio: plane.settings.generateAudio === true,
    signal: new AbortController().signal,
  })
  return { requestId }
}
