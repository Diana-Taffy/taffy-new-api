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
import { ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'

const REGION_NOTICE_I18N_KEY =
  'This site is an overseas relay service and is prohibited for users in Mainland China. Users in China please do not use this service.'

type RegionNoticeBannerProps = {
  className?: string
}

export function RegionNoticeBanner({ className }: RegionNoticeBannerProps) {
  const { t } = useTranslation()
  const message = t(REGION_NOTICE_I18N_KEY, {
    defaultValue:
      '本站禁止中国大陆用户使用，本站是海外中转站，中国地区用户请勿使用。',
  })

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <div
            role='status'
            aria-label={message}
            className={cn(
              'inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-full border border-amber-500/35 bg-amber-50/90 px-3 py-1 text-xs font-medium text-amber-900 shadow-xs backdrop-blur-md transition-colors dark:border-amber-400/30 dark:bg-amber-500/12 dark:text-amber-200',
              className
            )}
          >
            <ShieldAlert className='size-3.5 shrink-0 text-amber-600 dark:text-amber-400' />
            <span className='truncate'>{message}</span>
          </div>
        }
      />
      <TooltipContent side='bottom' className='max-w-sm text-xs'>
        {message}
      </TooltipContent>
    </Tooltip>
  )
}
