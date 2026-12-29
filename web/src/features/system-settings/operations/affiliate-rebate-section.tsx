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
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormLabel,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { formatTimestamp } from '@/lib/format'
import { Switch } from '@/components/ui/switch'

import {
  SettingsControlChildren,
  SettingsControlGroup,
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useUpdateOption } from '../hooks/use-update-option'

const AFF_WITHDRAW_METHODS = ['balance', 'alipay', 'wechat'] as const

type AffWithdrawMethod = (typeof AFF_WITHDRAW_METHODS)[number]

/** i18n labels of the withdrawal methods. */
const AFF_WITHDRAW_METHOD_LABELS: Record<AffWithdrawMethod, string> = {
  balance: 'Site balance',
  alipay: 'Alipay',
  wechat: 'WeChat',
}

const affiliateSchema = z.object({
  AffRebateEnabled: z.boolean(),
  AffRebateRatio: z.number().int().min(0).max(30),
  AffRebateFreezeDays: z.number().int().min(0).max(90),
  AffRebateRequirePaidInvitee: z.boolean(),
  AffRebateDailyCapQuota: z.number().int().min(0),
  AffWithdrawMinQuota: z.number().int().min(0),
  AffWithdrawMethods: z.string(),
})

type AffiliateFormValues = z.infer<typeof affiliateSchema>

export type AffiliateSectionSettings = AffiliateFormValues & {
  AffRebateEnabledAt: number
}

type AffiliateRebateSectionProps = {
  defaultValues: AffiliateSectionSettings
}

/** Administrator settings of the invitation rebate and withdrawal flow. */
export function AffiliateRebateSection(props: AffiliateRebateSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const { AffRebateEnabledAt, ...formDefaults } = props.defaultValues

  const form = useForm({
    resolver: zodResolver(affiliateSchema),
    defaultValues: formDefaults,
  })
  useResetForm(form, formDefaults)

  const onSubmit = async (data: AffiliateFormValues) => {
    const updates = Object.entries(data).filter(
      ([key, value]) => value !== formDefaults[key as keyof AffiliateFormValues]
    )
    for (const [key, value] of updates) {
      await updateOption.mutateAsync({ key, value })
    }
  }

  const enabledMethods = form.watch('AffWithdrawMethods').split(',')
  const toggleMethod = (method: AffWithdrawMethod, enabled: boolean) => {
    const next = AFF_WITHDRAW_METHODS.filter((candidate) =>
      candidate === method ? enabled : enabledMethods.includes(candidate)
    )
    form.setValue('AffWithdrawMethods', next.join(','), { shouldDirty: true })
  }

  return (
    <SettingsSection title={t('Invitation rebates')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
          />

          <SettingsControlGroup>
            <FormField
              control={form.control}
              name='AffRebateEnabled'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>{t('Enable consumption rebates')}</FormLabel>
                    <FormDescription>
                      {t(
                        'Rewards are computed from what each invitee actually consumes. Turning this on starts settlement from the current usage of existing invitees.'
                      )}
                    </FormDescription>
                  </SettingsSwitchContent>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </SettingsSwitchItem>
              )}
            />
            <FormField
              control={form.control}
              name='AffRebateRequirePaidInvitee'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>
                      {t('Require a successful top-up from the invitee')}
                    </FormLabel>
                    <FormDescription>
                      {t(
                        'Spending before an invitee’s first successful top-up is never rewarded.'
                      )}
                    </FormDescription>
                  </SettingsSwitchContent>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </SettingsSwitchItem>
              )}
            />

            <SettingsControlChildren className='grid gap-3 md:grid-cols-2'>
              <FormField
                control={form.control}
                name='AffRebateRatio'
                render={({ field }) => (
                  <div className='space-y-1.5'>
                    <FormLabel htmlFor='aff-rebate-ratio'>
                      {t('Rebate ratio (%)')}
                    </FormLabel>
                    <FormControl>
                      <Input
                        id='aff-rebate-ratio'
                        type='number'
                        min={0}
                        max={30}
                        value={field.value}
                        onChange={(event) =>
                          field.onChange(Number(event.target.value))
                        }
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Between 0 and 30. A ratio of 5–10% is recommended.'
                      )}
                    </FormDescription>
                  </div>
                )}
              />
              <FormField
                control={form.control}
                name='AffRebateFreezeDays'
                render={({ field }) => (
                  <div className='space-y-1.5'>
                    <FormLabel htmlFor='aff-rebate-freeze'>
                      {t('Freeze period (days)')}
                    </FormLabel>
                    <FormControl>
                      <Input
                        id='aff-rebate-freeze'
                        type='number'
                        min={0}
                        max={90}
                        value={field.value}
                        onChange={(event) =>
                          field.onChange(Number(event.target.value))
                        }
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'A rebate becomes withdrawable after this many days, so refunded usage can be deducted first.'
                      )}
                    </FormDescription>
                  </div>
                )}
              />
              <FormField
                control={form.control}
                name='AffRebateDailyCapQuota'
                render={({ field }) => (
                  <div className='space-y-1.5'>
                    <FormLabel htmlFor='aff-rebate-daily-cap'>
                      {t('Daily rebate cap (quota)')}
                    </FormLabel>
                    <FormControl>
                      <Input
                        id='aff-rebate-daily-cap'
                        type='number'
                        min={0}
                        value={field.value}
                        onChange={(event) =>
                          field.onChange(Number(event.target.value))
                        }
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Maximum rebate an inviter can earn per local day. 0 means unlimited.'
                      )}
                    </FormDescription>
                  </div>
                )}
              />
              <FormField
                control={form.control}
                name='AffWithdrawMinQuota'
                render={({ field }) => (
                  <div className='space-y-1.5'>
                    <FormLabel htmlFor='aff-withdraw-min'>
                      {t('Minimum withdrawal (quota)')}
                    </FormLabel>
                    <FormControl>
                      <Input
                        id='aff-withdraw-min'
                        type='number'
                        min={0}
                        value={field.value}
                        onChange={(event) =>
                          field.onChange(Number(event.target.value))
                        }
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Quota units. The default equals one US dollar; 0 falls back to that default.'
                      )}
                    </FormDescription>
                  </div>
                )}
              />
            </SettingsControlChildren>

            <div className='space-y-2'>
              <FormLabel>{t('Withdrawal methods')}</FormLabel>
              <FormDescription>
                {t(
                  'Methods offered to inviters. Turning all of them off closes withdrawals.'
                )}
              </FormDescription>
              <div className='grid gap-2 sm:grid-cols-3'>
                {AFF_WITHDRAW_METHODS.map((method) => (
                  <label
                    key={method}
                    className='flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs'
                  >
                    <span>{t(AFF_WITHDRAW_METHOD_LABELS[method])}</span>
                    <Switch
                      checked={enabledMethods.includes(method)}
                      onCheckedChange={(checked) =>
                        toggleMethod(method, checked)
                      }
                      aria-label={method}
                    />
                  </label>
                ))}
              </div>
            </div>

            <div className='bg-muted/30 space-y-1 rounded-lg border px-3 py-2'>
              <div className='text-xs font-medium'>
                {t('Settlement start time')}
              </div>
              <div className='text-muted-foreground text-xs tabular-nums'>
                {AffRebateEnabledAt > 0
                  ? formatTimestamp(AffRebateEnabledAt)
                  : t('Not started yet')}
              </div>
              <p className='text-muted-foreground text-[11px]'>
                {t(
                  'Managed automatically when the switch is first turned on. Invitees registered before it keep their earlier usage unrewarded.'
                )}
              </p>
            </div>
          </SettingsControlGroup>
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
