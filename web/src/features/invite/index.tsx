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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Wallet } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getAffPayoutAccount, getAffSummary } from './api'
import { InviteeTable } from './components/invitee-table'
import { InviteHero } from './components/invite-hero'
import { InviteLinkPanel } from './components/invite-link-panel'
import { InviteRulesCard } from './components/invite-rules-card'
import { InviteStats } from './components/invite-stats'
import { PayoutAccountDialog } from './components/payout-account-dialog'
import { RebateTable } from './components/rebate-table'
import { WithdrawalTable } from './components/withdrawal-table'
import { WithdrawDialog } from './components/withdraw-dialog'
import { AFF_QUERY_KEYS } from './constants'
import type { AffSummary } from './types'
import { requireServerSuccess } from '@/lib/server-error-message'

/** The invitation page: link, rules, ledgers and the withdrawal flow. */
export function Invite() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [withdrawOpen, setWithdrawOpen] = useState(false)
  const [payoutOpen, setPayoutOpen] = useState(false)

  const summaryQuery = useQuery({
    queryKey: AFF_QUERY_KEYS.summary,
    queryFn: async () => {
      const result = requireServerSuccess(await getAffSummary())
      return result.data ?? null
    },
  })

  const payoutQuery = useQuery({
    queryKey: AFF_QUERY_KEYS.payoutAccount,
    queryFn: async () => {
      const result = requireServerSuccess(await getAffPayoutAccount())
      return result.data ?? null
    },
  })

  const summary: AffSummary | null = summaryQuery.data ?? null
  const inviteLink =
    typeof window === 'undefined' || !summary
      ? ''
      : `${window.location.origin}/sign-up?aff=${summary.aff_code}`
  const canWithdraw =
    (summary?.available_quota ?? 0) > 0 &&
    (summary?.available_quota ?? 0) >= (summary?.min_withdraw_quota ?? 0) &&
    (summary?.withdraw_methods.length ?? 0) > 0

  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>{t('Invite & Earn')}</SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <div className='flex flex-wrap items-center gap-2'>
            <Button
              variant='outline'
              size='sm'
              onClick={() => setPayoutOpen(true)}
            >
              {t('Payout account')}
            </Button>
            <Button
              size='sm'
              onClick={() => setWithdrawOpen(true)}
              disabled={!canWithdraw}
            >
              <Wallet className='mr-1.5 size-3.5' />
              {t('Apply for withdrawal')}
            </Button>
          </div>
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <div className='flex h-full min-h-0 flex-col gap-3 overflow-auto pb-4'>
            <InviteHero summary={summary} loading={summaryQuery.isLoading} />

            <div className='grid gap-3 lg:grid-cols-2'>
              <InviteRulesCard summary={summary} />
              <InviteLinkPanel
                inviteLink={inviteLink}
                affCode={summary?.aff_code ?? ''}
                loading={summaryQuery.isLoading}
              />
            </div>

            <InviteStats summary={summary} loading={summaryQuery.isLoading} />

            <Tabs defaultValue='invitees' className='min-h-0'>
              <TabsList>
                <TabsTrigger value='invitees'>{t('Invitees')}</TabsTrigger>
                <TabsTrigger value='rebates'>{t('Rebate details')}</TabsTrigger>
                <TabsTrigger value='withdrawals'>
                  {t('Withdrawal history')}
                </TabsTrigger>
              </TabsList>
              <TabsContent value='invitees' className='pt-2'>
                <InviteeTable />
              </TabsContent>
              <TabsContent value='rebates' className='pt-2'>
                <RebateTable />
              </TabsContent>
              <TabsContent value='withdrawals' className='pt-2'>
                <WithdrawalTable />
              </TabsContent>
            </Tabs>
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <WithdrawDialog
        open={withdrawOpen}
        onOpenChange={setWithdrawOpen}
        summary={summary}
        payoutAccount={payoutQuery.data ?? null}
        onManagePayoutAccount={() => {
          setWithdrawOpen(false)
          setPayoutOpen(true)
        }}
        onSubmitted={() => {
          queryClient.invalidateQueries({ queryKey: AFF_QUERY_KEYS.summary })
        }}
      />

      <PayoutAccountDialog
        open={payoutOpen}
        onOpenChange={setPayoutOpen}
        initial={payoutQuery.data ?? null}
        coolingHours={summary?.payout_cooling_hours ?? 0}
        onSaved={() => {
          queryClient.invalidateQueries({ queryKey: AFF_QUERY_KEYS.summary })
        }}
      />
    </>
  )
}
