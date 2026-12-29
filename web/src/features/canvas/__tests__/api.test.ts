import { beforeEach, describe, expect, it, vi } from 'vitest'

import { ensureCanvasChannels } from '../api'

const mockGetUserGroups = vi.fn()
const mockSearchApiKeys = vi.fn()
const mockCreateApiKey = vi.fn()
const mockUpdateApiKey = vi.fn()
const mockUpdateApiKeyStatus = vi.fn()
const mockFetchTokenKey = vi.fn()
const mockFetchTokenKeysBatch = vi.fn()

vi.mock('@/lib/api', () => ({
  getUserGroups: (...args: unknown[]) => mockGetUserGroups(...args),
}))

vi.mock('@/features/keys/api', () => ({
  searchApiKeys: (...args: unknown[]) => mockSearchApiKeys(...args),
  createApiKey: (...args: unknown[]) => mockCreateApiKey(...args),
  updateApiKey: (...args: unknown[]) => mockUpdateApiKey(...args),
  updateApiKeyStatus: (...args: unknown[]) => mockUpdateApiKeyStatus(...args),
  fetchTokenKey: (...args: unknown[]) => mockFetchTokenKey(...args),
  fetchTokenKeysBatch: (...args: unknown[]) => mockFetchTokenKeysBatch(...args),
}))

describe('ensureCanvasChannels', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('auto-provisions 画图组 and 视频组 while skipping unavailable groups and using a single search + batch key fetch', async () => {
    mockGetUserGroups.mockResolvedValue({
      success: true,
      data: {
        视频组: { desc: '视频模型', ratio: 1 },
        画图组: { desc: '画图模型', ratio: 1 },
        'ChatGPT-pro组': { desc: 'GPT', ratio: 0.15 },
      },
    })
    mockSearchApiKeys.mockResolvedValue({
      success: true,
      data: { items: [], total: 0, page: 1, page_size: 50 },
    })
    mockCreateApiKey
      .mockResolvedValueOnce({
        success: true,
        data: { id: 101, name: 'canvas-video', group: '视频组', status: 1, unlimited_quota: true, expired_time: -1 },
      })
      .mockResolvedValueOnce({
        success: true,
        data: { id: 102, name: 'canvas-image', group: '画图组', status: 1, unlimited_quota: true, expired_time: -1 },
      })
    mockFetchTokenKeysBatch.mockResolvedValue({
      success: true,
      data: {
        keys: {
          101: 'sk-video-101',
          102: 'sk-image-102',
        },
      },
    })

    const result = await ensureCanvasChannels()

    expect(result.failures).toEqual([])
    expect(result.channels).toEqual([
      {
        group: '视频组',
        purpose: 'video',
        tokenName: 'canvas-video',
        tokenId: 101,
        apiKey: 'sk-video-101',
        priority: 0,
      },
      {
        group: '画图组',
        purpose: 'image',
        tokenName: 'canvas-image',
        tokenId: 102,
        apiKey: 'sk-image-102',
        priority: 0,
      },
    ])
    expect(mockSearchApiKeys).toHaveBeenCalledTimes(1)
    expect(mockCreateApiKey).toHaveBeenCalledTimes(2)
    expect(mockCreateApiKey).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({ name: 'canvas-image', group: '画图组', unlimited_quota: true, expired_time: -1 })
    )
    expect(mockFetchTokenKeysBatch).toHaveBeenCalledWith([101, 102])
    expect(mockFetchTokenKey).not.toHaveBeenCalled()
  })

  it('migrates legacy 生图组 canvas-image token to 画图组 and re-enables disabled token', async () => {
    mockGetUserGroups.mockResolvedValue({
      success: true,
      data: {
        画图组: { desc: '画图模型', ratio: 1 },
      },
    })
    mockSearchApiKeys.mockResolvedValue({
      success: true,
      data: {
        items: [
          {
            id: 205,
            name: 'canvas-image',
            group: '生图组',
            status: 2, // disabled
            unlimited_quota: false,
            expired_time: 12345,
          },
        ],
        total: 1,
        page: 1,
        page_size: 50,
      },
    })
    mockUpdateApiKey.mockResolvedValue({
      success: true,
      data: {
        id: 205,
        name: 'canvas-image',
        group: '画图组',
        status: 2,
        unlimited_quota: true,
        expired_time: -1,
      },
    })
    mockUpdateApiKeyStatus.mockResolvedValue({
      success: true,
      data: {
        id: 205,
        name: 'canvas-image',
        group: '画图组',
        status: 1,
        unlimited_quota: true,
        expired_time: -1,
      },
    })
    mockFetchTokenKeysBatch.mockResolvedValue({
      success: true,
      data: { keys: { 205: 'sk-migrated-205' } },
    })

    const result = await ensureCanvasChannels()

    expect(mockUpdateApiKey).toHaveBeenCalledWith(
      expect.objectContaining({ id: 205, name: 'canvas-image', group: '画图组', unlimited_quota: true, expired_time: -1 })
    )
    expect(mockUpdateApiKeyStatus).toHaveBeenCalledWith(205, 1)
    expect(result.channels).toHaveLength(1)
    expect(result.channels[0]).toMatchObject({
      group: '画图组',
      tokenId: 205,
      apiKey: 'sk-migrated-205',
    })
  })

  it('falls back to 生图组 alias when deployment uses 生图组 instead of 画图组', async () => {
    mockGetUserGroups.mockResolvedValue({
      success: true,
      data: {
        生图组: { desc: '生图', ratio: 1 },
      },
    })
    mockSearchApiKeys.mockResolvedValue({
      success: true,
      data: { items: [], total: 0, page: 1, page_size: 50 },
    })
    mockCreateApiKey.mockResolvedValue({
      success: true,
      data: { id: 301, name: 'canvas-image', group: '生图组', status: 1, unlimited_quota: true, expired_time: -1 },
    })
    mockFetchTokenKeysBatch.mockRejectedValue(new Error('batch unavailable'))
    mockFetchTokenKey.mockResolvedValue({
      success: true,
      data: { key: 'sk-fallback-301' },
    })

    const result = await ensureCanvasChannels()

    expect(result.channels).toEqual([
      {
        group: '生图组',
        purpose: 'image',
        tokenName: 'canvas-image',
        tokenId: 301,
        apiKey: 'sk-fallback-301',
        priority: 0,
      },
    ])
    expect(mockFetchTokenKey).toHaveBeenCalledWith(301)
  })
})
