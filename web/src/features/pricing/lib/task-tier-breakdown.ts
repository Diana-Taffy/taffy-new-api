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
  splitBillingExprAndRequestRules,
  type ParsedTaskTier,
} from './billing-expr'
import { getTaskPricingDisplayTiers } from './task-matrix-display'
import { isVideoModel } from './video-limits'
import type { PricingModel } from '../types'

function tierHasPositivePrice(tier: ParsedTaskTier): boolean {
  if (tier.constant > 0) return true
  return Object.values(tier.unitPrices).some((price) => price > 0)
}

export function tierRowKey(tier: ParsedTaskTier): string {
  const condKey = tier.conditions
    .map((c) => `${c.field}=${c.value}`)
    .join('|')
  const priceKey = Object.entries(tier.unitPrices)
    .map(([k, v]) => `${k}:${v}`)
    .join(',')
  return [
    tier.label,
    condKey,
    tier.conditionText ?? '',
    String(tier.constant),
    priceKey,
  ].join('::')
}

export function getCardTaskTierBreakdown(model: PricingModel) {
  if (
    !isVideoModel(model) ||
    model.billing_mode !== 'tiered_expr' ||
    !model.billing_expr ||
    !model.billing_usage_schema ||
    model.billing_usage_examples?.length
  ) {
    return null
  }
  const split = splitBillingExprAndRequestRules(model.billing_expr)
  if (split.requestRuleExpr?.trim()) return null

  const allTiers = getTaskPricingDisplayTiers(
    split.billingExpr,
    model.billing_usage_schema
  )
  const activeTiers = allTiers.filter(tierHasPositivePrice)
  if (activeTiers.length === 0) return null
  if (activeTiers.some((tier) => Boolean(tier.conditionText))) return null

  const hasConditionalTiers = activeTiers.some(
    (tier) => tier.conditions.length > 0
  )
  const hasRefSecondsCombo = activeTiers.some(
    (tier) =>
      (tier.unitPrices.seconds ?? 0) > 0 &&
      (tier.unitPrices.reference_seconds ?? 0) > 0
  )
  if (!hasConditionalTiers && !hasRefSecondsCombo) return null

  return {
    activeTiers,
    mode: hasRefSecondsCombo ? ('seconds_with_ref' as const) : ('table' as const),
  }
}
