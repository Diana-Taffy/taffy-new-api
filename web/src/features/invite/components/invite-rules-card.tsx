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
import { ScrollText } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { TitledCard } from '@/components/ui/titled-card'

import type { AffSummary } from '../types'

interface InviteRulesCardProps {
  summary: AffSummary | null
}

/** Plain-language rules of the rebate programme, derived from the live options. */
export function InviteRulesCard(props: InviteRulesCardProps) {
  const { t } = useTranslation()
  const ratio = props.summary?.rebate_ratio ?? 0
  const freezeDays = props.summary?.freeze_days ?? 0
  const minWithdrawQuota = props.summary?.min_withdraw_quota ?? 0
  const coolingHours = props.summary?.payout_cooling_hours ?? 0

  const rules = [
    t(
      'The rebate is {{ratio}}% of what your invitees actually consume. Topping up without usage earns nothing, and refunds are clawed back.',
      { ratio }
    ),
    t(
      'Each rebate stays frozen for {{days}} days before it becomes withdrawable, so refunded usage can be deducted first.',
      { days: freezeDays }
    ),
    t(
      'Withdrawals are reviewed by an administrator. Converting to site balance is immediate after approval; Alipay and WeChat payouts are marked as paid with a reference.'
    ),
    coolingHours > 0
      ? t(
          'Changing a payout account starts a {{hours}}-hour cooling-down period before it can be used, and only one withdrawal may be in review at a time.',
          { hours: coolingHours }
        )
      : t('Only one withdrawal may be in review at a time.'),
  ]
  if (props.summary?.require_paid_invitee) {
    rules.push(
      t(
        'An invitee must complete at least one successful top-up before their usage counts.'
      )
    )
  }
  if (minWithdrawQuota > 0) {
    rules.push(
      t('The minimum withdrawal amount is shown in the withdrawal dialog.')
    )
  }

  return (
    <TitledCard
      title={t('Program rules')}
      icon={<ScrollText />}
      iconTone='info'
      disableHoverEffect
      titleClassName='text-sm sm:text-base'
    >
      <ol className='space-y-2'>
        {rules.map((rule, index) => (
          <li
            key={rule}
            className='text-muted-foreground flex gap-2 text-xs leading-relaxed'
          >
            <span className='bg-muted text-foreground mt-0.5 flex size-4 shrink-0 items-center justify-center rounded text-[10px] font-semibold tabular-nums'>
              {index + 1}
            </span>
            <span className='min-w-0'>{rule}</span>
          </li>
        ))}
      </ol>
    </TitledCard>
  )
}
