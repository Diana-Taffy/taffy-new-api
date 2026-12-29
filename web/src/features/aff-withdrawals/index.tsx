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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import type { AdminWithdrawal } from '@/features/invite/types'

import { RebatesTable } from './components/rebates-table'
import { WithdrawalReviewDialog } from './components/withdrawal-review-dialog'
import { WithdrawalsTable } from './components/withdrawals-table'

/** Admin page for reviewing withdrawal requests and auditing rebates. */
export function AffWithdrawals() {
  const { t } = useTranslation()
  const [review, setReview] = useState<AdminWithdrawal | null>(null)
  const [refreshToken, setRefreshToken] = useState(0)

  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('Withdrawal review')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Content>
          <div className='flex h-full min-h-0 flex-col gap-3 overflow-auto pb-4'>
            <Tabs defaultValue='withdrawals'>
              <TabsList>
                <TabsTrigger value='withdrawals'>
                  {t('Withdrawal requests')}
                </TabsTrigger>
                <TabsTrigger value='rebates'>{t('Rebate ledger')}</TabsTrigger>
              </TabsList>
              <TabsContent value='withdrawals' className='pt-2'>
                <WithdrawalsTable
                  refreshToken={refreshToken}
                  onReview={setReview}
                />
              </TabsContent>
              <TabsContent value='rebates' className='pt-2'>
                <RebatesTable />
              </TabsContent>
            </Tabs>
          </div>
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <WithdrawalReviewDialog
        withdrawal={review}
        onOpenChange={(open) => {
          if (!open) setReview(null)
        }}
        onReviewed={() => setRefreshToken((previous) => previous + 1)}
      />
    </>
  )
}
