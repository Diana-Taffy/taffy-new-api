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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, test, vi } from 'vitest'

import { UserQuotaDialog } from '@/features/users/components/user-quota-dialog'

import { RechargeRecordsCard } from '../components/recharge-records-card'

const mocks = vi.hoisted(() => ({
  getUserWalletRecords: vi.fn(),
  adjustUserQuota: vi.fn(),
}))

vi.mock('../api', () => ({
  getUserWalletRecords: mocks.getUserWalletRecords,
}))

vi.mock('@/features/users/api', () => ({
  adjustUserQuota: mocks.adjustUserQuota,
}))

beforeEach(() => {
  mocks.getUserWalletRecords.mockReset()
  mocks.adjustUserQuota.mockReset()
})

describe('RechargeRecordsCard', () => {
  test('renders online, redemption, and admin top-up records with admin remark', async () => {
    mocks.getUserWalletRecords.mockResolvedValue({
      success: true,
      data: {
        items: [
          {
            id: 'topup-101',
            source: 'online',
            action: 'topup',
            quota_delta: 100000000,
            trade_no: 'PAY-57591234',
            payment_method: 'alipay',
            created_at: 1766472851,
          },
          {
            id: 'log-42',
            source: 'admin',
            action: 'add',
            quota_delta: 19175000,
            remark: 'GPT-福利全模型不降智(高缓)降智补偿',
            created_at: 1766028283,
          },
          {
            id: 'log-30',
            source: 'redemption',
            action: 'topup',
            quota_delta: 50000000,
            trade_no: '#5513',
            created_at: 1766000000,
          },
        ],
        total: 3,
        page: 1,
        page_size: 10,
      },
    })

    render(<RechargeRecordsCard />)

    await waitFor(() => {
      expect(screen.getByText('Balance Top-up (Online)')).toBeInTheDocument()
      expect(screen.getByText('Balance Top-up (Admin)')).toBeInTheDocument()
      expect(
        screen.getByText('Balance Top-up (Redemption)')
      ).toBeInTheDocument()
    })

    expect(screen.getByText('PAY-57591234')).toBeInTheDocument()
    expect(
      screen.getByText('GPT-福利全模型不降智(高缓)降智补偿')
    ).toBeInTheDocument()

    await userEvent.click(
      screen.getByRole('button', { name: 'Admin adjustment' })
    )
    await waitFor(() => {
      expect(mocks.getUserWalletRecords).toHaveBeenLastCalledWith({
        page: 1,
        pageSize: 10,
        source: 'admin',
      })
    })
  })

  test('clicking the active tab on page 1 does not deadlock loading state', async () => {
    mocks.getUserWalletRecords.mockResolvedValue({
      success: true,
      data: {
        items: [
          {
            id: 'topup-201',
            source: 'online',
            action: 'topup',
            quota_delta: 50000000,
            trade_no: 'PAY-201',
            created_at: 1766472851,
          },
        ],
        total: 1,
        page: 1,
        page_size: 10,
      },
    })

    render(<RechargeRecordsCard />)
    await waitFor(() => {
      expect(screen.getByText('PAY-201')).toBeInTheDocument()
    })

    await userEvent.click(screen.getByRole('button', { name: 'All' }))
    expect(screen.getByText('PAY-201')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeEnabled()
  })
})

describe('UserQuotaDialog recharge remark', () => {
  test('submits trimmed remark along with quota adjustment', async () => {
    mocks.adjustUserQuota.mockResolvedValue({ success: true })
    const onOpenChange = vi.fn()
    const onSuccess = vi.fn()

    render(
      <UserQuotaDialog
        open
        onOpenChange={onOpenChange}
        userId={88}
        currentQuota={500000}
        onSuccess={onSuccess}
      />
    )

    const amountInput = screen.getByRole('spinbutton')
    await userEvent.type(amountInput, '38.35')

    const remarkInput = screen.getByLabelText(
      'Recharge Remark (Optional, visible to user)'
    )
    await userEvent.type(remarkInput, '  模型降智补偿  ')

    await userEvent.click(screen.getByRole('button', { name: 'Confirm' }))

    await waitFor(() => {
      expect(mocks.adjustUserQuota).toHaveBeenCalledWith(
        expect.objectContaining({
          id: 88,
          action: 'add_quota',
          mode: 'add',
          remark: '模型降智补偿',
        })
      )
    })
    expect(onSuccess).toHaveBeenCalled()
  })

  test('ignores duplicate Enter presses while quota submission is in flight', async () => {
    let resolveSubmit!: (val: { success: boolean }) => void
    mocks.adjustUserQuota.mockReturnValue(
      new Promise((resolve) => {
        resolveSubmit = resolve
      })
    )

    render(
      <UserQuotaDialog
        open
        onOpenChange={vi.fn()}
        userId={99}
        currentQuota={500000}
        onSuccess={vi.fn()}
      />
    )

    const amountInput = screen.getByRole('spinbutton')
    await userEvent.type(amountInput, '10{Enter}{Enter}')

    expect(mocks.adjustUserQuota).toHaveBeenCalledTimes(1)
    resolveSubmit({ success: true })
  })
})
