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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { formatQuota, formatTimestamp } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  approveAdminWithdrawal,
  markAdminWithdrawalPaid,
  rejectAdminWithdrawal,
} from '@/features/invite/api'
import {
  AFF_QUERY_KEYS,
  WITHDRAWAL_STATUS_LABELS,
  WITHDRAW_METHOD_LABELS,
} from '@/features/invite/constants'
import { parsePayoutSnapshot } from '@/features/invite/lib/payout-snapshot'
import type { AdminWithdrawal } from '@/features/invite/types'
import { QRCodeSVG } from 'qrcode.react'

type ReviewAction = 'approve' | 'paid' | 'reject'

interface ReviewCopy {
  title: string
  desc: string
  confirmText: string
}

type ReviewTranslator = (key: string) => string

/**
 * Copy of the final confirmation for one review action. Balance withdrawals are
 * converted into site quota, which must never be worded as a payout.
 */
function reviewCopy(
  action: ReviewAction,
  isBalance: boolean,
  t: ReviewTranslator
): ReviewCopy {
  switch (action) {
    case 'reject':
      return {
        title: t('Reject this withdrawal?'),
        desc: t('The amount is refunded to the inviter’s rebate balance.'),
        confirmText: t('Reject'),
      }
    case 'paid':
      return {
        title: t('Mark this withdrawal as paid?'),
        desc: t(
          'Record the payout reference. The amount has already left the platform.'
        ),
        confirmText: t('Mark as paid'),
      }
    case 'approve':
      return isBalance
        ? {
            title: t('Convert this reward into site balance?'),
            desc: t('The inviter’s wallet is credited in the same step.'),
            confirmText: t('Convert to balance'),
          }
        : {
            title: t('Approve this withdrawal?'),
            desc: t('The inviter can then be paid out manually.'),
            confirmText: t('Approve'),
          }
  }
}

interface WithdrawalReviewDialogProps {
  withdrawal: AdminWithdrawal | null
  onOpenChange: (open: boolean) => void
  onReviewed: () => void
}

/** Detail view and review actions of one withdrawal request. */
export function WithdrawalReviewDialog(props: WithdrawalReviewDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [action, setAction] = useState<ReviewAction | null>(null)
  const [remark, setRemark] = useState('')

  const withdrawal = props.withdrawal
  const payout = parsePayoutSnapshot(withdrawal?.payout_snapshot ?? '')
  const isBalance = withdrawal?.method === 'balance'

  const mutation = useMutation({
    mutationFn: async (reviewAction: ReviewAction) => {
      if (!withdrawal) throw new Error('missing withdrawal')
      switch (reviewAction) {
        case 'approve':
          return requireServerSuccess(
            await approveAdminWithdrawal(withdrawal.id)
          )
        case 'paid':
          return requireServerSuccess(
            await markAdminWithdrawalPaid(withdrawal.id, remark.trim())
          )
        case 'reject':
          return requireServerSuccess(
            await rejectAdminWithdrawal(withdrawal.id, remark.trim())
          )
      }
    },
    onSuccess: () => {
      queryClient.invalidateQueries({
        queryKey: AFF_QUERY_KEYS.adminWithdrawals,
      })
      toast.success(t('Withdrawal updated'))
      setAction(null)
      setRemark('')
      props.onReviewed()
      props.onOpenChange(false)
    },
    onError: (error: Error) => {
      handleServerError(error, t('Failed to update the withdrawal'))
    },
  })

  const openConfirm = (nextAction: ReviewAction) => {
    setRemark('')
    setAction(nextAction)
  }

  const confirmDisabled =
    (action === 'paid' || action === 'reject') && remark.trim() === ''
  const copy = action === null ? null : reviewCopy(action, isBalance, t)

  return (
    <>
      <Dialog
        open={withdrawal !== null}
        onOpenChange={props.onOpenChange}
        title={t('Withdrawal review')}
        description={
          withdrawal
            ? `#${withdrawal.id} · ${withdrawal.username || `#${withdrawal.user_id}`}`
            : undefined
        }
        contentClassName='sm:max-w-lg'
        bodyClassName='space-y-4'
        footer={
          withdrawal ? (
            <div className='flex flex-wrap items-center justify-end gap-2'>
              {(withdrawal.status === 'pending' ||
                withdrawal.status === 'approved') && (
                <Button
                  variant='outline'
                  onClick={() => openConfirm('reject')}
                >
                  {t('Reject')}
                </Button>
              )}
              {withdrawal.status === 'pending' && (
                <Button onClick={() => openConfirm('approve')}>
                  {isBalance ? t('Convert to balance') : t('Approve')}
                </Button>
              )}
              {withdrawal.status === 'approved' && !isBalance && (
                <Button onClick={() => openConfirm('paid')}>
                  {t('Mark as paid')}
                </Button>
              )}
            </div>
          ) : null
        }
      >
        {withdrawal ? (
          <div className='space-y-4'>
            <div className='grid grid-cols-2 gap-3 text-xs'>
              <div>
                <div className='text-muted-foreground text-[11px]'>
                  {t('Amount')}
                </div>
                <div className='mt-0.5 font-semibold tabular-nums'>
                  {formatQuota(withdrawal.quota)}
                </div>
              </div>
              <div>
                <div className='text-muted-foreground text-[11px]'>
                  {t('Withdrawal method')}
                </div>
                <div className='mt-0.5 font-medium'>
                  {t(WITHDRAW_METHOD_LABELS[withdrawal.method])}
                </div>
              </div>
              <div>
                <div className='text-muted-foreground text-[11px]'>
                  {t('Status')}
                </div>
                <div className='mt-0.5'>
                  <Badge variant='secondary'>
                    {t(WITHDRAWAL_STATUS_LABELS[withdrawal.status])}
                  </Badge>
                </div>
              </div>
              <div>
                <div className='text-muted-foreground text-[11px]'>
                  {t('Applied at')}
                </div>
                <div className='mt-0.5 tabular-nums'>
                  {formatTimestamp(withdrawal.created_at)}
                </div>
              </div>
            </div>

            {withdrawal.admin_remark ? (
              <div className='rounded-lg border p-3'>
                <div className='text-muted-foreground text-[11px]'>
                  {t('Review note')}
                </div>
                <p className='mt-1 text-xs break-words'>
                  {withdrawal.admin_remark}
                </p>
              </div>
            ) : null}

            {isBalance ? (
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Approving a balance withdrawal credits the site balance immediately; it is not an external payout.'
                )}
              </p>
            ) : (
              <div className='flex items-start gap-3 rounded-lg border p-3'>
                <div className='rounded-md bg-white p-1.5 ring-1 ring-black/5'>
                  {payout.code ? (
                    <QRCodeSVG value={payout.code} size={96} level='M' />
                  ) : (
                    <div className='text-muted-foreground flex size-24 items-center justify-center text-[10px]'>
                      {t('No payment code')}
                    </div>
                  )}
                </div>
                <div className='min-w-0 space-y-1 text-xs'>
                  <div>
                    <span className='text-muted-foreground'>
                      {t('Account real name')}:{' '}
                    </span>
                    <span className='font-medium'>{payout.name || '-'}</span>
                  </div>
                  <div className='text-muted-foreground font-mono text-[10px] break-all'>
                    {payout.code || '-'}
                  </div>
                  <p className='text-muted-foreground text-[11px]'>
                    {t(
                      'Scan the code to pay out, then mark the request as paid with the transfer reference.'
                    )}
                  </p>
                </div>
              </div>
            )}
          </div>
        ) : null}
      </Dialog>

      <ConfirmDialog
        open={action !== null}
        onOpenChange={(open) => {
          if (!open) setAction(null)
        }}
        title={copy?.title ?? ''}
        desc={copy?.desc ?? ''}
        confirmText={copy?.confirmText ?? ''}
        destructive={action === 'reject'}
        isLoading={mutation.isPending}
        disabled={confirmDisabled}
        handleConfirm={() => {
          if (action) mutation.mutate(action)
        }}
      >
        {action === 'paid' || action === 'reject' ? (
          <div className='space-y-1.5'>
            <Label htmlFor='aff-review-remark' className='text-xs'>
              {action === 'paid'
                ? t('Transfer reference')
                : t('Rejection reason')}
            </Label>
            <Input
              id='aff-review-remark'
              value={remark}
              maxLength={255}
              onChange={(event) => setRemark(event.target.value)}
            />
          </div>
        ) : null}
      </ConfirmDialog>
    </>
  )
}
