import { fetchVideoStatus } from '../api'
import type { StatusResult } from './platform'

export async function getGenerationStatuses(
  data: unknown
): Promise<StatusResult[]> {
  const payload = data as { requestIds?: unknown } | null
  const requestIds = payload?.requestIds
  if (!Array.isArray(requestIds) || requestIds.length === 0) {
    throw new Error('请求参数无效')
  }
  return Promise.all(
    requestIds.map(async (requestId): Promise<StatusResult> => {
      if (typeof requestId !== 'string' || !requestId) {
        return { requestId: String(requestId), error: 'Invalid request id' }
      }
      try {
        return { requestId, status: await fetchVideoStatus(requestId) }
      } catch (caught) {
        return {
          requestId,
          error: caught instanceof Error ? caught.message : String(caught),
        }
      }
    })
  )
}
