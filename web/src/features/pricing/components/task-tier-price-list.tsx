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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import type { ParsedTaskTier } from '../lib/billing-expr'
import {
  formatTaskUsageUnitPrice,
  getTaskUsageQuantityUnitLabelKey,
  type DynamicPriceOptions,
} from '../lib/dynamic-price'
import {
  taskEnumLabel,
  taskPriceLabel,
  taskTierConditions,
  taskUsageUnitLabel,
} from '../lib/task-price-display'
import {
  getCardTaskTierBreakdown,
  tierRowKey,
} from '../lib/task-tier-breakdown'
import type { PricingModel } from '../types'

function tierDisplayTitle(
  tier: ParsedTaskTier,
  model: PricingModel,
  language: string,
  t: (key: string) => string
): string {
  const schema = model.billing_usage_schema
  if (tier.conditions.length === 1 && tier.conditions[0].field === 'resolution') {
    const cond = tier.conditions[0]
    return taskEnumLabel(schema?.[cond.field], cond.value, language)
  }
  const conditionText = taskTierConditions(tier, schema, language, t)
  return conditionText || tier.label || ''
}

export function TaskTierPriceList({
  model,
  options,
}: {
  model: PricingModel
  options: DynamicPriceOptions
}) {
  const { t, i18n } = useTranslation()
  const breakdown = useMemo(() => getCardTaskTierBreakdown(model), [model])

  if (!breakdown || !model.billing_usage_schema) return null

  const schema = model.billing_usage_schema

  if (breakdown.mode === 'seconds_with_ref') {
    const secUnit = t('second')
    return (
      <div className='col-span-full flex min-w-0 flex-col gap-1.5'>
        {breakdown.activeTiers.map((tier) => {
          const basePrice = tier.unitPrices.seconds ?? 0
          const refPrice = tier.unitPrices.reference_seconds ?? 0
          const rowTitle = tierDisplayTitle(tier, model, i18n.language, t)
          return (
            <div
              key={tierRowKey(tier)}
              className='flex flex-wrap items-baseline gap-x-2 gap-y-0.5 text-xs leading-5'
            >
              {rowTitle && (
                <span className='text-foreground font-semibold'>{rowTitle}</span>
              )}
              <span className='text-foreground/85 tabular-nums'>
                {t('Generated video')}{' '}
                {formatTaskUsageUnitPrice(basePrice, options)}/{secUnit}
                {refPrice > 0 && (
                  <>
                    {' + '}
                    {t('Reference video')}{' '}
                    {formatTaskUsageUnitPrice(refPrice, options)}/{secUnit}
                  </>
                )}
              </span>
            </div>
          )
        })}
        <p className='text-muted-foreground text-xs leading-relaxed'>
          {t(
            'Generated seconds × base unit price + total reference video seconds (rounded after summing) × reference unit price.'
          )}
        </p>
      </div>
    )
  }

  const resolveUnitLabel = (
    def:
      | { unit?: string; unitLabel?: string | Record<string, string> }
      | undefined
  ) => {
    const fallback =
      def?.unit === 'count'
        ? t('per_call_unit')
        : t(getTaskUsageQuantityUnitLabelKey(def?.unit))
    return taskUsageUnitLabel(def, i18n.language, fallback)
  }

  const firstField = Object.keys(breakdown.activeTiers[0]?.unitPrices ?? {})[0]
  const fieldDef = firstField ? schema[firstField] : undefined
  const unitLabel = resolveUnitLabel(fieldDef)
  const fieldTitle = firstField
    ? taskPriceLabel(fieldDef?.description, firstField, i18n.language)
    : ''

  return (
    <div className='col-span-full flex min-w-0 flex-col gap-1.5'>
      {fieldTitle && (
        <span className='text-foreground/85 text-xs font-medium'>
          {fieldTitle} / {unitLabel}
        </span>
      )}
      <div className='flex flex-col gap-1'>
        {breakdown.activeTiers.map((tier) => {
          const conditionText =
            taskTierConditions(tier, schema, i18n.language, t) || tier.label
          const positiveEntry = Object.entries(tier.unitPrices).find(
            ([, price]) => price > 0
          )
          const [entryField, entryPrice] = positiveEntry ?? ['', tier.constant]
          const entryDef = entryField ? schema[entryField] : fieldDef
          const entryUnitLabel = resolveUnitLabel(entryDef)
          return (
            <div
              key={tierRowKey(tier)}
              className='flex items-baseline justify-between gap-2 text-xs leading-5'
            >
              <span className='text-muted-foreground min-w-0 tracking-tight break-words'>
                {conditionText}
              </span>
              <span className='shrink-0 font-mono font-semibold whitespace-nowrap tabular-nums'>
                {formatTaskUsageUnitPrice(entryPrice, options)}
                <span className='text-muted-foreground font-normal'>
                  /{entryUnitLabel}
                </span>
              </span>
            </div>
          )
        })}
      </div>
    </div>
  )
}
