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
import { afterEach, describe, expect, it } from 'vitest'

import {
  CANVAS_CONFIG_STORAGE_KEY,
  SHARED_APP_STORAGE_KEYS,
  clearPlatformInjectedCanvasChannels,
} from '../canvas-app-storage'

type PersistedState = {
  state: {
    config: Record<string, unknown>
    webdav?: Record<string, unknown>
  }
  version?: number
}

/** Build the persisted payload the canvas store writes for the given channels. */
function writeCanvasState(state: PersistedState): void {
  window.localStorage.setItem(CANVAS_CONFIG_STORAGE_KEY, JSON.stringify(state))
}

function readCanvasState(): PersistedState {
  const raw = window.localStorage.getItem(CANVAS_CONFIG_STORAGE_KEY)
  if (!raw) throw new Error('canvas state was removed')
  return JSON.parse(raw) as PersistedState
}

const userChannel = {
  id: 'user-channel',
  name: 'My provider',
  baseUrl: 'https://api.example.com',
  apiKey: 'sk-user',
  apiFormat: 'openai',
  models: [{ name: 'gpt-4o-mini', capability: 'text' }],
}

const platformChannel = {
  id: 'platform-channel',
  name: 'console.example.com',
  baseUrl: 'https://console.example.com',
  apiKey: 'sk-platform',
  apiFormat: 'openai',
  platformManaged: true,
  models: [{ name: 'gpt-image-1', capability: 'image' }],
}

afterEach(() => {
  window.localStorage.clear()
})

describe('clearPlatformInjectedCanvasChannels', () => {
  it('removes the injected channel while keeping the user configuration', () => {
    writeCanvasState({
      state: {
        config: {
          channels: [userChannel, platformChannel],
          imageModel: 'platform-channel::gpt-image-1',
          textModel: 'user-channel::gpt-4o-mini',
          models: [
            'platform-channel::gpt-image-1',
            'user-channel::gpt-4o-mini',
          ],
          apiKey: 'sk-platform',
        },
      },
      version: 0,
    })

    clearPlatformInjectedCanvasChannels()

    const persisted = readCanvasState()
    const channels = persisted.state.config.channels as Array<{ id: string }>
    expect(channels.map((channel) => channel.id)).toEqual(['user-channel'])
    // A default model that pointed at the removed channel cannot be resolved any more.
    expect(persisted.state.config.imageModel).toBe('')
    expect(persisted.state.config.textModel).toBe('user-channel::gpt-4o-mini')
    expect(persisted.state.config.models).toEqual(['user-channel::gpt-4o-mini'])
    // The legacy top-level copy of the injected key must not survive either.
    expect(persisted.state.config.apiKey).toBe('')
  })

  it('drops the whole entry when only the injected channel was configured', () => {
    writeCanvasState({
      state: { config: { channels: [platformChannel] } },
      version: 0,
    })

    clearPlatformInjectedCanvasChannels()

    expect(window.localStorage.getItem(CANVAS_CONFIG_STORAGE_KEY)).toBeNull()
  })

  it('removes every per-group channel the console injected', () => {
    const textChannel = {
      id: 'platform-ChaTGPT-pro',
      name: 'ChatGPT-pro组',
      baseUrl: 'https://console.example.com',
      apiKey: 'sk-text',
      apiFormat: 'openai',
      platformManaged: true,
      purpose: 'text',
      models: [{ name: 'gpt-5.5', capability: 'text' }],
    }
    const imageChannel = {
      id: 'platform-image',
      name: '画图组',
      baseUrl: 'https://console.example.com',
      apiKey: 'sk-image',
      apiFormat: 'openai',
      platformManaged: true,
      purpose: 'image',
      models: [{ name: 'gpt-image-2', capability: 'image' }],
    }
    const videoChannel = {
      id: 'platform-video',
      name: '视频组',
      baseUrl: 'https://console.example.com',
      apiKey: 'sk-video',
      apiFormat: 'openai',
      platformManaged: true,
      purpose: 'video',
      models: [],
    }

    writeCanvasState({
      state: {
        config: {
          channels: [userChannel, textChannel, imageChannel, videoChannel],
          textModel: 'platform-ChaTGPT-pro::gpt-5.5',
          imageModel: 'platform-image::gpt-image-2',
          audioModel: 'user-channel::gpt-4o-mini-tts',
          audioVoice: 'nova',
          models: [
            'platform-ChaTGPT-pro::gpt-5.5',
            'platform-image::gpt-image-2',
            'user-channel::gpt-4o-mini-tts',
          ],
          apiKey: 'sk-text',
        },
      },
      version: 0,
    })

    clearPlatformInjectedCanvasChannels()

    const persisted = readCanvasState()
    const channels = persisted.state.config.channels as Array<{ id: string }>
    expect(channels.map((channel) => channel.id)).toEqual(['user-channel'])
    // Every default that pointed at an injected channel is cleared.
    expect(persisted.state.config.textModel).toBe('')
    expect(persisted.state.config.imageModel).toBe('')
    // The audio settings the platform never manages survive untouched.
    expect(persisted.state.config.audioModel).toBe('user-channel::gpt-4o-mini-tts')
    expect(persisted.state.config.audioVoice).toBe('nova')
    expect(persisted.state.config.models).toEqual(['user-channel::gpt-4o-mini-tts'])
    expect(persisted.state.config.apiKey).toBe('')
  })

  it('leaves a canvas configuration without injected channels untouched', () => {
    const original = JSON.stringify({
      state: { config: { channels: [userChannel] } },
      version: 0,
    })
    window.localStorage.setItem(CANVAS_CONFIG_STORAGE_KEY, original)

    clearPlatformInjectedCanvasChannels()

    expect(window.localStorage.getItem(CANVAS_CONFIG_STORAGE_KEY)).toBe(
      original
    )
  })

  it('does nothing when the canvas never stored a configuration', () => {
    expect(() => clearPlatformInjectedCanvasChannels()).not.toThrow()
    expect(window.localStorage.getItem(CANVAS_CONFIG_STORAGE_KEY)).toBeNull()
  })

  it('clears shared canvas agent and video-studio localStorage entries on sign-out', () => {
    for (const key of SHARED_APP_STORAGE_KEYS) {
      window.localStorage.setItem(key, 'sensitive-user-data')
    }

    clearPlatformInjectedCanvasChannels()

    for (const key of SHARED_APP_STORAGE_KEYS) {
      expect(window.localStorage.getItem(key)).toBeNull()
    }
  })
})
