import { CheckCircle2, Gift, Sparkles, Zap } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'

import { formatLocalCurrencyAmount } from '@/lib/currency'
import dayjs from '@/lib/dayjs'
import { formatQuota } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  evaluateTopUpBonusPreview,
  formatBonusPercent,
  getBonusProviderLabel,
  getSortedBonusTiers,
} from '../lib/topup-bonus'
import type { TopUpBonusInfo } from '../types'

interface TopUpBonusBannerProps {
  bonus: TopUpBonusInfo
  selectedAmount: number
  onSelectAmount: (amount: number) => void
  priceRatio?: number
  usdExchangeRate?: number
  discountMap?: Record<number, number>
}

interface CountdownParts {
  days: string
  hours: string
  minutes: string
  seconds: string
  expired: boolean
  progressPercent: number
}

function computeCountdown(
  nowMs: number,
  startTimeSec: number,
  endTimeSec: number
): CountdownParts {
  const endMs = endTimeSec * 1000
  const remainingMs = Math.max(0, endMs - nowMs)
  if (remainingMs <= 0) {
    return {
      days: '00',
      hours: '00',
      minutes: '00',
      seconds: '00',
      expired: true,
      progressPercent: 100,
    }
  }
  const totalSec = Math.floor(remainingMs / 1000)
  const days = Math.floor(totalSec / 86400)
  const hours = Math.floor((totalSec % 86400) / 3600)
  const minutes = Math.floor((totalSec % 3600) / 60)
  const seconds = totalSec % 60

  let progressPercent = 72
  if (startTimeSec > 0 && endTimeSec > startTimeSec) {
    const totalDuration = (endTimeSec - startTimeSec) * 1000
    const elapsed = Math.min(
      totalDuration,
      Math.max(0, nowMs - startTimeSec * 1000)
    )
    progressPercent = Math.max(
      4,
      Math.min(100, Math.round((elapsed / totalDuration) * 100))
    )
  }

  return {
    days: String(days).padStart(2, '0'),
    hours: String(hours).padStart(2, '0'),
    minutes: String(minutes).padStart(2, '0'),
    seconds: String(seconds).padStart(2, '0'),
    expired: false,
    progressPercent,
  }
}

export function TopUpBonusBanner({
  bonus,
  selectedAmount,
  onSelectAmount,
  priceRatio = 1,
  usdExchangeRate = 1,
  discountMap,
}: TopUpBonusBannerProps) {
  const clockOffsetMs = useMemo(() => {
    if (!bonus.server_time) return 0
    return bonus.server_time * 1000 - Date.now()
  }, [bonus.server_time])

  const [nowMs, setNowMs] = useState(() => Date.now() + clockOffsetMs)
  const [tickerIndex, setTickerIndex] = useState(0)

  const hasEndTime = bonus.end_time > 0
  const recentBonuses = bonus.recent_bonuses || []

  useEffect(() => {
    if (!hasEndTime) return
    setNowMs(Date.now() + clockOffsetMs)
    const timer = window.setInterval(() => {
      setNowMs(Date.now() + clockOffsetMs)
    }, 1000)
    return () => window.clearInterval(timer)
  }, [hasEndTime, clockOffsetMs])

  useEffect(() => {
    if (!bonus.show_recent_ticker || recentBonuses.length <= 1) return
    const timer = window.setInterval(() => {
      setTickerIndex((idx) => (idx + 1) % recentBonuses.length)
    }, 4000)
    return () => window.clearInterval(timer)
  }, [bonus.show_recent_ticker, recentBonuses.length])

  const countdown = useMemo(() => {
    if (!hasEndTime) return null
    return computeCountdown(nowMs, bonus.start_time, bonus.end_time)
  }, [hasEndTime, nowMs, bonus.start_time, bonus.end_time])

  const tiers = useMemo(() => getSortedBonusTiers(bonus), [bonus])
  const maxRate = useMemo(
    () => tiers.reduce((max, item) => Math.max(max, item.rate), 0),
    [tiers]
  )
  const minRate = useMemo(
    () =>
      tiers.reduce(
        (min, item) => (min === 0 ? item.rate : Math.min(min, item.rate)),
        0
      ),
    [tiers]
  )
  const lowestTier = tiers[0]

  if (!bonus.active || tiers.length === 0 || countdown?.expired) {
    return null
  }

  const thresholdSymbol = bonus.threshold_mode === 'gte' ? '≥' : '>'
  const rateRangeText =
    minRate > 0 && minRate !== maxRate
      ? `+${formatBonusPercent(minRate)} ~ +${formatBonusPercent(maxRate)}`
      : `+${formatBonusPercent(maxRate)}`

  const providerLabels = (bonus.applicable_providers || [])
    .map(getBonusProviderLabel)
    .join(' / ')

  const autoFooterText = (() => {
    if (bonus.footer_note && bonus.footer_note.trim()) {
      return bonus.footer_note.trim()
    }
    const tierSummary = tiers
      .map(
        (tier) =>
          `${thresholdSymbol} ${formatLocalCurrencyAmount(tier.min_amount, { digitsLarge: 2, digitsSmall: 2, abbreviate: false })} 赠 +${formatBonusPercent(tier.rate)}`
      )
      .join('；')
    const maxPayText =
      bonus.max_pay_amount > 0
        ? `（单笔最高参与 ${formatLocalCurrencyAmount(bonus.max_pay_amount, { digitsLarge: 2, digitsSmall: 2, abbreviate: false })}）`
        : ''
    const maxBonusText =
      bonus.max_bonus_amount > 0
        ? `，单笔最高赠 ${formatLocalCurrencyAmount(bonus.max_bonus_amount * usdExchangeRate, { digitsLarge: 2, digitsSmall: 2, abbreviate: false })}`
        : ''
    return `单笔实付 ${tierSummary}${maxPayText}，完成 ${providerLabels || '在线支付'} 付款回调后秒级自动将赠金加算至钱包余额${maxBonusText}，无需兑换码或人工申请。`
  })()

  const activeTicker =
    bonus.show_recent_ticker && recentBonuses.length > 0
      ? recentBonuses[tickerIndex % recentBonuses.length]
      : null

  const presets = (bonus.presets || []).filter((p) => p.amount > 0)

  const handleCardSelect = (amount: number) => {
    onSelectAmount(amount)
    const target = document.getElementById('wallet-add-funds')
    if (target && window.innerWidth < 1280) {
      target.scrollIntoView({ behavior: 'smooth', block: 'start' })
    }
  }

  return (
    <section className='relative overflow-hidden rounded-2xl border border-rose-200/90 bg-gradient-to-br from-rose-50/95 via-orange-50/45 to-amber-50/70 shadow-sm dark:border-rose-500/30 dark:from-rose-950/40 dark:via-orange-950/20 dark:to-amber-950/25'>
      {/* Top gradient ribbon */}
      <div className='h-1 w-full bg-gradient-to-r from-rose-600 via-orange-500 to-amber-400' />

      <div className='space-y-4 p-4 sm:space-y-5 sm:p-5'>
        {/* Top Row: Activity Title + Countdown / Tier Summary */}
        <div className='flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between'>
          <div className='flex min-w-0 items-start gap-3.5 sm:gap-4'>
            {/* Emblem with +X% badge */}
            <div className='relative flex size-16 shrink-0 items-center justify-center rounded-2xl border border-rose-200/80 bg-white/95 shadow-sm sm:size-20 dark:border-rose-500/30 dark:bg-rose-950/60'>
              <Gift className='h-8 w-8 text-rose-500 sm:h-9 sm:w-9 dark:text-rose-400' />
              <span className='absolute -right-2 -bottom-2 rounded-full bg-gradient-to-r from-rose-600 to-orange-500 px-2 py-0.5 text-[11px] font-bold text-white shadow-sm'>
                +{formatBonusPercent(maxRate)}
              </span>
            </div>

            <div className='min-w-0 space-y-2'>
              <div className='flex flex-wrap items-center gap-2'>
                {bonus.badge_text && (
                  <span className='inline-flex items-center gap-1 rounded-full bg-gradient-to-r from-rose-600 to-pink-600 px-2.5 py-0.5 text-xs font-semibold text-white shadow-xs'>
                    <Sparkles className='h-3 w-3' />
                    {bonus.badge_text}
                  </span>
                )}
                {bonus.sub_badge_text && (
                  <span className='inline-flex items-center gap-1 rounded-full border border-amber-300/80 bg-amber-100/80 px-2.5 py-0.5 text-xs font-medium text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/15 dark:text-amber-300'>
                    <Zap className='h-3 w-3' />
                    {bonus.sub_badge_text}
                  </span>
                )}
              </div>

              <h2 className='text-foreground text-lg leading-snug font-bold tracking-tight sm:text-xl'>
                {bonus.title ||
                  `限时充值返利：单笔实付 ${thresholdSymbol} ${lowestTier?.min_amount ?? 100} 立赠 ${rateRangeText} 额度！`}
              </h2>

              {bonus.description && (
                <p className='text-muted-foreground max-w-2xl text-xs leading-relaxed sm:text-sm'>
                  {bonus.description}
                </p>
              )}
            </div>
          </div>

          {/* Right side: Countdown OR Live Tiers Card */}
          {countdown ? (
            <div className='w-full shrink-0 rounded-xl border border-rose-200/80 bg-white/90 p-3.5 shadow-xs lg:w-[320px] dark:border-rose-500/25 dark:bg-background/70'>
              <div className='mb-2.5 flex items-center justify-between text-xs'>
                <span className='inline-flex items-center gap-1.5 font-semibold text-rose-700 dark:text-rose-300'>
                  <span className='h-2 w-2 animate-pulse rounded-full bg-rose-500' />
                  活动结束倒计时
                </span>
                <span className='text-muted-foreground tabular-nums'>
                  截止 {dayjs(bonus.end_time * 1000).format('MM-DD HH:mm')}
                </span>
              </div>
              <div className='grid grid-cols-4 gap-2'>
                {[
                  { value: countdown.days, label: '天' },
                  { value: countdown.hours, label: '时' },
                  { value: countdown.minutes, label: '分' },
                  { value: countdown.seconds, label: '秒' },
                ].map((unit) => (
                  <div
                    key={unit.label}
                    className='flex flex-col items-center justify-center rounded-lg border border-rose-100 bg-rose-50/60 py-2 dark:border-rose-500/20 dark:bg-rose-950/40'
                  >
                    <span className='font-mono text-lg leading-none font-bold text-rose-600 tabular-nums sm:text-xl dark:text-rose-400'>
                      {unit.value}
                    </span>
                    <span className='text-muted-foreground mt-1 text-[11px]'>
                      {unit.label}
                    </span>
                  </div>
                ))}
              </div>
              <div className='mt-3 h-1.5 w-full overflow-hidden rounded-full bg-rose-100 dark:bg-rose-950/60'>
                <div
                  className='h-full rounded-full bg-gradient-to-r from-rose-600 via-orange-500 to-amber-400 transition-all duration-500'
                  style={{ width: `${countdown.progressPercent}%` }}
                />
              </div>
            </div>
          ) : (
            <div className='w-full shrink-0 rounded-xl border border-rose-200/80 bg-white/90 p-3.5 shadow-xs lg:w-[320px] dark:border-rose-500/25 dark:bg-background/70'>
              <div className='mb-2 flex items-center justify-between text-xs'>
                <span className='inline-flex items-center gap-1.5 font-semibold text-rose-700 dark:text-rose-300'>
                  <span className='h-2 w-2 animate-pulse rounded-full bg-emerald-500' />
                  返利阶梯档位
                </span>
                <span className='text-muted-foreground'>长期生效</span>
              </div>
              <div className='space-y-1.5'>
                {tiers.map((tier) => (
                  <div
                    key={`${tier.min_amount}-${tier.rate}`}
                    className='flex items-center justify-between rounded-lg bg-rose-50/70 px-2.5 py-1.5 text-xs dark:bg-rose-950/35'
                  >
                    <span className='text-foreground/90 font-medium'>
                      单笔实付 {thresholdSymbol}{' '}
                      {formatLocalCurrencyAmount(tier.min_amount, {
                        digitsLarge: 2,
                        digitsSmall: 2,
                        abbreviate: false,
                      })}
                    </span>
                    <span className='rounded-full bg-rose-600 px-2 py-0.5 font-semibold text-white'>
                      赠 +{formatBonusPercent(tier.rate)}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>

        {/* Middle Row: Quick-Select Red Packet Cards */}
        {presets.length > 0 && (
          <div className='space-y-2.5 border-t border-dashed border-rose-200/80 pt-3.5 dark:border-rose-500/25'>
            <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
              <span className='inline-flex items-center gap-1.5 font-semibold text-rose-800 dark:text-rose-300'>
                <Gift className='h-3.5 w-3.5 text-rose-600 dark:text-rose-400' />
                快捷返利档位 · 点击一键选定金额
              </span>
              <span className='text-muted-foreground'>
                下方也可自定义输入金额，单笔实付 {thresholdSymbol}{' '}
                {lowestTier?.min_amount ?? 100}{' '}
                {bonus.max_pay_amount > 0 ? `~ ${bonus.max_pay_amount} ` : ''}
                均享 {rateRangeText} 自动加赠
              </span>
            </div>

            <div className='grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6'>
              {presets.map((preset) => {
                const discount = discountMap?.[preset.amount] || 1
                const estimatedPay = preset.amount * priceRatio * discount
                const preview = evaluateTopUpBonusPreview(
                  bonus,
                  preset.amount,
                  estimatedPay
                )
                const isSelected = selectedAmount === preset.amount
                const displayPay = formatLocalCurrencyAmount(estimatedPay, {
                  digitsLarge: 2,
                  digitsSmall: 2,
                  abbreviate: false,
                })
                const displayBonus = formatLocalCurrencyAmount(
                  preview.bonusUnits * usdExchangeRate,
                  {
                    digitsLarge: 2,
                    digitsSmall: 2,
                    abbreviate: false,
                  }
                )
                const displayTotal = formatLocalCurrencyAmount(
                  preview.totalUnits * usdExchangeRate,
                  {
                    digitsLarge: 2,
                    digitsSmall: 2,
                    abbreviate: false,
                  }
                )

                return (
                  <button
                    key={`${preset.amount}-${preset.label || ''}`}
                    type='button'
                    onClick={() => handleCardSelect(preset.amount)}
                    className={cn(
                      'group flex flex-col items-start justify-between rounded-xl border bg-white/95 p-2.5 text-left transition-all hover:-translate-y-0.5 hover:border-rose-400 hover:shadow-md dark:bg-background/80 dark:hover:border-rose-400/70',
                      isSelected
                        ? 'border-rose-500 ring-2 ring-rose-500/25 dark:border-rose-400'
                        : 'border-rose-200/80 dark:border-rose-500/25'
                    )}
                  >
                    <div className='flex w-full items-center justify-between gap-1'>
                      <span className='text-foreground text-[15px] font-bold whitespace-nowrap tabular-nums'>
                        {displayPay}
                      </span>
                      {preset.label && (
                        <span className='shrink-0 rounded-full bg-rose-50 px-1.5 py-0.5 text-[10px] font-medium whitespace-nowrap text-rose-600 dark:bg-rose-500/15 dark:text-rose-300'>
                          {preset.label}
                        </span>
                      )}
                    </div>

                    <div className='mt-2 flex w-full flex-col gap-1'>
                      {preview.eligible ? (
                        <span className='inline-flex w-fit items-center rounded-md bg-gradient-to-r from-rose-600 to-pink-600 px-2 py-0.5 text-xs font-semibold text-white shadow-xs'>
                          送 +{displayBonus}
                        </span>
                      ) : (
                        <span className='text-muted-foreground inline-flex w-fit items-center rounded-md bg-muted px-2 py-0.5 text-[11px] font-medium'>
                          未达返利门槛
                        </span>
                      )}
                      <span className='text-muted-foreground text-[11px] tabular-nums'>
                        实得 {displayTotal}
                      </span>
                    </div>
                  </button>
                )
              })}
            </div>
          </div>
        )}

        {/* Bottom Row: Auto-credit Notice + Masked Recent Winner Ticker */}
        <div className='flex flex-col gap-2 rounded-xl border border-amber-200/80 bg-amber-50/75 px-3.5 py-2.5 text-xs sm:flex-row sm:items-center sm:justify-between dark:border-amber-500/25 dark:bg-amber-950/30'>
          <div className='flex items-start gap-2 text-amber-950/90 dark:text-amber-100/90'>
            <CheckCircle2 className='mt-0.5 h-4 w-4 shrink-0 text-rose-600 dark:text-rose-400' />
            <p className='leading-relaxed'>
              <span className='font-semibold text-rose-700 dark:text-rose-300'>
                全自动发放说明：
              </span>
              {autoFooterText}
            </p>
          </div>

          {activeTicker && (
            <div className='flex shrink-0 items-center gap-1.5 rounded-lg border border-rose-200/80 bg-white/90 px-2.5 py-1 text-xs font-medium text-foreground shadow-2xs dark:border-rose-500/25 dark:bg-background/80'>
              <Gift className='h-3.5 w-3.5 shrink-0 text-rose-500' />
              <span className='whitespace-nowrap'>
                最新获赠：
                <span className='font-semibold'>
                  {activeTicker.masked_username}
                </span>{' '}
                充{' '}
                <span className='font-semibold tabular-nums'>
                  {formatLocalCurrencyAmount(activeTicker.money, {
                    digitsLarge: 2,
                    digitsSmall: 2,
                    abbreviate: false,
                  })}
                </span>{' '}
                获赠{' '}
                <span className='font-bold text-rose-600 tabular-nums dark:text-rose-400'>
                  +{formatQuota(activeTicker.bonus_quota)}
                </span>
              </span>
            </div>
          )}
        </div>
      </div>
    </section>
  )
}
