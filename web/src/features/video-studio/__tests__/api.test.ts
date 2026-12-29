import { describe, expect, it, vi } from 'vitest'

import { getTaskArtifacts } from '@/features/usage-logs/api'

import { fetchVideoStatus, submitVideo, uploadStudioAsset } from '../api'

const { post, get } = vi.hoisted(() => ({ post: vi.fn(), get: vi.fn() }))
vi.mock('axios', async (importOriginal) => {
  const original = await importOriginal<typeof import('axios')>()
  return {
    ...original,
    default: { ...original.default, create: () => ({ post }) },
  }
})
vi.mock('@/features/keys/api', () => ({
  createApiKey: vi.fn(),
  searchApiKeys: vi.fn(async () => ({
    success: true,
    data: {
      items: [
        { id: 5, status: 1, name: 'video-studio:视频组', group: '视频组' },
      ],
    },
  })),
  fetchTokenKey: vi.fn(async () => ({
    success: true,
    data: { key: 'test-relay-key' },
  })),
}))
vi.mock('@/features/playground/api', () => ({
  getUserGroups: vi.fn(),
  getUserModels: vi.fn(),
}))
vi.mock('@/features/pricing/api', () => ({ getPricing: vi.fn() }))
vi.mock('@/lib/api', () => ({ api: { get } }))
vi.mock('@/features/usage-logs/api', () => ({ getTaskArtifacts: vi.fn() }))
vi.mock('@/stores/auth-store', () => ({
  useAuthStore: { getState: () => ({ auth: { user: { id: 1 } } }) },
}))

describe('video studio assets', () => {
  it('posts the file to the relay and returns its url', async () => {
    post.mockResolvedValueOnce({
      data: {
        success: true,
        data: { url: 'https://example.test/reference.png' },
      },
    })

    await expect(
      uploadStudioAsset(
        new File(['media'], 'a.png', { type: 'image/png' }),
        '视频组'
      )
    ).resolves.toBe('https://example.test/reference.png')

    expect(post.mock.calls[0][0]).toBe('/v1/studio/assets')
    expect(post.mock.calls[0][1].get('file').name).toBe('a.png')
    expect(post.mock.calls[0][2].headers.Authorization).toBe(
      'Bearer test-relay-key'
    )
  })

  it('rejects a response without an https url', async () => {
    post.mockResolvedValueOnce({
      data: { success: true, data: { url: 'blob:reference' } },
    })

    await expect(
      uploadStudioAsset(new File(['media'], 'a.png'), '视频组')
    ).rejects.toThrow('参考素材上传失败')
  })
})

describe('video studio submission', () => {
  const input = {
    account: 1,
    selected: { group: '视频组', model: 'doubao-seedance-2-5-260628' },
    prompt: '场景',
    assets: [
      { role: 'image' as const, url: 'https://example.test/reference.png' },
    ],
    seconds: '8',
    ratio: '16:9',
    resolution: '720p',
    audio: false,
    signal: new AbortController().signal,
  }

  it('submits one body without re-uploading the reference', async () => {
    post.mockResolvedValueOnce({ data: { id: 'task-123' } })

    await expect(submitVideo(input)).resolves.toBe('task-123')

    expect(post.mock.calls.map(([path]) => path)).toEqual(['/v1/videos'])
    expect(post.mock.calls[0][1]).toEqual({
      model: 'doubao-seedance-2-5-260628',
      prompt: '场景',
      seconds: 8,
      metadata: {
        ratio: '16:9',
        resolution: '720p',
        generate_audio: false,
        content: [
          {
            type: 'image_url',
            role: 'reference_image',
            image_url: { url: 'https://example.test/reference.png' },
          },
        ],
      },
    })
    expect(post.mock.calls[0][2].headers.Authorization).toBe(
      'Bearer test-relay-key'
    )
  })

  it('fails when the relay returns no task id', async () => {
    post.mockResolvedValueOnce({ data: {} })
    await expect(submitVideo(input)).rejects.toThrow(
      '没有拿到视频任务 ID'
    )
  })
})

describe('video studio status', () => {
  it('returns the video url for a finished task', async () => {
    get.mockResolvedValueOnce({
      data: {
        success: true,
        data: { items: [{ status: 'SUCCESS' }], total: 1 },
      },
    })
    vi.mocked(getTaskArtifacts).mockResolvedValueOnce({
      artifacts: [
        {
          key: 'poster',
          type: 'image',
          content_url: 'https://example.test/a.png',
        },
        {
          key: 'main',
          type: 'video',
          content_url: 'https://example.test/a.mp4',
        },
      ],
    })

    await expect(fetchVideoStatus('task-1')).resolves.toEqual({
      status: 'completed',
      requestId: 'task-1',
      video: { url: 'https://example.test/a.mp4' },
    })
    expect(get.mock.calls[0][1].params).toMatchObject({
      kind: 'video',
      task_id: 'task-1',
      page_size: 1,
    })
  })

  it('reports a finished task whose artifact is gone as failed', async () => {
    get.mockResolvedValueOnce({
      data: {
        success: true,
        data: { items: [{ status: 'SUCCESS' }], total: 1 },
      },
    })
    vi.mocked(getTaskArtifacts).mockRejectedValueOnce(new Error('gone'))

    await expect(fetchVideoStatus('task-2')).resolves.toEqual({
      status: 'failed',
      requestId: 'task-2',
      error: '产物已不可用',
    })
  })

  it('reports the fail reason for a failed task', async () => {
    get.mockResolvedValueOnce({
      data: {
        success: true,
        data: {
          items: [{ status: 'FAILURE', fail_reason: 'bad input' }],
          total: 1,
        },
      },
    })

    await expect(fetchVideoStatus('task-3')).resolves.toEqual({
      status: 'failed',
      requestId: 'task-3',
      error: 'bad input',
    })
  })

  it('keeps a queued task running', async () => {
    get.mockResolvedValueOnce({
      data: {
        success: true,
        data: { items: [{ status: 'IN_PROGRESS' }], total: 1 },
      },
    })

    await expect(fetchVideoStatus('task-4')).resolves.toEqual({
      status: 'running',
      requestId: 'task-4',
    })
  })
})
