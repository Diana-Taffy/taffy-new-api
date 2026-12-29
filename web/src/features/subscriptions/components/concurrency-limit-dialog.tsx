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
import { useNavigate } from '@tanstack/react-router'
import { Crown, Gauge, Layers, Timer, Users } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Separator } from '@/components/ui/separator'
import { formatDuration } from '@/features/subscriptions/lib'
import type { PlanRecord } from '@/features/subscriptions/types'
import { formatTimestamp } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

import { getPublicPlans, getSelfSubscriptionFull } from '../api'
import {
  EMPTY_SELF_CONCURRENCY,
  readSelfConcurrency,
  useConcurrencyLimitStore,
  type SelfConcurrency,
  videoStudioConcurrencyNoticeKey,
} from '../lib/concurrency'

/** Where the plans of the wallet page live, so both buttons land on the card. */
const WALLET_SUBSCRIPTIONS_HASH = 'wallet-subscriptions'

function useGoToSubscriptions() {
  const navigate = useNavigate()
  return useCallback(() => {
    void navigate({ to: '/wallet', hash: WALLET_SUBSCRIPTIONS_HASH })
  }, [navigate])
}

/**
 * The dialog a refused request opens. It is mounted once per layout, outside
 * every page, because a 429 can come from a background task poll as well.
 */
export function ConcurrencyLimitDialog() {
  const { t } = useTranslation()
  const open = useConcurrencyLimitStore((state) => state.open)
  const payload = useConcurrencyLimitStore((state) => state.payload)
  const dismiss = useConcurrencyLimitStore((state) => state.dismiss)
  const goToSubscriptions = useGoToSubscriptions()

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) dismiss()
      }}
      title={
        <>
          <Gauge className='h-5 w-5' />
          {t('Concurrency limit reached')}
        </>
      }
      contentClassName='max-sm:w-[calc(100vw-1.5rem)] sm:max-w-md'
      titleClassName='flex items-center gap-2'
      contentHeight='auto'
      bodyClassName='space-y-3'
      footer={
        // Add-on packs are not on sale right now, so the only honest action is
        // "look at what you already have" — the plans grid is one click away.
        <Button
          variant='outline'
          onClick={() => {
            dismiss()
            goToSubscriptions()
          }}
        >
          {t('View my day passes')}
        </Button>
      }
    >
      <p className='text-sm'>
        {t(
          'Your concurrency allowance is {{limit}}, and {{in_use}} requests or tasks are running right now.',
          {
            limit: payload?.limit ?? 0,
            in_use: payload?.in_use ?? 0,
          }
        )}
      </p>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Wait for a running request or task to finish, or buy an add-on pack.'
        )}
      </p>
      {payload && payload.expire_at > 0 && (
        <p className='text-muted-foreground flex items-center gap-1.5 text-xs'>
          <Timer className='h-3.5 w-3.5' />
          {t('Concurrency allowance expires on {{date}}', {
            date: formatTimestamp(payload.expire_at),
          })}
        </p>
      )}
    </Dialog>
  )
}

/** All enabled plans that grant concurrency slots, ordered by priority desc then price asc. */
function listConcurrencyPlans(plans: PlanRecord[]): PlanRecord[] {
  return plans
    .filter((record) => Number(record?.plan?.max_concurrency || 0) >= 1)
    .sort((a, b) => {
      const sortA = Number(a.plan.sort_order || 0)
      const sortB = Number(b.plan.sort_order || 0)
      if (sortA !== sortB) return sortB - sortA
      const priceA = Number(a.plan.price_amount || 0)
      const priceB = Number(b.plan.price_amount || 0)
      if (priceA !== priceB) return priceA - priceB
      return a.plan.id - b.plan.id
    })
}

function currencySymbol(currency?: string): string {
  return (currency || '').toUpperCase() === 'CNY' ? '¥' : '$'
}

/** One plan rendered as the minimum a buyer needs to decide. */
function PlanSpecCard({
  plan,
  onSubscribe,
}: {
  plan: PlanRecord
  onSubscribe: () => void
}) {
  const { t } = useTranslation()
  const concurrency = Number(plan.plan.max_concurrency || 0)
  const rawPrice = Number(plan.plan.price_amount ?? 0)
  const price = Number.isFinite(rawPrice) ? rawPrice.toFixed(2) : '0.00'
  const symbol = currencySymbol(plan.plan.currency)

  return (
    <div className='flex h-full flex-col justify-between gap-3 rounded-lg border p-3.5'>
      <div className='space-y-2.5'>
        <div className='space-y-1'>
          <div className='flex items-baseline justify-between gap-2'>
            <p className='min-w-0 break-words text-sm leading-snug font-medium'>
              {plan.plan.title}
            </p>
            <span className='text-primary shrink-0 text-lg font-bold'>
              {symbol}
              {price}
            </span>
          </div>
          {plan.plan.subtitle && (
            <p className='text-muted-foreground break-words text-xs leading-relaxed'>
              {plan.plan.subtitle}
            </p>
          )}
        </div>
        <Separator />
        <div className='text-muted-foreground grid gap-1.5 text-xs'>
          <span className='flex items-center gap-1.5'>
            <Layers className='h-3.5 w-3.5 shrink-0' />
            {t('{{n}} concurrent', { n: concurrency })}
          </span>
          <span className='flex items-center gap-1.5'>
            <Timer className='h-3.5 w-3.5 shrink-0' />
            {formatDuration(plan.plan, t)}
          </span>
          {plan.plan.upgrade_group && (
            <span className='flex items-center gap-1.5'>
              <Users className='h-3.5 w-3.5 shrink-0' />
              {t('Upgrade Group')}: {plan.plan.upgrade_group}
            </span>
          )}
        </div>
      </div>
      <Button variant='outline' className='w-full' onClick={onSubscribe}>
        {t('Subscribe Now')}
      </Button>
    </div>
  )
}

type ConcurrencyNoticeDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  concurrency: SelfConcurrency
  /** Studio copy explains what one slot buys; the login prompt sells one. */
  variant: 'login' | 'studio'
}

/**
 * Educational / promotional prompt shown once per account: what a concurrency
 * slot is, and — for an account without any — all active concurrency plans.
 */
export function ConcurrencyNoticeDialog({
  open,
  onOpenChange,
  concurrency,
  variant,
}: ConcurrencyNoticeDialogProps) {
  const { t } = useTranslation()
  const goToSubscriptions = useGoToSubscriptions()
  const [plans, setPlans] = useState<PlanRecord[]>([])

  useEffect(() => {
    if (!open) return
    let live = true
    getPublicPlans()
      .then((res) => {
        if (!live) return
        setPlans(res?.success ? (res.data ?? []) : [])
      })
      .catch(() => {
        if (live) setPlans([])
      })
    return () => {
      live = false
    }
  }, [open])

  const concurrencyPlans = useMemo(() => listConcurrencyPlans(plans), [plans])
  const hasAllowance = concurrency.limit > 0
  const hasMultiplePlans = !hasAllowance && concurrencyPlans.length > 1

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={
        <>
          <Crown className='h-5 w-5 text-amber-500' />
          {t('Day / Weekly Pass Subscription Plans')}
        </>
      }
      description={
        variant === 'studio'
          ? t('1 concurrent slot = 1 running task at a time')
          : t(
              'Dedicated pool with unlimited quota and high concurrency — choose a day or weekly pass'
            )
      }
      contentClassName={
        hasMultiplePlans
          ? 'max-sm:w-[calc(100vw-1.5rem)] sm:max-w-2xl'
          : 'max-sm:w-[calc(100vw-1.5rem)] sm:max-w-md'
      }
      titleClassName='flex items-center gap-2'
      contentHeight='auto'
      bodyClassName='space-y-3'
      footer={
        // The plan card carries its own "Subscribe Now"; repeating it in the
        // footer would put two identical buttons on the same dialog.
        hasAllowance ? (
          <Button
            variant='outline'
            onClick={() => {
              onOpenChange(false)
              goToSubscriptions()
            }}
          >
            {t('View my day passes')}
          </Button>
        ) : undefined
      }
    >
      {hasAllowance ? (
        <div className='text-muted-foreground space-y-1 rounded-lg border p-3 text-xs'>
          <p>
            {t('Your plan allows {{n}} concurrent requests', {
              n: concurrency.limit,
            })}
          </p>
          <p>
            {t('Current usage: {{inUse}} / {{limit}}', {
              inUse: concurrency.in_use,
              limit: concurrency.limit,
            })}
          </p>
          {concurrency.expire_at > 0 && (
            <p>
              {t('Concurrency allowance expires on {{date}}', {
                date: formatTimestamp(concurrency.expire_at),
              })}
            </p>
          )}
        </div>
      ) : (
        <>
          <p className='text-muted-foreground text-xs'>
            {t(
              'No active day or weekly pass yet. Subscribe now to unlock the exclusive group and multi-concurrency access:'
            )}
          </p>
          {concurrencyPlans.length > 0 && (
            <div
              className={
                hasMultiplePlans
                  ? 'grid max-h-[60vh] grid-cols-1 gap-3 overflow-y-auto pr-0.5 sm:grid-cols-2'
                  : 'space-y-3'
              }
            >
              {concurrencyPlans.map((item) => (
                <PlanSpecCard
                  key={item.plan.id}
                  plan={item}
                  onSubscribe={() => {
                    onOpenChange(false)
                    goToSubscriptions()
                  }}
                />
              ))}
            </div>
          )}
        </>
      )}
    </Dialog>
  )
}

type ConcurrencyNoticeGateProps = {
  variant: 'login' | 'studio'
}

/**
 * One prompt per page load. The layout and the studio page both mount a gate,
 * so the flag keeps a single visit from stacking two identical dialogs.
 */
let noticeShownThisLoad = false

/**
 * Selling prompt for an account without a day pass: it is shown again after
 * every refresh, because a visitor who has not bought yet is exactly the one
 * the offer is for. Accounts that already hold a pass are never interrupted by
 * the login prompt, and see the studio explainer once per account.
 */
export function ConcurrencyNoticeGate({ variant }: ConcurrencyNoticeGateProps) {
  const userId = useAuthStore((state) => state.auth.user?.id)
  const [open, setOpen] = useState(false)
  const [concurrency, setConcurrency] = useState<SelfConcurrency>(
    EMPTY_SELF_CONCURRENCY
  )

  useEffect(() => {
    if (!userId) return
    // The studio copy ("one slot = one running task") is the useful one there,
    // so the layout gate stands down on /create and lets that page speak.
    if (variant === 'login' && window.location.pathname.startsWith('/create')) {
      return
    }
    let live = true
    getSelfSubscriptionFull()
      .then((res) => {
        if (!live || !res?.success) return
        const current = readSelfConcurrency(res.data)
        if (current.limit > 0) {
          // Holding a pass: nothing to sell on login, and the studio explainer
          // stays at once per account.
          if (variant === 'login') return
          const storageKey = videoStudioConcurrencyNoticeKey(userId)
          if (window.localStorage.getItem(storageKey)) return
          window.localStorage.setItem(storageKey, '1')
        }
        if (noticeShownThisLoad) return
        noticeShownThisLoad = true
        setConcurrency(current)
        setOpen(true)
      })
      .catch(() => undefined)
    return () => {
      live = false
    }
  }, [userId, variant])

  return (
    <ConcurrencyNoticeDialog
      open={open}
      onOpenChange={setOpen}
      concurrency={concurrency}
      variant={variant}
    />
  )
}
