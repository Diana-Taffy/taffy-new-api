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
import { Loader2, Upload } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import {
  SecureVerificationDialog,
  useSecureVerification,
} from '@/features/auth/secure-verification'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import { saveAffPayoutAccount } from '../api'
import { AFF_QUERY_KEYS, validatePayoutContent } from '../constants'
import { QrDecodeError, decodeQrImageFile } from '../lib/qr-decode'
import type { AffPayoutAccount, AffPayoutAccountPayload } from '../types'

type PayoutMethod = 'alipay' | 'wechat'

interface PayoutAccountDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  initial: AffPayoutAccount | null
  /** Hours a changed account stays locked; 0 hides the cooling-down copy. */
  coolingHours?: number
  onSaved?: (account: AffPayoutAccount) => void
}

/** Dialog that binds the Alipay and WeChat payment codes of the current user. */
export function PayoutAccountDialog(props: PayoutAccountDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const verification = useSecureVerification()

  const [alipayQrContent, setAlipayQrContent] = useState(
    props.initial?.alipay_qr_content ?? ''
  )
  const [alipayName, setAlipayName] = useState(props.initial?.alipay_name ?? '')
  const [wechatQrContent, setWechatQrContent] = useState(
    props.initial?.wechat_qr_content ?? ''
  )
  const [wechatName, setWechatName] = useState(props.initial?.wechat_name ?? '')
  const [decoding, setDecoding] = useState<PayoutMethod | null>(null)
  const [methodError, setMethodError] = useState<Record<string, string>>({})

  // Reopening the dialog must show the account stored on the server, not the
  // values left over from a previous edit session.
  useEffect(() => {
    if (!props.open) return
    setAlipayQrContent(props.initial?.alipay_qr_content ?? '')
    setAlipayName(props.initial?.alipay_name ?? '')
    setWechatQrContent(props.initial?.wechat_qr_content ?? '')
    setWechatName(props.initial?.wechat_name ?? '')
    setMethodError({})
  }, [props.open, props.initial])

  const saveMutation = useMutation({
    mutationFn: async (payload: AffPayoutAccountPayload) => {
      const proof = await verification.requestVerification({
        scope: 'aff.payout_account.update',
        title: t('Verify to change your payout account'),
        description:
          (props.coolingHours ?? 0) > 0
            ? t(
                'Use one of your sign-in factors to confirm this change. The new account can be used for withdrawals {{hours}} hours later.',
                { hours: props.coolingHours }
              )
            : t('Use one of your sign-in factors to confirm this change.'),
      })
      if (!proof) {
        return null
      }
      const result = requireServerSuccess(
        await saveAffPayoutAccount(payload, proof.proof_token)
      )
      return result.data ?? null
    },
    onSuccess: (account) => {
      if (!account) return
      queryClient.invalidateQueries({ queryKey: AFF_QUERY_KEYS.payoutAccount })
      toast.success(t('Payout account saved'))
      props.onSaved?.(account)
      props.onOpenChange(false)
    },
    onError: (error: Error) => {
      handleServerError(error, t('Failed to save the payout account'))
    },
  })

  const handleUpload = async (method: PayoutMethod, file: File | undefined) => {
    if (!file) return
    setDecoding(method)
    setMethodError((previous) => ({ ...previous, [method]: '' }))
    try {
      const content = await decodeQrImageFile(file)
      const invalidKey = validatePayoutContent(method, content)
      if (invalidKey) {
        setMethodError((previous) => ({
          ...previous,
          [method]: t(invalidKey),
        }))
        return
      }
      if (method === 'alipay') {
        setAlipayQrContent(content)
      } else {
        setWechatQrContent(content)
      }
    } catch (error) {
      const reason = error instanceof QrDecodeError ? error.reason : 'unreadable'
      setMethodError((previous) => ({
        ...previous,
        [method]:
          reason === 'no-code'
            ? t('No QR code found in the image. Upload a clearer screenshot.')
            : t('The image could not be read. Upload a PNG or JPG screenshot.'),
      }))
    } finally {
      setDecoding(null)
    }
  }

  const handleConfirm = () => {
    const errors: Record<string, string> = {}
    const alipayContent = alipayQrContent.trim()
    const wechatContent = wechatQrContent.trim()
    if (alipayContent !== '') {
      const key = validatePayoutContent('alipay', alipayContent)
      if (key) errors.alipay = t(key)
      if (alipayName.trim() === '') {
        errors.alipayName = t('Enter the real name of the Alipay account')
      }
    }
    if (wechatContent !== '') {
      const key = validatePayoutContent('wechat', wechatContent)
      if (key) errors.wechat = t(key)
      if (wechatName.trim() === '') {
        errors.wechatName = t('Enter the real name of the WeChat account')
      }
    }
    if (alipayContent === '' && wechatContent === '') {
      errors.alipay = t('Bind at least one payout account')
    }
    setMethodError(errors)
    if (Object.keys(errors).length > 0) return

    saveMutation.mutate({
      alipay_qr_content: alipayContent,
      alipay_name: alipayContent === '' ? '' : alipayName.trim(),
      wechat_qr_content: wechatContent,
      wechat_name: wechatContent === '' ? '' : wechatName.trim(),
    })
  }

  const saving = saveMutation.isPending

  return (
    <>
      <Dialog
        open={props.open}
        onOpenChange={props.onOpenChange}
        title={t('Payout account')}
        description={t(
          'Only the decoded payment code text is stored. The image itself never leaves your browser.'
        )}
        contentClassName='sm:max-w-xl'
        bodyClassName='space-y-5'
        footer={
          <>
            <Button
              variant='outline'
              onClick={() => props.onOpenChange(false)}
              disabled={saving}
            >
              {t('Cancel')}
            </Button>
            <Button onClick={handleConfirm} disabled={saving}>
              {saving && <Loader2 className='mr-2 size-4 animate-spin' />}
              {t('Save payout account')}
            </Button>
          </>
        }
      >
        <PayoutMethodFields
          coolingHours={props.coolingHours ?? 0}
          method='alipay'
          label={t('Alipay')}
          prefixHint='https://qr.alipay.com/'
          content={alipayQrContent}
          name={alipayName}
          contentError={methodError.alipay}
          nameError={methodError.alipayName}
          decoding={decoding === 'alipay'}
          onContentChange={setAlipayQrContent}
          onNameChange={setAlipayName}
          onUpload={(file) => void handleUpload('alipay', file)}
        />
        <PayoutMethodFields
          coolingHours={props.coolingHours ?? 0}
          method='wechat'
          label={t('WeChat')}
          prefixHint='wxp://'
          content={wechatQrContent}
          name={wechatName}
          contentError={methodError.wechat}
          nameError={methodError.wechatName}
          decoding={decoding === 'wechat'}
          onContentChange={setWechatQrContent}
          onNameChange={setWechatName}
          onUpload={(file) => void handleUpload('wechat', file)}
        />
      </Dialog>
      <SecureVerificationDialog {...verification.dialogProps} />
    </>
  )
}

interface PayoutMethodFieldsProps {
  coolingHours: number
  method: PayoutMethod
  label: string
  prefixHint: string
  content: string
  name: string
  contentError?: string
  nameError?: string
  decoding: boolean
  onContentChange: (value: string) => void
  onNameChange: (value: string) => void
  onUpload: (file: File | undefined) => void
}

function PayoutMethodFields(props: PayoutMethodFieldsProps) {
  const { t } = useTranslation()
  const uploadId = `${props.method}-qr-upload`

  return (
    <section className='space-y-2.5 rounded-lg border p-3'>
      <div className='flex items-center justify-between gap-2'>
        <h3 className='text-sm font-semibold'>{props.label}</h3>
        <span className='text-muted-foreground font-mono text-[10px]'>
          {props.prefixHint}
        </span>
      </div>

      <div className='flex flex-wrap items-center gap-2'>
        <Label
          htmlFor={uploadId}
          className='border-input hover:bg-accent inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium'
        >
          {props.decoding ? (
            <Loader2 className='size-3.5 animate-spin' />
          ) : (
            <Upload className='size-3.5' />
          )}
          {t('Upload QR image')}
        </Label>
        <Input
          id={uploadId}
          type='file'
          accept='image/png,image/jpeg,image/webp'
          className='hidden'
          onChange={(event) => {
            props.onUpload(event.target.files?.[0])
            event.target.value = ''
          }}
        />
        <span className='text-muted-foreground text-[11px]'>
          {t('The code is decoded locally, then only the text is sent.')}
        </span>
      </div>

      <div className='space-y-1'>
        <Label
          htmlFor={`${props.method}-qr-content`}
          className='text-muted-foreground text-[11px]'
        >
          {t('Or paste the payment code content')}
        </Label>
        <Textarea
          id={`${props.method}-qr-content`}
          value={props.content}
          rows={2}
          placeholder={props.prefixHint}
          onChange={(event) => props.onContentChange(event.target.value)}
          className='font-mono text-xs'
        />
        {props.contentError ? (
          <p className='text-destructive text-xs'>{props.contentError}</p>
        ) : null}
      </div>

      <div className='space-y-1'>
        <Label
          htmlFor={`${props.method}-name`}
          className='text-muted-foreground text-[11px]'
        >
          {t('Account real name')}
        </Label>
        <Input
          id={`${props.method}-name`}
          value={props.name}
          maxLength={64}
          onChange={(event) => props.onNameChange(event.target.value)}
          className='h-8 text-xs'
        />
        {props.nameError ? (
          <p className='text-destructive text-xs'>{props.nameError}</p>
        ) : null}
      </div>
      {props.coolingHours > 0 ? (
        <p className='text-muted-foreground text-[11px]'>
          {t('Changing this starts a {{hours}}-hour cooling-down period.', {
            hours: props.coolingHours,
          })}
        </p>
      ) : (
        <p className='text-muted-foreground text-[11px]'>
          {t('Changing this takes effect immediately.')}
        </p>
      )}
    </section>
  )
}
