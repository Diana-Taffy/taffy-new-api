import { PAYMENT_TYPES } from '../constants'
import type { TopUpBonusInfo, TopUpBonusTier } from '../types'

export interface TopUpBonusPreview {
  eligible: boolean
  rate: number
  tierMin: number
  bonusUnits: number
  totalUnits: number
  nextTier?: TopUpBonusTier
  amountNeededForNextTier?: number
  exceedsMaxPayAmount?: boolean
}

export function resolvePaymentProviderFromMethodType(
  methodType?: string
): string {
  const normalized = (methodType || '').trim().toLowerCase()
  if (!normalized) return 'epay'
  if (normalized === PAYMENT_TYPES.STRIPE) return 'stripe'
  if (normalized === PAYMENT_TYPES.WAFFO) return 'waffo'
  if (normalized === PAYMENT_TYPES.WAFFO_PANCAKE) return 'waffo_pancake'
  if (normalized === PAYMENT_TYPES.CREEM) return 'creem'
  return 'epay'
}

export function isProviderEligibleForBonus(
  bonus: TopUpBonusInfo | undefined,
  methodType?: string
): boolean {
  if (!bonus?.active) return false
  const providers = bonus.applicable_providers || []
  if (providers.length === 0) return false
  const provider = resolvePaymentProviderFromMethodType(methodType)
  return providers.includes(provider)
}

export function formatBonusPercent(rate: number): string {
  if (!Number.isFinite(rate) || rate <= 0) return '0%'
  const pct = Math.round(rate * 10000) / 100
  return `${pct}%`
}

export function getSortedBonusTiers(
  bonus: TopUpBonusInfo | undefined
): TopUpBonusTier[] {
  if (!bonus?.tiers || !Array.isArray(bonus.tiers)) return []
  return [...bonus.tiers]
    .filter(
      (tier) =>
        Number.isFinite(tier.min_amount) &&
        tier.min_amount >= 0 &&
        Number.isFinite(tier.rate) &&
        tier.rate > 0 &&
        tier.rate <= 1
    )
    .sort((a, b) =>
      a.min_amount === b.min_amount
        ? a.rate - b.rate
        : a.min_amount - b.min_amount
    )
}

export function getBonusProviderLabel(provider: string): string {
  switch (provider) {
    case 'epay':
      return '易支付'
    case 'stripe':
      return 'Stripe'
    case 'waffo':
      return 'Waffo'
    case 'waffo_pancake':
      return 'Waffo Pancake'
    default:
      return provider
  }
}

export function evaluateTopUpBonusPreview(
  bonus: TopUpBonusInfo | undefined,
  topupAmount: number,
  payMoney: number,
  methodType?: string
): TopUpBonusPreview {
  if (!bonus?.active || topupAmount <= 0 || payMoney <= 0) {
    return {
      eligible: false,
      rate: 0,
      tierMin: 0,
      bonusUnits: 0,
      totalUnits: Math.max(0, topupAmount),
    }
  }

  if (methodType && !isProviderEligibleForBonus(bonus, methodType)) {
    return {
      eligible: false,
      rate: 0,
      tierMin: 0,
      bonusUnits: 0,
      totalUnits: topupAmount,
    }
  }

  const tiers = getSortedBonusTiers(bonus)
  if (tiers.length === 0) {
    return {
      eligible: false,
      rate: 0,
      tierMin: 0,
      bonusUnits: 0,
      totalUnits: topupAmount,
    }
  }

  const isGte = bonus.threshold_mode === 'gte'
  const roundedPay = Math.round(payMoney * 100) / 100

  if (bonus.max_pay_amount > 0 && roundedPay > bonus.max_pay_amount) {
    return {
      eligible: false,
      rate: 0,
      tierMin: 0,
      bonusUnits: 0,
      totalUnits: topupAmount,
      exceedsMaxPayAmount: true,
    }
  }

  let matched: TopUpBonusTier | undefined
  let nextTier: TopUpBonusTier | undefined

  for (const tier of tiers) {
    const ok = isGte
      ? roundedPay >= tier.min_amount
      : roundedPay > tier.min_amount
    if (ok) {
      matched = tier
    } else if (!nextTier) {
      nextTier = tier
    }
  }

  if (!matched) {
    const needed = nextTier
      ? isGte
        ? Math.max(0, nextTier.min_amount - roundedPay)
        : Math.max(0.01, Math.floor((nextTier.min_amount - roundedPay) * 100) / 100 + 1)
      : undefined
    return {
      eligible: false,
      rate: 0,
      tierMin: 0,
      bonusUnits: 0,
      totalUnits: topupAmount,
      nextTier,
      amountNeededForNextTier: needed,
    }
  }

  let bonusUnits = topupAmount * matched.rate
  if (bonus.max_bonus_amount > 0 && bonusUnits > bonus.max_bonus_amount) {
    bonusUnits = bonus.max_bonus_amount
  }

  return {
    eligible: true,
    rate: matched.rate,
    tierMin: matched.min_amount,
    bonusUnits,
    totalUnits: topupAmount + bonusUnits,
    nextTier,
  }
}
