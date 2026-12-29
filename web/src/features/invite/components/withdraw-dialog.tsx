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
import { Loader2 } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { handleServerError } from '@/lib/handle-server-error'
import {
  formatQuota,
  parseQuotaFromDollars,
  quotaUnitsToDollars,
} from '@/lib/format'
import {
  getServerErrorSources,
  getServerErrorStatus,
  getServerMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import { createAffWithdrawal } from '../api'
import { AFF_QUERY_KEYS, WITHDRAW_METHOD_LABELS } from '../constants'
import type {
  AffPayoutAccount,
  AffSummary,
  WithdrawalMethod,
} from '../types'

interface WithdrawDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  summary: AffSummary | null
  payoutAccount: AffPayoutAccount | null
  onManagePayoutAccount: () => void
  onSubmitted: () => void
}

/** Apply for a withdrawal of the available rebate balance. */
export function WithdrawDialog(props: WithdrawDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const enabledMethods = (props.summary?.withdraw_methods ?? []).filter(
    (method): method is WithdrawalMethod =>
      method === 'balance' || method === 'alipay' || method === 'wechat'
  )
  const availableQuota = props.summary?.available_quota ?? 0
  const minimumQuota = props.summary?.min_withdraw_quota ?? 0

  const [method, setMethod] = useState<WithdrawalMethod>(
    enabledMethods[0] ?? 'balance'
  )
  const [amount, setAmount] = useState(0)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!props.open) return
    setMethod(enabledMethods[0] ?? 'balance')
    setAmount(quotaUnitsToDollars(Math.max(minimumQuota, 0)))
    setError(null)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.open, minimumQuota, enabledMethods.length])

  const mutation = useMutation({
    mutationFn: async (quota: number) =>
      requireServerSuccess(
        await createAffWithdrawal({ method, quota })
      ),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: AFF_QUERY_KEYS.summary })
      queryClient.invalidateQueries({ queryKey: AFF_QUERY_KEYS.withdrawals })
      toast.success(t('Withdrawal request submitted'))
      props.onSubmitted()
      props.onOpenChange(false)
    },
    onError: (mutationError: Error) => {
      // A throttled submit can return an empty body, in which case the generic
      // handler would surface the raw HTTP status. Explain the wait instead and
      // keep the server text whenever the body actually carries one.
      const hasServerText = getServerErrorSources(mutationError).some((source) =>
        Boolean(getServerMessage(source))
      )
      if (getServerErrorStatus(mutationError) === 429 && !hasServerText) {
        toast.error(t('Too many attempts. Please try again later.'))
        return
      }
      handleServerError(mutationError, t('Failed to submit the withdrawal'))
    },
  })

  const quota = parseQuotaFromDollars(amount)
  const boundContentByMethod: Record<string, string> = {
    balance: '',
    alipay: props.payoutAccount?.alipay_qr_content ?? '',
    wechat: props.payoutAccount?.wechat_qr_content ?? '',
  }
  const boundNameByMethod: Record<string, string> = {
    balance: '',
    alipay: props.payoutAccount?.alipay_name ?? '',
    wechat: props.payoutAccount?.wechat_name ?? '',
  }
  const boundContent = boundContentByMethod[method] ?? ''
  const boundName = boundNameByMethod[method] ?? ''
  const coolingDownSeconds = props.payoutAccount?.cooling_down_seconds ?? 0
  const needsPayoutAccount = method !== 'balance' && boundContent === ''
  // Only external payout methods are blocked by the cooling-down period; a
  // balance conversion never touches the stored payment code.
  const coolingDown =
    (method === 'alipay' || method === 'wechat') && coolingDownSeconds > 0
  const coolingHoursRaw = Math.floor(coolingDownSeconds / 3600)
  const coolingMinutesRaw = Math.ceil((coolingDownSeconds % 3600) / 60)
  const coolingHours =
    coolingMinutesRaw === 60 ? coolingHoursRaw + 1 : coolingHoursRaw
  const coolingMinutes = coolingMinutesRaw === 60 ? 0 : coolingMinutesRaw
  const coolingMessage = t(
    'The payout account was changed recently. Withdrawals unlock in {{hours}} hours {{minutes}} minutes.',
    { hours: coolingHours, minutes: coolingMinutes }
  )

  const validate = (): string | null => {
    if (availableQuota <= 0) {
      return t('There is no withdrawable balance yet.')
    }
    if (!Number.isFinite(amount) || quota <= 0) {
      return t('Enter a withdrawal amount')
    }
    if (quota < minimumQuota) {
      return t('The withdrawal amount is below the minimum.')
    }
    if (quota > availableQuota) {
      return t('The withdrawal amount exceeds the available balance.')
    }
    if (needsPayoutAccount) {
      return t('Add a payout account before using this withdrawal method.')
    }
    if (coolingDown) {
      return coolingMessage
    }
    return null
  }

  const handleConfirm = () => {
    const validationError = validate()
    setError(validationError)
    if (validationError) return
    mutation.mutate(quota)
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Apply for withdrawal')}
      description={t(
        'Withdrawals are reviewed by an administrator. The amount is deducted from your rebate balance immediately and refunded if the request is rejected.'
      )}
      contentClassName='sm:max-w-lg'
      bodyClassName='space-y-4'
      footer={
        <>
          <Button
            variant='outline'
            onClick={() => props.onOpenChange(false)}
            disabled={mutation.isPending}
          >
            {t('Cancel')}
          </Button>
          <Button
            onClick={handleConfirm}
            disabled={mutation.isPending || coolingDown}
          >
            {mutation.isPending && (
              <Loader2 className='mr-2 size-4 animate-spin' />
            )}
            {t('Submit request')}
          </Button>
        </>
      }
    >
      <div className='space-y-1.5'>
        <div className='text-muted-foreground text-[11px] font-medium tracking-wider uppercase'>
          {t('Withdrawable')}
        </div>
        <div className='text-xl font-semibold tabular-nums'>
          {formatQuota(availableQuota)}
        </div>
        <p className='text-muted-foreground text-xs'>
          {t('Minimum withdrawal: {{amount}}', {
            amount: formatQuota(minimumQuota),
          })}
        </p>
      </div>

      <div className='space-y-2'>
        <Label htmlFor='aff-withdraw-amount' className='text-xs'>
          {t('Withdrawal amount')}
        </Label>
        <Input
          id='aff-withdraw-amount'
          type='number'
          min={0}
          step='any'
          value={amount}
          onChange={(event) => setAmount(Number(event.target.value))}
          className='font-mono'
        />
        <p className='text-muted-foreground text-xs'>
          = {formatQuota(quota)}
        </p>
        {coolingDown ? (
          <p role='status' className='text-warning text-xs'>
            {coolingMessage}
          </p>
        ) : null}
      </div>

      <fieldset className='space-y-2'>
        <legend className='text-xs font-medium'>{t('Withdrawal method')}</legend>
        <RadioGroup
          value={method}
          onValueChange={(value) => {
            if (value === 'balance' || value === 'alipay' || value === 'wechat') {
              setMethod(value)
              setError(null)
            }
          }}
          className='gap-2'
        >
          {enabledMethods.map((enabledMethod) => (
            <Label
              key={enabledMethod}
              htmlFor={`aff-withdraw-method-${enabledMethod}`}
              className={cn(
                'flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-xs',
                method === enabledMethod && 'border-primary bg-primary/5'
              )}
            >
              <RadioGroupItem
                id={`aff-withdraw-method-${enabledMethod}`}
                value={enabledMethod}
              />
              <span className='font-medium'>
                {t(WITHDRAW_METHOD_LABELS[enabledMethod])}
              </span>
              <span className='text-muted-foreground ms-auto text-[11px]'>
                {enabledMethod === 'balance'
                  ? t('Converted into site balance after approval')
                  : t('Paid out manually after review')}
              </span>
            </Label>
          ))}
        </RadioGroup>
      </fieldset>

      {method !== 'balance' ? (
        <section className='space-y-2 rounded-lg border p-3'>
          <div className='flex items-center justify-between gap-2'>
            <span className='text-xs font-medium'>{t('Payout account')}</span>
            <Button
              variant='outline'
              size='sm'
              className='h-7 text-xs'
              onClick={props.onManagePayoutAccount}
            >
              {boundContent === ''
                ? t('Bind payout account')
                : t('Change payout account')}
            </Button>
          </div>
          {boundContent === '' ? (
            <p className='text-muted-foreground text-xs'>
              {t('Add a payout account before using this withdrawal method.')}
            </p>
          ) : (
            <div className='flex items-center gap-3'>
              <div className='rounded-md bg-white p-1.5 ring-1 ring-black/5'>
                <QRCodeSVG value={boundContent} size={72} level='M' />
              </div>
              <div className='min-w-0 space-y-1'>
                <div className='truncate text-xs font-medium'>{boundName}</div>
                <div className='text-muted-foreground font-mono text-[10px] break-all'>
                  {boundContent.slice(0, 42)}
                  {boundContent.length > 42 ? '…' : ''}
                </div>
                {coolingDown ? null : (
                  <p className='text-muted-foreground text-[11px]'>
                    {t('The payout account is ready to use.')}
                  </p>
                )}
              </div>
            </div>
          )}
        </section>
      ) : null}

      {error ? <p className='text-destructive text-xs'>{error}</p> : null}
    </Dialog>
  )
}
