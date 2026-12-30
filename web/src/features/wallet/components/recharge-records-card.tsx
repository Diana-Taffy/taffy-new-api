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
import {
  ChevronLeft,
  ChevronRight,
  CircleDollarSign,
  History,
  RefreshCw,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { TitledCard } from '@/components/ui/titled-card'
import dayjs from '@/lib/dayjs'
import { formatQuota } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { cn } from '@/lib/utils'

import { getUserWalletRecords } from '../api'
import type { WalletRechargeRecord, WalletRechargeSource } from '../types'

const PAGE_SIZE = 10

const SOURCE_TABS: { value: WalletRechargeSource; labelKey: string }[] = [
  { value: 'all', labelKey: 'All' },
  { value: 'online', labelKey: 'Online payment' },
  { value: 'redemption', labelKey: 'Redemption code' },
  { value: 'admin', labelKey: 'Admin adjustment' },
]

function formatRecordTime(ts: number): string {
  if (!ts) return '-'
  return dayjs(ts * 1000).format('YYYY/MM/DD HH:mm:ss')
}

function getRecordTitle(
  record: WalletRechargeRecord,
  t: (key: string) => string
): string {
  if (record.source === 'redemption') {
    return t('Balance Top-up (Redemption)')
  }
  if (record.source === 'online') {
    return t('Balance Top-up (Online)')
  }
  if (record.quota_delta < 0) {
    return t('Balance Deduction (Admin)')
  }
  return t('Balance Top-up (Admin)')
}

function getRecordSubtext(
  record: WalletRechargeRecord,
  t: (key: string) => string
): string {
  if (record.source === 'admin') {
    return t('Admin adjustment')
  }
  if (record.source === 'online') {
    return record.trade_no || record.payment_method || t('Online payment')
  }
  if (record.trade_no) {
    return `${t('Redemption code')} ${record.trade_no}`
  }
  return t('Redemption code')
}

export function RechargeRecordsCard({
  refreshKey = 0,
}: {
  refreshKey?: number
}) {
  const { t } = useTranslation()
  const [source, setSource] = useState<WalletRechargeSource>('all')
  const [page, setPage] = useState(1)
  const [items, setItems] = useState<WalletRechargeRecord[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [loadFailed, setLoadFailed] = useState(false)
  const [manualTick, setManualTick] = useState(0)

  const handleRefresh = useCallback(() => {
    setRefreshing(true)
    setManualTick((tick) => tick + 1)
  }, [])

  useEffect(() => {
    let live = true
    const run = async () => {
      try {
        const res = await getUserWalletRecords({
          page,
          pageSize: PAGE_SIZE,
          source,
        })
        if (!live) return
        if (res.success && res.data) {
          const nextTotal = Math.max(0, Number(res.data.total) || 0)
          const nextTotalPages = Math.max(1, Math.ceil(nextTotal / PAGE_SIZE))
          setLoadFailed(false)
          setItems(res.data.items || [])
          setTotal(nextTotal)
          if (page > nextTotalPages) {
            setPage(nextTotalPages)
          }
        } else {
          setLoadFailed(true)
          handleServerError(res, t('Failed to load recharge records'))
          setItems([])
          setTotal(0)
        }
      } catch (error) {
        if (!live) return
        setLoadFailed(true)
        handleServerError(error, t('Failed to load recharge records'))
        setItems([])
        setTotal(0)
      } finally {
        if (live) {
          setLoading(false)
          setRefreshing(false)
        }
      }
    }
    void run()
    return () => {
      live = false
    }
  }, [page, source, refreshKey, manualTick, t])

  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  return (
    <TitledCard
      title={t('Recharge Records')}
      description={t(
        'View your online top-ups, code redemptions, and administrator balance adjustments'
      )}
      icon={<History className='h-4 w-4' />}
      iconTone='success'
      disableHoverEffect
      action={
        <div className='flex flex-wrap items-center gap-1.5'>
          <div className='flex flex-wrap items-center gap-1'>
            {SOURCE_TABS.map((tab) => (
              <Button
                key={tab.value}
                type='button'
                size='sm'
                variant={source === tab.value ? 'secondary' : 'ghost'}
                className='h-7 px-2.5 text-xs'
                onClick={() => {
                  if (source === tab.value && page === 1) return
                  setLoading(true)
                  setLoadFailed(false)
                  setSource(tab.value)
                  setPage(1)
                }}
              >
                {t(tab.labelKey)}
              </Button>
            ))}
          </div>
          <Button
            type='button'
            variant='ghost'
            size='icon'
            className='h-7 w-7'
            onClick={handleRefresh}
            disabled={refreshing || loading}
            aria-label={t('Refresh')}
          >
            <RefreshCw
              className={cn('h-3.5 w-3.5', refreshing && 'animate-spin')}
            />
          </Button>
        </div>
      }
      contentClassName='space-y-2.5'
    >
      {loading && (
        <div className='space-y-2.5'>
          {['sk-1', 'sk-2', 'sk-3'].map((key) => (
            <Skeleton key={key} className='h-16 w-full rounded-xl' />
          ))}
        </div>
      )}

      {!loading && loadFailed && (
        <div className='text-destructive rounded-xl border border-dashed py-10 text-center text-sm'>
          {t('Failed to load recharge records')}
        </div>
      )}

      {!loading && !loadFailed && items.length === 0 && (
        <div className='text-muted-foreground rounded-xl border border-dashed py-10 text-center text-sm'>
          {t('No recharge records yet')}
        </div>
      )}

      {!loading && !loadFailed && items.length > 0 && (
        <div className='space-y-2.5'>
          {items.map((record) => {
            const safeDelta = Number.isFinite(record.quota_delta)
              ? record.quota_delta
              : 0
            const isNegative = safeDelta < 0
            const isZero = safeDelta === 0
            let sign = '+'
            if (isNegative) {
              sign = '-'
            } else if (isZero) {
              sign = ''
            }
            const formattedAmount = formatQuota(Math.abs(safeDelta))
            const subtext = getRecordSubtext(record, t)
            let iconToneClass = 'bg-emerald-500/15 text-emerald-500'
            let amountToneClass = 'text-emerald-500'
            if (isNegative) {
              iconToneClass = 'bg-rose-500/15 text-rose-500'
              amountToneClass = 'text-rose-500'
            } else if (isZero) {
              iconToneClass = 'bg-muted text-muted-foreground'
              amountToneClass = 'text-muted-foreground'
            }
            return (
              <div
                key={record.id}
                className='bg-muted/25 hover:bg-muted/40 flex items-center justify-between gap-4 rounded-xl border px-4 py-3.5 transition-colors'
              >
                <div className='flex min-w-0 items-center gap-3'>
                  <div
                    className={cn(
                      'flex size-9 shrink-0 items-center justify-center rounded-lg',
                      iconToneClass
                    )}
                  >
                    <CircleDollarSign className='h-4 w-4' />
                  </div>
                  <div className='min-w-0 space-y-0.5'>
                    <p className='truncate text-sm font-medium'>
                      {getRecordTitle(record, t)}
                    </p>
                    <p className='text-muted-foreground text-xs tabular-nums'>
                      {formatRecordTime(record.created_at)}
                    </p>
                  </div>
                </div>

                <div className='min-w-0 max-w-[55%] text-right'>
                  <p
                    className={cn(
                      'font-mono text-sm font-semibold tabular-nums',
                      amountToneClass
                    )}
                  >
                    {sign}
                    {formattedAmount}
                  </p>
                  {record.bonus_quota && record.bonus_quota > 0 ? (
                    <p className='text-[11px] font-medium text-rose-600 tabular-nums dark:text-rose-400'>
                      含活动赠金 +{formatQuota(record.bonus_quota)}
                      {record.bonus_rate && record.bonus_rate > 0
                        ? ` (+${Math.round(record.bonus_rate * 10000) / 100}%)`
                        : ''}
                    </p>
                  ) : null}
                  <p
                    className='text-muted-foreground truncate text-xs'
                    title={subtext}
                  >
                    {subtext}
                  </p>
                  {record.remark && (
                    <p
                      className='text-muted-foreground mt-0.5 line-clamp-2 break-words text-xs italic'
                      title={record.remark}
                    >
                      {record.remark}
                    </p>
                  )}
                </div>
              </div>
            )
          })}
        </div>
      )}

      {!loading && total > PAGE_SIZE && (
        <div className='flex items-center justify-between pt-2 text-xs'>
          <span className='text-muted-foreground'>
            {t('Total {{total}} records', { total })}
          </span>
          <div className='flex items-center gap-1.5'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              className='h-7 px-2'
              disabled={page <= 1}
              onClick={() => {
                if (page <= 1) return
                setLoading(true)
                setPage((p) => Math.max(1, p - 1))
              }}
            >
              <ChevronLeft className='h-3.5 w-3.5' />
            </Button>
            <span className='text-muted-foreground px-2 tabular-nums'>
              {page} / {totalPages}
            </span>
            <Button
              type='button'
              variant='outline'
              size='sm'
              className='h-7 px-2'
              disabled={page >= totalPages}
              onClick={() => {
                if (page >= totalPages) return
                setLoading(true)
                setPage((p) => Math.min(totalPages, p + 1))
              }}
            >
              <ChevronRight className='h-3.5 w-3.5' />
            </Button>
          </div>
        </div>
      )}
    </TitledCard>
  )
}
