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
import { api } from '@/lib/api'

import type {
  AdminRebate,
  AdminWithdrawal,
  AffInvitee,
  AffPayoutAccount,
  AffPayoutAccountPayload,
  AffRebate,
  AffSummary,
  AffWithdrawal,
  ApiPage,
  ApiResponse,
  CreateWithdrawalPayload,
  WithdrawalStatus,
} from './types'

// ============================================================================
// User endpoints
// ============================================================================

export async function getAffSummary(): Promise<ApiResponse<AffSummary>> {
  const res = await api.get('/api/user/aff/summary')
  return res.data
}

export async function getAffInvitees(params: {
  page: number
  pageSize: number
}): Promise<ApiResponse<ApiPage<AffInvitee>>> {
  const res = await api.get('/api/user/aff/invitees', {
    params: { page: params.page, page_size: params.pageSize },
  })
  return res.data
}

export async function getAffRebates(params: {
  page: number
  pageSize: number
  status?: string
}): Promise<ApiResponse<ApiPage<AffRebate>>> {
  const res = await api.get('/api/user/aff/rebates', {
    params: {
      page: params.page,
      page_size: params.pageSize,
      status: params.status || undefined,
    },
  })
  return res.data
}

export async function getAffWithdrawals(params: {
  page: number
  pageSize: number
}): Promise<ApiResponse<ApiPage<AffWithdrawal>>> {
  const res = await api.get('/api/user/aff/withdrawals', {
    params: { page: params.page, page_size: params.pageSize },
  })
  return res.data
}

export async function createAffWithdrawal(
  payload: CreateWithdrawalPayload
): Promise<ApiResponse<AffWithdrawal>> {
  const res = await api.post('/api/user/aff/withdrawals', payload)
  return res.data
}

export async function getAffPayoutAccount(): Promise<
  ApiResponse<AffPayoutAccount>
> {
  const res = await api.get('/api/user/aff/payout_account')
  return res.data
}

/**
 * Store the payout account. The backend only accepts the decoded payment-code
 * text and requires a one-time step-up proof issued for this exact scope, so an
 * uploaded image never leaves the browser.
 */
export async function saveAffPayoutAccount(
  payload: AffPayoutAccountPayload,
  proofToken: string
): Promise<ApiResponse<AffPayoutAccount>> {
  const res = await api.put('/api/user/aff/payout_account', payload, {
    headers: { 'X-Security-Proof': proofToken },
  })
  return res.data
}

// ============================================================================
// Admin endpoints
// ============================================================================

export async function getAdminWithdrawals(params: {
  page: number
  pageSize: number
  status?: string
  userId?: number
}): Promise<ApiResponse<ApiPage<AdminWithdrawal>>> {
  const res = await api.get('/api/aff/withdrawals', {
    params: {
      page: params.page,
      page_size: params.pageSize,
      status: params.status || undefined,
      user_id: params.userId || undefined,
    },
  })
  return res.data
}

export async function approveAdminWithdrawal(
  id: number
): Promise<ApiResponse<AdminWithdrawal>> {
  const res = await api.post(`/api/aff/withdrawals/${id}/approve`)
  return res.data
}

export async function markAdminWithdrawalPaid(
  id: number,
  remark: string
): Promise<ApiResponse<AdminWithdrawal>> {
  const res = await api.post(`/api/aff/withdrawals/${id}/paid`, {
    admin_remark: remark,
  })
  return res.data
}

/** deleteAdminWithdrawal removes a reviewed request from the review console. */
export async function deleteAdminWithdrawal(
  id: number
): Promise<ApiResponse<{ id: number }>> {
  const res = await api.delete(`/api/aff/withdrawals/${id}`)
  return res.data
}

export async function rejectAdminWithdrawal(
  id: number,
  remark: string
): Promise<ApiResponse<AdminWithdrawal>> {
  const res = await api.post(`/api/aff/withdrawals/${id}/reject`, {
    admin_remark: remark,
  })
  return res.data
}

export async function getAdminRebates(params: {
  page: number
  pageSize: number
  inviterId?: number
  inviteeId?: number
  status?: string
}): Promise<ApiResponse<ApiPage<AdminRebate>>> {
  const res = await api.get('/api/aff/rebates', {
    params: {
      page: params.page,
      page_size: params.pageSize,
      inviter_id: params.inviterId || undefined,
      invitee_id: params.inviteeId || undefined,
      status: params.status || undefined,
    },
  })
  return res.data
}

/** Withdrawal statuses accepted by the admin filter. */
export const WITHDRAWAL_STATUS_FILTERS: WithdrawalStatus[] = [
  'pending',
  'approved',
  'paid',
  'rejected',
]
