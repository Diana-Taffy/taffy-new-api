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

/** Standard console response envelope. */
export interface ApiResponse<T = unknown> {
  success: boolean
  message?: string
  message_key?: string
  data?: T
}

/** Pagination envelope returned by the invitation endpoints. */
export interface ApiPage<T> {
  page: number
  page_size: number
  total: number
  items: T[]
}

export type WithdrawalMethod = 'balance' | 'alipay' | 'wechat'

export type RebateStatus = 'frozen' | 'available' | 'reversed' | 'cancelled'

export type WithdrawalStatus = 'pending' | 'approved' | 'paid' | 'rejected'

/** GET /api/user/aff/summary */
export interface AffSummary {
  aff_code: string
  invite_path: string
  rebate_enabled: boolean
  rebate_ratio: number
  freeze_days: number
  invited_count: number
  rebate_invitee_count: number
  frozen_quota: number
  /** Already net of withdrawals in flight; never subtract again. */
  available_quota: number
  withdrawing_quota: number
  total_rebate_quota: number
  min_withdraw_quota: number
  withdraw_methods: string[]
  require_paid_invitee: boolean
  /** Hours a freshly changed payout account stays locked; 0 disables it. */
  payout_cooling_hours: number
}

/** One row of GET /api/user/aff/invitees */
export interface AffInvitee {
  invitee_id: number
  username: string
  created_at: number
  rebate_quota: number
  frozen_quota: number
}

/** One row of GET /api/user/aff/rebates */
export interface AffRebate {
  id: number
  invitee_id: number
  invitee: string
  consume_quota: number
  ratio: number
  rebate_quota: number
  reversed_quota: number
  status: RebateStatus
  available_at: number
  created_at: number
}

/** One row of GET /api/user/aff/withdrawals */
export interface AffWithdrawal {
  id: number
  quota: number
  amount_snapshot: number
  method: WithdrawalMethod
  status: WithdrawalStatus
  admin_remark: string
  created_at: number
  reviewed_at: number
  paid_at: number
}

/** GET /api/user/aff/payout_account */
export interface AffPayoutAccount {
  alipay_qr_content: string
  alipay_name: string
  wechat_qr_content: string
  wechat_name: string
  updated_at: number
  cooling_down_seconds: number
}

export interface AffPayoutAccountPayload {
  alipay_qr_content: string
  alipay_name: string
  wechat_qr_content: string
  wechat_name: string
}

export interface CreateWithdrawalPayload {
  method: WithdrawalMethod
  quota: number
}

/** One row of GET /api/aff/withdrawals (admin review list). */
export interface AdminWithdrawal extends AffWithdrawal {
  user_id: number
  username: string
  payout_snapshot: string
  admin_id: number
}

/** One row of GET /api/aff/rebates (admin ledger). */
export interface AdminRebate extends AffRebate {
  inviter_id: number
  inviter_name: string
  invitee_name: string
}
