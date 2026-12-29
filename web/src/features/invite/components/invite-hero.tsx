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
import type { ReactNode } from 'react'
import { Gift, Link2, Sparkles, UserPlus } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Card, CardContent } from '@/components/ui/card'
import { IconBadge } from '@/components/ui/icon-badge'
import { Skeleton } from '@/components/ui/skeleton'

import type { AffSummary } from '../types'

interface InviteHeroProps {
  summary: AffSummary | null
  loading: boolean
}

/** Three-step illustration of how an invitation turns into a rebate. */
const STEP_ICONS: ReactNode[] = [
  <Link2 key='share' />,
  <UserPlus key='register' />,
  <Sparkles key='consume' />,
]

export function InviteHero(props: InviteHeroProps) {
  const { t } = useTranslation()

  if (props.loading) {
    return (
      <Card className='bg-muted/20 py-0' data-card-hover='false'>
        <CardContent className='space-y-3 p-4 sm:p-6'>
          <Skeleton className='h-4 w-24' />
          <Skeleton className='h-8 w-72' />
          <Skeleton className='h-4 w-full max-w-xl' />
          <div className='grid gap-2 sm:grid-cols-3'>
            <Skeleton className='h-12 rounded-lg' />
            <Skeleton className='h-12 rounded-lg' />
            <Skeleton className='h-12 rounded-lg' />
          </div>
        </CardContent>
      </Card>
    )
  }

  const ratio = props.summary?.rebate_ratio ?? 0
  const enabled = props.summary?.rebate_enabled ?? false
  const freezeDays = props.summary?.freeze_days ?? 0
  const requirePaidInvitee = props.summary?.require_paid_invitee ?? false

  const steps = [
    t('Send your invitation link to a friend'),
    t('Your friend registers with the code'),
    t('You earn {{ratio}}% of what they spend', { ratio }),
  ]

  return (
    <Card
      data-card-hover='false'
      className='border-primary/20 from-primary/10 via-primary/5 to-background overflow-hidden bg-gradient-to-br py-0'
    >
      <CardContent className='relative p-4 sm:p-6'>
        <div className='flex flex-wrap items-center gap-2'>
          <IconBadge tone='primary' size='sm'>
            <Gift />
          </IconBadge>
          <span className='text-primary text-xs font-semibold tracking-wider uppercase'>
            {t('Invite & Earn')}
          </span>
        </div>

        <h2 className='mt-3 text-lg font-semibold text-balance sm:text-2xl'>
          {enabled
            ? t('Share with friends and earn {{ratio}}% of their spending', {
                ratio,
              })
            : t('Invite friends and earn rewards on their spending')}
        </h2>

        <p className='text-muted-foreground mt-2 max-w-2xl text-xs sm:text-sm'>
          {enabled
            ? t(
                'Rebates accrue from your friends’ actual usage, stay frozen for {{days}} days, and can be withdrawn after review.',
                { days: freezeDays }
              )
            : t(
                'The administrator has not enabled consumption rebates yet. Your invitation link still records the relationship.'
              )}
        </p>
        {enabled && requirePaidInvitee ? (
          <p className='text-muted-foreground mt-1 max-w-2xl text-xs'>
            {t(
              'Only spending after your friend completes a successful top-up is rewarded.'
            )}
          </p>
        ) : null}

        <div className='mt-4 grid gap-2 sm:grid-cols-3'>
          {steps.map((label, index) => (
            <div
              key={label}
              className='bg-background/70 border-border/60 flex items-center gap-2.5 rounded-lg border px-3 py-2'
            >
              <IconBadge tone='primary' size='sm'>
                {STEP_ICONS[index]}
              </IconBadge>
              <span className='text-muted-foreground min-w-0 text-xs'>
                <span className='text-foreground mr-1 font-semibold tabular-nums'>
                  {String(index + 1).padStart(2, '0')}
                </span>
                {label}
              </span>
            </div>
          ))}
        </div>
      </CardContent>
    </Card>
  )
}
