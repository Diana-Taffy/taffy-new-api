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
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import type { PlanRecord } from '@/features/subscriptions/types'
import { useAuthStore, type AuthUser } from '@/stores/auth-store'

import {
  parseConcurrencyLimitPayload,
  reportConcurrencyLimit,
  resetConcurrencyLimitThrottle,
  useConcurrencyLimitStore,
  type SelfConcurrency,
} from '../../lib/concurrency'
import {
  ConcurrencyLimitDialog,
  ConcurrencyNoticeDialog,
  ConcurrencyNoticeGate,
} from '../concurrency-limit-dialog'

// vi.mock is hoisted above the imports, so the factories may only close over
// hoisted state.
const mocks = vi.hoisted(() => ({
  navigate: vi.fn(),
  getPublicPlans: vi.fn(),
  getSelfSubscriptionFull: vi.fn(),
}))

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => mocks.navigate,
}))

vi.mock('@/features/subscriptions/api', () => ({
  getPublicPlans: mocks.getPublicPlans,
  getSelfSubscriptionFull: mocks.getSelfSubscriptionFull,
}))

const relayRefusal = {
  isAxiosError: true,
  response: {
    status: 429,
    data: {
      error: {
        message: 'Concurrency limit reached',
        type: 'new_api_error',
        code: 'concurrency_limit_exceeded',
        limit: 2,
        in_use: 2,
        expire_at: 1767225600,
      },
    },
  },
}

const dayPass: PlanRecord = {
  plan: {
    id: 3,
    title: 'Concurrency 2 - 3 days',
    subtitle: '',
    price_amount: 9.9,
    currency: 'USD',
    duration_unit: 'day',
    duration_value: 3,
    custom_seconds: 0,
    quota_reset_period: 'never',
    quota_reset_custom_seconds: 0,
    enabled: true,
    sort_order: 0,
    allow_balance_pay: true,
    allow_wallet_overflow: true,
    max_purchase_per_user: 0,
    max_concurrency: 2,
    total_amount: 0,
    upgrade_group: '破甲天卡',
    downgrade_group: '',
  },
}

const noAllowance: SelfConcurrency = {
  limit: 0,
  in_use: 0,
  expire_at: 0,
  enforced: true,
}

beforeEach(() => {
  resetConcurrencyLimitThrottle()
  mocks.navigate.mockReset()
  mocks.getPublicPlans.mockReset()
  mocks.getPublicPlans.mockResolvedValue({ success: true, data: [dayPass] })
  mocks.getSelfSubscriptionFull.mockReset()
})

afterEach(() => {
  resetConcurrencyLimitThrottle()
})

describe('concurrency limit payload', () => {
  test('reads the numbers out of an axios 429', () => {
    expect(parseConcurrencyLimitPayload(relayRefusal)).toEqual({
      limit: 2,
      in_use: 2,
      expire_at: 1767225600,
    })
  })

  test('reads the numbers out of a bare API body', () => {
    expect(parseConcurrencyLimitPayload(relayRefusal.response.data)).toEqual({
      limit: 2,
      in_use: 2,
      expire_at: 1767225600,
    })
  })

  test('ignores a failure that is not a concurrency refusal', () => {
    expect(
      parseConcurrencyLimitPayload({
        error: { code: 'insufficient_user_quota', message: 'no quota' },
      })
    ).toBeNull()
  })
})

describe('ConcurrencyLimitDialog', () => {
  test('opens with the numbers of the refusal and closes on dismiss', () => {
    reportConcurrencyLimit(relayRefusal)

    expect(useConcurrencyLimitStore.getState().open).toBe(true)
    expect(useConcurrencyLimitStore.getState().payload).toEqual({
      limit: 2,
      in_use: 2,
      expire_at: 1767225600,
    })

    render(<ConcurrencyLimitDialog />)

    expect(
      screen.getByRole('dialog', { name: 'Concurrency limit reached' })
    ).toBeInTheDocument()
    expect(
      screen.getByText(
        'Your concurrency allowance is 2, and 2 requests or tasks are running right now.'
      )
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'View my day passes' })
    ).toBeInTheDocument()
    // Add-on packs are off sale, so the dialog must not advertise one.
    expect(
      screen.queryByRole('button', {
        name: 'Buy 1 more concurrent slot (24 hours)',
      })
    ).not.toBeInTheDocument()
  })

  test('the remaining action lands on the plans of the wallet page', async () => {
    reportConcurrencyLimit(relayRefusal)
    render(<ConcurrencyLimitDialog />)

    await userEvent.click(
      screen.getByRole('button', { name: 'View my day passes' })
    )

    expect(mocks.navigate).toHaveBeenCalledWith({
      to: '/wallet',
      hash: 'wallet-subscriptions',
    })
    expect(useConcurrencyLimitStore.getState().open).toBe(false)
  })

  test('shows at most once a minute for the same burst of refusals', () => {
    reportConcurrencyLimit(relayRefusal)
    useConcurrencyLimitStore.getState().dismiss()

    reportConcurrencyLimit(relayRefusal)
    expect(useConcurrencyLimitStore.getState().open).toBe(false)

    resetConcurrencyLimitThrottle()
    reportConcurrencyLimit(relayRefusal)
    expect(useConcurrencyLimitStore.getState().open).toBe(true)
  })
})

const weekPass: PlanRecord = {
  plan: {
    id: 7,
    title: 'Concurrency 15 - 7 days',
    subtitle: 'High concurrency weekly pack',
    price_amount: 75,
    currency: 'USD',
    duration_unit: 'day',
    duration_value: 7,
    custom_seconds: 0,
    quota_reset_period: 'never',
    quota_reset_custom_seconds: 0,
    enabled: true,
    sort_order: 0,
    allow_balance_pay: true,
    allow_wallet_overflow: true,
    max_purchase_per_user: 0,
    max_concurrency: 15,
    total_amount: 0,
    upgrade_group: '破甲天卡',
    downgrade_group: '',
  },
}

const plainPlan: PlanRecord = {
  plan: {
    id: 2,
    title: 'Non-concurrency plan',
    subtitle: '',
    price_amount: 1,
    currency: 'USD',
    duration_unit: 'day',
    duration_value: 1,
    custom_seconds: 0,
    quota_reset_period: 'never',
    quota_reset_custom_seconds: 0,
    enabled: true,
    sort_order: 10,
    allow_balance_pay: true,
    allow_wallet_overflow: true,
    max_purchase_per_user: 0,
    max_concurrency: 0,
    total_amount: 0,
    upgrade_group: '',
    downgrade_group: '',
  },
}

describe('ConcurrencyNoticeDialog', () => {
  test('offers all enabled concurrency plans ordered by sort_order desc then price asc', async () => {
    const onOpenChange = vi.fn()
    mocks.getPublicPlans.mockResolvedValue({
      success: true,
      data: [weekPass, plainPlan, dayPass],
    })

    render(
      <ConcurrencyNoticeDialog
        open
        onOpenChange={onOpenChange}
        concurrency={noAllowance}
        variant='login'
      />
    )

    expect(
      screen.getByRole('dialog', {
        name: 'Day / Weekly Pass Subscription Plans',
      })
    ).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByText('Concurrency 2 - 3 days')).toBeInTheDocument()
      expect(screen.getByText('Concurrency 15 - 7 days')).toBeInTheDocument()
    })
    expect(screen.queryByText('Non-concurrency plan')).not.toBeInTheDocument()
    expect(screen.getByText('$9.90')).toBeInTheDocument()
    expect(screen.getByText('$75.00')).toBeInTheDocument()
    expect(screen.getAllByText('Upgrade Group: 破甲天卡')).toHaveLength(2)

    const subscribeButtons = screen.getAllByRole('button', {
      name: 'Subscribe Now',
    })
    expect(subscribeButtons).toHaveLength(2)

    // Same sort_order (0): cheaper plan appears before the more expensive one.
    const dayEl = screen.getByText('Concurrency 2 - 3 days')
    const weekEl = screen.getByText('Concurrency 15 - 7 days')
    expect(
      Boolean(
        dayEl.compareDocumentPosition(weekEl) &
          Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)

    await userEvent.click(subscribeButtons[1])
    expect(onOpenChange).toHaveBeenCalledWith(false)
    expect(mocks.navigate).toHaveBeenCalledWith({
      to: '/wallet',
      hash: 'wallet-subscriptions',
    })
  })

  test('respects higher sort_order ahead of lower price', async () => {
    const featuredWeekPass: PlanRecord = {
      plan: { ...weekPass.plan, sort_order: 10 },
    }
    mocks.getPublicPlans.mockResolvedValue({
      success: true,
      data: [dayPass, featuredWeekPass],
    })

    render(
      <ConcurrencyNoticeDialog
        open
        onOpenChange={() => undefined}
        concurrency={noAllowance}
        variant='login'
      />
    )

    await waitFor(() => {
      expect(screen.getByText('Concurrency 15 - 7 days')).toBeInTheDocument()
    })
    const dayEl = screen.getByText('Concurrency 2 - 3 days')
    const weekEl = screen.getByText('Concurrency 15 - 7 days')
    expect(
      Boolean(
        weekEl.compareDocumentPosition(dayEl) &
          Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
  })

  test('shows the current usage instead of the sales pitch when a pass exists', async () => {
    render(
      <ConcurrencyNoticeDialog
        open
        onOpenChange={() => undefined}
        concurrency={{ limit: 2, in_use: 1, expire_at: 1767225600, enforced: true }}
        variant='studio'
      />
    )

    expect(
      screen.getByText('Your plan allows 2 concurrent requests')
    ).toBeInTheDocument()
    expect(
      screen.getByText('Current usage: 1 / 2')
    ).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByText('View my day passes')).toBeInTheDocument()
    })
    expect(mocks.getPublicPlans).toHaveBeenCalled()
  })
})

describe('ConcurrencyNoticeGate', () => {
  const signIn = (id: number) => {
    useAuthStore.setState((state) => ({
      auth: { ...state.auth, user: { id } as unknown as AuthUser },
    }))
  }

  afterEach(() => {
    useAuthStore.setState((state) => ({
      auth: { ...state.auth, user: null },
    }))
  })

  test('does not interrupt an account that already holds a pass', async () => {
    signIn(41)
    mocks.getSelfSubscriptionFull.mockResolvedValue({
      success: true,
      data: {
        concurrency: { limit: 3, in_use: 0, expire_at: 1767225600, enforced: true },
      },
    })

    render(<ConcurrencyNoticeGate variant='login' />)

    await waitFor(() => {
      expect(mocks.getSelfSubscriptionFull).toHaveBeenCalled()
    })
    expect(
      screen.queryByRole('dialog', {
        name: 'Day / Weekly Pass Subscription Plans',
      })
    ).not.toBeInTheDocument()
  })

  test('pitches on load when the account has no pass', async () => {
    signIn(42)
    mocks.getSelfSubscriptionFull.mockResolvedValue({
      success: true,
      data: { concurrency: { limit: 0, in_use: 0, expire_at: 0, enforced: true } },
    })

    render(<ConcurrencyNoticeGate variant='login' />)

    await waitFor(() => {
      expect(
        screen.getByRole('dialog', {
        name: 'Day / Weekly Pass Subscription Plans',
      })
      ).toBeInTheDocument()
    })
    expect(screen.getByText('Concurrency 2 - 3 days')).toBeInTheDocument()
  })
})
