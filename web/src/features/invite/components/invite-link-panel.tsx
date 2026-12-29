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
import { Download, Link2 } from 'lucide-react'
import { QRCodeCanvas, QRCodeSVG } from 'qrcode.react'
import { useCallback, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { TitledCard } from '@/components/ui/titled-card'

interface InviteLinkPanelProps {
  inviteLink: string
  affCode: string
  loading: boolean
}

/** Invitation link, invitation code and a downloadable QR code. */
export function InviteLinkPanel(props: InviteLinkPanelProps) {
  const { t } = useTranslation()
  const canvasRef = useRef<HTMLDivElement | null>(null)

  const saveQrCode = useCallback(() => {
    const canvas = canvasRef.current?.querySelector('canvas')
    if (!canvas) return
    const link = document.createElement('a')
    link.download = `${props.affCode || 'invite'}-qrcode.png`
    link.href = canvas.toDataURL('image/png')
    link.click()
  }, [props.affCode])

  return (
    <TitledCard
      title={t('My invitation link')}
      description={t('Friends who register through this link become your invitees.')}
      icon={<Link2 />}
      iconTone='primary'
      disableHoverEffect
      titleClassName='text-sm sm:text-base'
      contentClassName='space-y-3'
    >
      {props.loading ? (
        <div className='space-y-2'>
          <Skeleton className='h-9 w-full' />
          <Skeleton className='h-9 w-40' />
        </div>
      ) : (
        <>
          <div className='flex items-center gap-2'>
            <Input
              value={props.inviteLink}
              readOnly
              aria-label={t('My invitation link')}
              className='border-muted bg-background/70 h-9 min-w-0 flex-1 font-mono text-xs'
            />
            <CopyButton
              value={props.inviteLink}
              variant='outline'
              className='bg-background h-9 shrink-0 px-2.5'
              iconClassName='size-4'
              tooltip={t('Copy invitation link')}
              aria-label={t('Copy invitation link')}
            />
          </div>

          <div className='flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between'>
            <div className='min-w-0'>
              <div className='text-muted-foreground text-[10px] font-medium tracking-wider uppercase'>
                {t('Invitation code')}
              </div>
              <div className='mt-1 flex items-center gap-2'>
                <span className='font-mono text-base font-semibold tracking-widest'>
                  {props.affCode}
                </span>
                <CopyButton
                  value={props.affCode}
                  variant='ghost'
                  className='size-7'
                  iconClassName='size-3.5'
                  tooltip={t('Copy invitation code')}
                  aria-label={t('Copy invitation code')}
                />
              </div>
            </div>

            <div className='flex items-center gap-3'>
              <div className='bg-white rounded-md p-1.5 ring-1 ring-black/5'>
                <QRCodeSVG value={props.inviteLink} size={84} level='M' />
              </div>
              <div className='flex flex-col gap-2'>
                <Button
                  variant='outline'
                  size='sm'
                  className='h-8'
                  onClick={saveQrCode}
                >
                  <Download className='mr-1.5 size-3.5' />
                  {t('Save QR code')}
                </Button>
              </div>
              {/* Hidden canvas used only to export a PNG of the same code. */}
              <div ref={canvasRef} className='hidden' aria-hidden='true'>
                <QRCodeCanvas value={props.inviteLink} size={512} level='M' />
              </div>
            </div>
          </div>
        </>
      )}
    </TitledCard>
  )
}
