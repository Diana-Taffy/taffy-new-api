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
import type {
  RebateStatus,
  WithdrawalMethod,
  WithdrawalStatus,
} from './types'

/** Supported withdrawal methods in display order. */
export const WITHDRAW_METHODS: WithdrawalMethod[] = [
  'balance',
  'alipay',
  'wechat',
]

/** i18n keys of the withdrawal methods. */
export const WITHDRAW_METHOD_LABELS: Record<WithdrawalMethod, string> = {
  balance: 'Site balance',
  alipay: 'Alipay',
  wechat: 'WeChat',
}

/** Withdrawal statuses accepted by the status filter. */
export const WITHDRAWAL_STATUSES: WithdrawalStatus[] = [
  'pending',
  'approved',
  'paid',
  'rejected',
]

/** i18n keys of the withdrawal statuses. */
export const WITHDRAWAL_STATUS_LABELS: Record<WithdrawalStatus, string> = {
  pending: 'Pending review',
  approved: 'Approved',
  paid: 'Paid',
  rejected: 'Rejected',
}

/** Rebate ledger statuses accepted by the status filter. */
export const REBATE_STATUSES: RebateStatus[] = [
  'frozen',
  'available',
  'reversed',
  'cancelled',
]

/** i18n keys of the rebate ledger statuses. */
export const REBATE_STATUS_LABELS: Record<RebateStatus, string> = {
  frozen: 'Frozen',
  available: 'Withdrawable',
  reversed: 'Reversed',
  cancelled: 'Cancelled',
}

/**
 * Payment-code prefixes the backend accepts. They are duplicated here only to
 * reject obviously wrong text before a round trip; the server revalidates.
 */
export const PAYOUT_PREFIXES: Record<'alipay' | 'wechat', string[]> = {
  alipay: ['https://qr.alipay.com/'],
  wechat: ['wxp://', 'https://qr.weixin.qq.com/'],
}

/** Maximum decoded payment-code length accepted by the backend. */
export const PAYOUT_CONTENT_MAX_LENGTH = 512

/** Cooling-down period of a changed payout account, in seconds. */
export const PAYOUT_COOLING_DOWN_SECONDS = 24 * 60 * 60

/** Keys the invitation page uses to invalidate its queries after a mutation. */
export const AFF_QUERY_KEYS = {
  summary: ['aff', 'summary'] as const,
  invitees: ['aff', 'invitees'] as const,
  rebates: ['aff', 'rebates'] as const,
  withdrawals: ['aff', 'withdrawals'] as const,
  payoutAccount: ['aff', 'payout-account'] as const,
  adminWithdrawals: ['aff-admin', 'withdrawals'] as const,
  adminRebates: ['aff-admin', 'rebates'] as const,
}

/**
 * Validate decoded payment-code text for one external method.
 * Returns null when the value is acceptable, otherwise an i18n key.
 */
export function validatePayoutContent(
  method: 'alipay' | 'wechat',
  content: string
): string | null {
  const value = content.trim()
  if (value.length === 0) {
    return 'Enter the payment code content'
  }
  if (value.length > PAYOUT_CONTENT_MAX_LENGTH) {
    return 'The payment code is too long'
  }
  const prefixes = PAYOUT_PREFIXES[method]
  const matches = prefixes.some(
    (prefix) => value.startsWith(prefix) && value.length > prefix.length
  )
  if (!matches) {
    return method === 'alipay'
      ? 'The Alipay payment code is invalid'
      : 'The WeChat payment code is invalid'
  }
  return null
}
