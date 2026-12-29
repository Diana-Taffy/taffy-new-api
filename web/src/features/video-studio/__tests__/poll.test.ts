import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

/* The poller talks to the platform through status.ts; the test owns that
   dependency so a round can be answered by hand. */
const statuses = vi.fn()

vi.mock('../generation/status', () => ({
  getGenerationStatuses: (data: unknown) => statuses(data),
}))

describe('watchRequest', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    statuses.mockReset()
  })

  afterEach(async () => {
    const { stopWatching } = await import('../generation/poll')
    stopWatching()
    vi.useRealTimers()
  })

  it('keeps a long render alive well past ten minutes', async () => {
    const { POLL_DEADLINE_MS, POLL_INTERVAL_MS, watchRequest } = await import(
      '../generation/poll'
    )
    expect(POLL_DEADLINE_MS).toBe(45 * 60_000)
    expect(POLL_DEADLINE_MS).toBeGreaterThan(10 * 60_000)

    statuses.mockResolvedValue([
      { requestId: 'req_1', status: { status: 'running' } },
    ])
    const watch = watchRequest('req_1')

    /* Twenty minutes of polling: past the old limit, inside the new one. */
    await vi.advanceTimersByTimeAsync(20 * 60_000)
    expect(statuses).toHaveBeenCalled()

    statuses.mockResolvedValue([
      { requestId: 'req_1', status: { status: 'completed' } },
    ])
    await vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS)
    await expect(watch).resolves.toMatchObject({ status: 'completed' })
  })

  it('gives up only after the window it was handed', async () => {
    const { watchRequest } = await import('../generation/poll')
    statuses.mockResolvedValue([
      { requestId: 'req_2', status: { status: 'running' } },
    ])

    const watch = watchRequest('req_2', { deadline: Date.now() + 1000 })
    const settled = expect(watch).rejects.toThrow(/timed out/)
    await vi.advanceTimersByTimeAsync(5000)
    await settled
  })
})
