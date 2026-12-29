import { create } from 'zustand'
import { persist } from 'zustand/middleware'

import type { MediaItem } from '../catalog/types'
import { browserStorage } from './browser-storage'

const MEDIA_TTL_MS = 5 * 60 * 60 * 1000

/** An attachment is worth keeping only while the provider still holds the file:
    a blob URL dies with its tab, and an upload is deleted after five hours. An
    item with no timestamp cannot be aged, so it counts as gone. */
function alive(item: MediaItem): boolean {
  if (item.url.startsWith('blob:')) return false
  if (item.createdAt === undefined) return false
  return Date.now() - item.createdAt < MEDIA_TTL_MS
}

type MediaState = {
  items: MediaItem[]
  add: (item: MediaItem) => void
  remove: (id: string) => void
}

function createMediaStore(name: string) {
  return create<MediaState>()(
    persist(
      (set) => ({
        items: [],
        add: (item) => set((state) => ({ items: [...state.items, item] })),
        remove: (id) =>
          set((state) => ({
            items: state.items.filter((item) => item.id !== id),
          })),
      }),
      {
        name,
        storage: browserStorage(),
        partialize: (state) => ({
          items: state.items.filter(alive),
        }),
        /* An item with no arrival time cannot be aged out, and before this was
           written every pasted link arrived without one — those links outlived
           the provider's five hours and stayed on the plane as dead URLs. They
           are dropped on the way in; only the current session could have made
           them, and the current session now stamps every item it adds. */
        merge: (persisted, current) => {
          const stored = (persisted as { items?: MediaItem[] } | undefined)?.items ?? [];
          return { ...current, items: stored.filter(alive) };
        },
      }
    )
  )
}

export const useImageMedia = createMediaStore('video-studio.imageMedia.v1')
export const useVideoMedia = createMediaStore('video-studio.videoMedia.v1')
