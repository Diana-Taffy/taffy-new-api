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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'

import type { AffPayoutAccount, AffSummary } from '../../types'
import { WithdrawDialog } from '../withdraw-dialog'

const summary: AffSummary = {
  aff_code: 'abcd',
  invite_path: '/register?aff=abcd',
  rebate_enabled: true,
  rebate_ratio: 5,
  freeze_days: 0,
  invited_count: 1,
  rebate_invitee_count: 1,
  frozen_quota: 0,
  available_quota: 10000,
  withdrawing_quota: 0,
  total_rebate_quota: 10000,
  min_withdraw_quota: 1000,
  withdraw_methods: ['balance', 'alipay', 'wechat'],
  require_paid_invitee: false,
  payout_cooling_hours: 24,
}

const payoutAccount: AffPayoutAccount = {
  alipay_qr_content: 'https://qr.alipay.com/abc123',
  alipay_name: 'Zhang San',
  wechat_qr_content: '',
  wechat_name: '',
  updated_at: 1_700_000_000,
  cooling_down_seconds: 3600,
}

function renderDialog() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={queryClient}>
      <WithdrawDialog
        open
        onOpenChange={() => undefined}
        summary={summary}
        payoutAccount={payoutAccount}
        onManagePayoutAccount={() => undefined}
        onSubmitted={() => undefined}
      />
    </QueryClientProvider>
  )
}

describe('WithdrawDialog cooling-down guard', () => {
  it('blocks Alipay submission while the payout account is cooling down', async () => {
    const user = userEvent.setup()
    renderDialog()

    await user.click(screen.getByRole('radio', { name: /Alipay/i }))

    expect(screen.getByRole('status')).toHaveTextContent(
      'The payout account was changed recently'
    )
    expect(screen.getByRole('button', { name: 'Submit request' })).toBeDisabled()
  })

  it('keeps the site balance method available during the cooling-down period', async () => {
    const user = userEvent.setup()
    renderDialog()

    await user.click(screen.getByRole('radio', { name: /Alipay/i }))
    await user.click(screen.getByRole('radio', { name: /Site balance/i }))

    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Submit request' })
    ).toBeEnabled()
  })
})
