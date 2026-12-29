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
import { useTranslation } from 'react-i18next'

import { Skeleton } from '@/components/ui/skeleton'
import { formatNumber, formatQuota } from '@/lib/format'

import type { AffSummary } from '../types'

interface InviteStatsProps {
  summary: AffSummary | null
  loading: boolean
}

/** Invitation counters and rebate amounts shown above the ledger tables. */
export function InviteStats(props: InviteStatsProps) {
  const { t } = useTranslation()

  const tiles = [
    {
      key: 'invited',
      label: t('Invited friends'),
      value: formatNumber(props.summary?.invited_count ?? 0),
    },
    {
      key: 'producing',
      label: t('Friends producing rebates'),
      value: formatNumber(props.summary?.rebate_invitee_count ?? 0),
    },
    {
      key: 'frozen',
      label: t('Frozen'),
      value: formatQuota(props.summary?.frozen_quota ?? 0),
    },
    {
      key: 'available',
      label: t('Withdrawable'),
      value: formatQuota(props.summary?.available_quota ?? 0),
      emphasis: true,
    },
    {
      key: 'withdrawing',
      label: t('Withdrawing'),
      value: formatQuota(props.summary?.withdrawing_quota ?? 0),
    },
    {
      key: 'total',
      label: t('Total rebates'),
      value: formatQuota(props.summary?.total_rebate_quota ?? 0),
    },
  ]

  if (props.loading) {
    return (
      <div className='grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6'>
        {tiles.map((tile) => (
          <div
            key={tile.key}
            className='bg-muted/20 rounded-lg border px-3 py-2.5'
          >
            <Skeleton className='h-3 w-16' />
            <Skeleton className='mt-2 h-5 w-20' />
          </div>
        ))}
      </div>
    )
  }

  return (
    <div className='grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6'>
      {tiles.map((tile) => (
        <div
          key={tile.key}
          className='bg-muted/20 rounded-lg border px-3 py-2.5'
        >
          <div className='text-muted-foreground truncate text-[10px] font-medium tracking-wider uppercase'>
            {tile.label}
          </div>
          <div
            className={
              tile.emphasis
                ? 'text-primary mt-1 truncate text-base font-semibold tabular-nums'
                : 'mt-1 truncate text-base font-semibold tabular-nums'
            }
          >
            {tile.value}
          </div>
        </div>
      ))}
    </div>
  )
}
