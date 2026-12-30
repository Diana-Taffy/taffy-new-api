import { Gift, Plus, Sparkles, Trash2 } from 'lucide-react'
import * as React from 'react'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

export interface TopUpBonusTierConfig {
  min_amount: number
  rate: number
}

export interface TopUpBonusPresetConfig {
  amount: number
  label?: string
}

export interface TopUpBonusSettingValue {
  enabled: boolean
  title: string
  badge_text: string
  sub_badge_text: string
  description: string
  footer_note: string
  start_time: number
  end_time: number
  threshold_mode: 'gt' | 'gte'
  max_pay_amount: number
  max_bonus_amount: number
  applicable_providers: string[]
  tiers: TopUpBonusTierConfig[]
  presets: TopUpBonusPresetConfig[]
  show_recent_ticker: boolean
}

export const DEFAULT_TOPUP_BONUS_VALUE: TopUpBonusSettingValue = {
  enabled: false,
  title: '限时充值返利：单笔实付大于 ¥100 最高立赠 +8% 额度！',
  badge_text: '限时充值返利',
  sub_badge_text: '在线支付回调自动赠送到钱包',
  description:
    '单笔在线充值实付金额达标后，付款完成回调时系统自动额外加赠对应比例额度直接打入钱包余额，无需兑换码或人工申请。',
  footer_note: '',
  start_time: 0,
  end_time: 0,
  threshold_mode: 'gt',
  max_pay_amount: 0,
  max_bonus_amount: 0,
  applicable_providers: ['epay'],
  tiers: [
    { min_amount: 100, rate: 0.05 },
    { min_amount: 300, rate: 0.06 },
    { min_amount: 500, rate: 0.08 },
  ],
  presets: [
    { amount: 108, label: '开门红' },
    { amount: 200, label: '双喜临门' },
    { amount: 500, label: '五福临门' },
    { amount: 666, label: '六六大顺' },
    { amount: 888, label: '八方来财' },
    { amount: 1000, label: '满血鸿运' },
  ],
  show_recent_ticker: true,
}

const PROVIDER_OPTIONS = [
  { id: 'epay', label: '易支付 (Epay)', desc: '支付宝 / 微信等易支付通道' },
  { id: 'stripe', label: 'Stripe', desc: '信用卡 / Apple Pay / Google Pay' },
  { id: 'waffo', label: 'Waffo', desc: 'Waffo 全球支付通道' },
  {
    id: 'waffo_pancake',
    label: 'Waffo Pancake',
    desc: 'Waffo Pancake 收银台通道',
  },
] as const

export function parseTopUpBonusSetting(raw: string): TopUpBonusSettingValue {
  if (!raw || !raw.trim()) {
    return {
      ...DEFAULT_TOPUP_BONUS_VALUE,
      applicable_providers: [...DEFAULT_TOPUP_BONUS_VALUE.applicable_providers],
      tiers: DEFAULT_TOPUP_BONUS_VALUE.tiers.map((t) => ({ ...t })),
      presets: DEFAULT_TOPUP_BONUS_VALUE.presets.map((p) => ({ ...p })),
    }
  }
  try {
    const parsed = JSON.parse(raw) as Partial<TopUpBonusSettingValue>
    return {
      enabled: Boolean(parsed.enabled),
      title:
        typeof parsed.title === 'string'
          ? parsed.title
          : DEFAULT_TOPUP_BONUS_VALUE.title,
      badge_text:
        typeof parsed.badge_text === 'string'
          ? parsed.badge_text
          : DEFAULT_TOPUP_BONUS_VALUE.badge_text,
      sub_badge_text:
        typeof parsed.sub_badge_text === 'string'
          ? parsed.sub_badge_text
          : DEFAULT_TOPUP_BONUS_VALUE.sub_badge_text,
      description:
        typeof parsed.description === 'string'
          ? parsed.description
          : DEFAULT_TOPUP_BONUS_VALUE.description,
      footer_note:
        typeof parsed.footer_note === 'string' ? parsed.footer_note : '',
      start_time:
        typeof parsed.start_time === 'number' && parsed.start_time > 0
          ? Math.floor(parsed.start_time)
          : 0,
      end_time:
        typeof parsed.end_time === 'number' && parsed.end_time > 0
          ? Math.floor(parsed.end_time)
          : 0,
      threshold_mode: parsed.threshold_mode === 'gte' ? 'gte' : 'gt',
      max_pay_amount:
        typeof parsed.max_pay_amount === 'number' && parsed.max_pay_amount > 0
          ? parsed.max_pay_amount
          : 0,
      max_bonus_amount:
        typeof parsed.max_bonus_amount === 'number' &&
        parsed.max_bonus_amount > 0
          ? parsed.max_bonus_amount
          : 0,
      applicable_providers: Array.isArray(parsed.applicable_providers)
        ? parsed.applicable_providers.filter(
            (p): p is string => typeof p === 'string'
          )
        : ['epay'],
      tiers: Array.isArray(parsed.tiers)
        ? parsed.tiers.map((t) => ({
            min_amount: Number(t?.min_amount) || 0,
            rate: Number(t?.rate) || 0,
          }))
        : [],
      presets: Array.isArray(parsed.presets)
        ? parsed.presets.map((p) => ({
            amount: Math.max(0, Math.floor(Number(p?.amount) || 0)),
            label: typeof p?.label === 'string' ? p.label : '',
          }))
        : [],
      show_recent_ticker: parsed.show_recent_ticker !== false,
    }
  } catch {
    return {
      ...DEFAULT_TOPUP_BONUS_VALUE,
      applicable_providers: [...DEFAULT_TOPUP_BONUS_VALUE.applicable_providers],
      tiers: DEFAULT_TOPUP_BONUS_VALUE.tiers.map((t) => ({ ...t })),
      presets: DEFAULT_TOPUP_BONUS_VALUE.presets.map((p) => ({ ...p })),
    }
  }
}

function unixToLocalInput(unixSec: number): string {
  if (!unixSec || unixSec <= 0) return ''
  const date = new Date(unixSec * 1000)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function localInputToUnix(value: string): number {
  if (!value || !value.trim()) return 0
  const ms = new Date(value).getTime()
  if (Number.isNaN(ms) || ms <= 0) return 0
  return Math.floor(ms / 1000)
}

interface TopUpBonusVisualEditorProps {
  value: string
  onChange: (nextJson: string) => void
  disabled?: boolean
}

export function TopUpBonusVisualEditor({
  value,
  onChange,
  disabled,
}: TopUpBonusVisualEditorProps) {
  const config = React.useMemo(() => parseTopUpBonusSetting(value), [value])

  const emit = React.useCallback(
    (next: TopUpBonusSettingValue) => {
      onChange(JSON.stringify(next, null, 2))
    },
    [onChange]
  )

  const updateField = <K extends keyof TopUpBonusSettingValue>(
    key: K,
    fieldValue: TopUpBonusSettingValue[K]
  ) => {
    emit({ ...config, [key]: fieldValue })
  }

  const toggleProvider = (providerId: string, checked: boolean) => {
    const current = new Set(config.applicable_providers)
    if (checked) {
      current.add(providerId)
    } else {
      current.delete(providerId)
    }
    updateField('applicable_providers', Array.from(current))
  }

  const applyQuickDuration = (hours: number) => {
    const now = Math.floor(Date.now() / 1000)
    emit({
      ...config,
      start_time: now,
      end_time: now + hours * 3600,
    })
  }

  const applyTemplateSingle = () => {
    emit({
      ...config,
      threshold_mode: 'gt',
      title: '限时充值狂欢：单次充值大于 ¥100 立赠 +8% 额度！',
      tiers: [{ min_amount: 100, rate: 0.08 }],
      presets: [
        { amount: 108, label: '开门红' },
        { amount: 200, label: '双喜临门' },
        { amount: 500, label: '五福临门' },
        { amount: 666, label: '六六大顺' },
        { amount: 888, label: '八方来财' },
        { amount: 1000, label: '满血鸿运' },
      ],
    })
  }

  const applyTemplateMulti = () => {
    emit({
      ...config,
      threshold_mode: 'gt',
      title: '限时阶梯返利：单笔实付大于 ¥100 立赠 +5%～+8% 额度！',
      tiers: [
        { min_amount: 100, rate: 0.05 },
        { min_amount: 300, rate: 0.06 },
        { min_amount: 500, rate: 0.08 },
      ],
      presets: [
        { amount: 108, label: '开门红' },
        { amount: 200, label: '双喜临门' },
        { amount: 388, label: '进阶加赠' },
        { amount: 500, label: '五福临门' },
        { amount: 666, label: '六六大顺' },
        { amount: 1000, label: '满血鸿运' },
      ],
    })
  }

  const updateTier = (
    index: number,
    patch: Partial<TopUpBonusTierConfig>
  ) => {
    const next = config.tiers.map((tier, i) =>
      i === index ? { ...tier, ...patch } : tier
    )
    updateField('tiers', next)
  }

  const addTier = () => {
    const lastMin =
      config.tiers.length > 0
        ? config.tiers[config.tiers.length - 1].min_amount
        : 0
    const nextMin = lastMin > 0 ? lastMin + 200 : 100
    updateField('tiers', [...config.tiers, { min_amount: nextMin, rate: 0.05 }])
  }

  const removeTier = (index: number) => {
    updateField(
      'tiers',
      config.tiers.filter((_, i) => i !== index)
    )
  }

  const updatePreset = (
    index: number,
    patch: Partial<TopUpBonusPresetConfig>
  ) => {
    const next = config.presets.map((preset, i) =>
      i === index ? { ...preset, ...patch } : preset
    )
    updateField('presets', next)
  }

  const addPreset = () => {
    updateField('presets', [...config.presets, { amount: 200, label: '热门档' }])
  }

  const removePreset = (index: number) => {
    updateField(
      'presets',
      config.presets.filter((_, i) => i !== index)
    )
  }

  const previewPresetBonus = (amount: number) => {
    if (amount <= 0) return null
    if (config.max_pay_amount > 0 && amount > config.max_pay_amount) return null
    const sorted = [...config.tiers]
      .filter((t) => t.rate > 0 && t.rate <= 1)
      .sort((a, b) => a.min_amount - b.min_amount)
    let matched: TopUpBonusTierConfig | undefined
    for (const t of sorted) {
      const ok =
        config.threshold_mode === 'gte'
          ? amount >= t.min_amount
          : amount > t.min_amount
      if (ok) matched = t
    }
    if (!matched) return null
    let bonus = amount * matched.rate
    if (config.max_bonus_amount > 0 && bonus > config.max_bonus_amount) {
      bonus = config.max_bonus_amount
    }
    return {
      ratePct: Math.round(matched.rate * 10000) / 100,
      bonus: Math.round(bonus * 100) / 100,
    }
  }

  return (
    <div className='space-y-6'>
      {/* Master switch + Quick Templates */}
      <div className='flex flex-col gap-3 rounded-xl border bg-muted/20 p-4 sm:flex-row sm:items-center sm:justify-between'>
        <div className='space-y-1'>
          <div className='flex items-center gap-2'>
            <Gift className='h-4 w-4 text-rose-500' />
            <span className='font-semibold'>启用在线充值返利活动</span>
          </div>
          <p className='text-muted-foreground text-xs'>
            开启后钱包页顶部展示活动横幅与快捷红包档，在线支付回调时自动加赠对应比例额度。管理员手动充值与兑换码永不触发。
          </p>
        </div>
        <Switch
          checked={config.enabled}
          disabled={disabled}
          onCheckedChange={(checked) => updateField('enabled', checked)}
        />
      </div>

      {/* Quick Preset Templates */}
      <div className='flex flex-wrap items-center gap-2'>
        <span className='text-muted-foreground inline-flex items-center gap-1 text-xs'>
          <Sparkles className='h-3.5 w-3.5 text-amber-500' />
          一键填入常用方案：
        </span>
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={disabled}
          onClick={applyTemplateMulti}
        >
          三档阶梯（&gt;100返5% / &gt;300返6% / &gt;500返8%）
        </Button>
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={disabled}
          onClick={applyTemplateSingle}
        >
          单档统一（&gt;100 统一返 8%）
        </Button>
      </div>

      {/* Activity Texts */}
      <div className='space-y-4 rounded-xl border p-4'>
        <h4 className='text-sm font-semibold'>活动展示文案</h4>
        <div className='grid gap-4 md:grid-cols-2'>
          <div className='space-y-1.5'>
            <Label>活动主标题</Label>
            <Input
              value={config.title}
              disabled={disabled}
              onChange={(e) => updateField('title', e.target.value)}
              placeholder='例如：元旦福袋狂欢：单次充值大于 ¥100 立赠 +8% 额度！'
            />
          </div>
          <div className='grid grid-cols-2 gap-3'>
            <div className='space-y-1.5'>
              <Label>主标签徽章</Label>
              <Input
                value={config.badge_text}
                disabled={disabled}
                onChange={(e) => updateField('badge_text', e.target.value)}
                placeholder='例如：限时充值返利'
              />
            </div>
            <div className='space-y-1.5'>
              <Label>副标签徽章</Label>
              <Input
                value={config.sub_badge_text}
                disabled={disabled}
                onChange={(e) => updateField('sub_badge_text', e.target.value)}
                placeholder='例如：易支付回调自动赠送'
              />
            </div>
          </div>
        </div>
        <div className='space-y-1.5'>
          <Label>活动规则说明</Label>
          <Textarea
            rows={2}
            value={config.description}
            disabled={disabled}
            onChange={(e) => updateField('description', e.target.value)}
            placeholder='向用户说明活动时间、门槛与自动到账规则'
          />
        </div>
        <div className='space-y-1.5'>
          <Label>底部自动发放说明（留空则按当前阶梯自动生成）</Label>
          <Input
            value={config.footer_note}
            disabled={disabled}
            onChange={(e) => updateField('footer_note', e.target.value)}
            placeholder='留空自动生成，如：单笔实付 > ¥100 完成易支付付款后自动加赠...'
          />
        </div>
      </div>

      {/* Schedule & Risk Controls */}
      <div className='space-y-4 rounded-xl border p-4'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <h4 className='text-sm font-semibold'>活动时间与风控规则</h4>
          <div className='flex flex-wrap items-center gap-1.5'>
            <Button
              type='button'
              size='sm'
              variant='ghost'
              className='h-7 px-2 text-xs'
              disabled={disabled}
              onClick={() => applyQuickDuration(24)}
            >
              限时 24 小时
            </Button>
            <Button
              type='button'
              size='sm'
              variant='ghost'
              className='h-7 px-2 text-xs'
              disabled={disabled}
              onClick={() => applyQuickDuration(72)}
            >
              限时 3 天
            </Button>
            <Button
              type='button'
              size='sm'
              variant='ghost'
              className='h-7 px-2 text-xs'
              disabled={disabled}
              onClick={() => applyQuickDuration(168)}
            >
              限时 7 天
            </Button>
            <Button
              type='button'
              size='sm'
              variant='ghost'
              className='h-7 px-2 text-xs'
              disabled={disabled}
              onClick={() => emit({ ...config, start_time: 0, end_time: 0 })}
            >
              清空（长期有效）
            </Button>
          </div>
        </div>

        <div className='grid gap-4 md:grid-cols-2 lg:grid-cols-3'>
          <div className='space-y-1.5'>
            <Label>开始时间（留空立即生效）</Label>
            <Input
              type='datetime-local'
              disabled={disabled}
              value={unixToLocalInput(config.start_time)}
              onChange={(e) =>
                updateField('start_time', localInputToUnix(e.target.value))
              }
            />
          </div>
          <div className='space-y-1.5'>
            <Label>结束时间（填了将显示倒计时）</Label>
            <Input
              type='datetime-local'
              disabled={disabled}
              value={unixToLocalInput(config.end_time)}
              onChange={(e) =>
                updateField('end_time', localInputToUnix(e.target.value))
              }
            />
          </div>
          <div className='space-y-1.5'>
            <Label>门槛判定方式（按单笔实付金额）</Label>
            <Select
              value={config.threshold_mode}
              disabled={disabled}
              onValueChange={(val) =>
                updateField('threshold_mode', val === 'gte' ? 'gte' : 'gt')
              }
            >
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value='gt'>大于门槛（实付 &gt; 金额）</SelectItem>
                <SelectItem value='gte'>
                  满额触发（实付 &ge; 金额）
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className='space-y-1.5'>
            <Label>单笔参与实付上限（0 = 不限）</Label>
            <Input
              type='number'
              min={0}
              step='1'
              disabled={disabled}
              value={config.max_pay_amount}
              onChange={(e) =>
                updateField(
                  'max_pay_amount',
                  Math.max(0, Number(e.target.value) || 0)
                )
              }
            />
          </div>
          <div className='space-y-1.5'>
            <Label>单笔最高赠金额度上限（0 = 不限）</Label>
            <Input
              type='number'
              min={0}
              step='1'
              disabled={disabled}
              value={config.max_bonus_amount}
              onChange={(e) =>
                updateField(
                  'max_bonus_amount',
                  Math.max(0, Number(e.target.value) || 0)
                )
              }
            />
          </div>
          <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
            <div className='space-y-0.5'>
              <Label className='text-xs font-medium'>展示最新获赠播报</Label>
              <p className='text-muted-foreground text-[11px]'>
                脱敏展示真实获赠订单（y***n）
              </p>
            </div>
            <Switch
              checked={config.show_recent_ticker}
              disabled={disabled}
              onCheckedChange={(checked) =>
                updateField('show_recent_ticker', checked)
              }
            />
          </div>
        </div>
      </div>

      {/* Applicable Payment Providers */}
      <div className='space-y-3 rounded-xl border p-4'>
        <div>
          <h4 className='text-sm font-semibold'>生效在线支付通道</h4>
          <p className='text-muted-foreground text-xs'>
            默认仅勾选易支付，可按需同时启用 Stripe / Waffo。管理员手动充值与兑换码绝不会触发返利。
          </p>
        </div>
        <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
          {PROVIDER_OPTIONS.map((provider) => {
            const checked = config.applicable_providers.includes(provider.id)
            return (
              <label
                key={provider.id}
                className='hover:bg-muted/40 flex cursor-pointer items-start gap-2.5 rounded-lg border p-3 transition-colors'
              >
                <Checkbox
                  checked={checked}
                  disabled={disabled}
                  onCheckedChange={(val) =>
                    toggleProvider(provider.id, Boolean(val))
                  }
                />
                <div className='space-y-0.5'>
                  <div className='text-xs font-semibold'>{provider.label}</div>
                  <div className='text-muted-foreground text-[11px]'>
                    {provider.desc}
                  </div>
                </div>
              </label>
            )
          })}
        </div>
      </div>

      {/* Tiered Rebate Rules */}
      <div className='space-y-3 rounded-xl border p-4'>
        <div className='flex items-center justify-between gap-2'>
          <div>
            <h4 className='text-sm font-semibold'>返利阶梯档位</h4>
            <p className='text-muted-foreground text-xs'>
              按单笔实付金额自动匹配命中的最高档位（如填 5 表示额外赠送 5%，填 8 表示赠送 8%）。
            </p>
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={disabled || config.tiers.length >= 20}
            onClick={addTier}
          >
            <Plus className='mr-1 h-3.5 w-3.5' />
            新增阶梯
          </Button>
        </div>

        {config.tiers.length === 0 ? (
          <div className='text-muted-foreground rounded-lg border border-dashed py-6 text-center text-xs'>
            暂无返利档位，请点击右上角「新增阶梯」或上方一键模板
          </div>
        ) : (
          <div className='space-y-2'>
            {config.tiers.map((tier, index) => {
              const ratePercent = Math.round(tier.rate * 10000) / 100
              return (
                <div
                  key={`tier-${index}`}
                  className='grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] items-end gap-3 rounded-lg bg-muted/25 p-3'
                >
                  <div className='space-y-1'>
                    <Label className='text-xs'>
                      实付门槛（{config.threshold_mode === 'gte' ? '≥' : '>'} 金额）
                    </Label>
                    <Input
                      type='number'
                      min={0}
                      step='1'
                      disabled={disabled}
                      value={tier.min_amount}
                      onChange={(e) =>
                        updateTier(index, {
                          min_amount: Math.max(0, Number(e.target.value) || 0),
                        })
                      }
                    />
                  </div>
                  <div className='space-y-1'>
                    <Label className='text-xs'>返利比例（%）</Label>
                    <div className='relative'>
                      <Input
                        type='number'
                        min={0.1}
                        max={100}
                        step='0.5'
                        disabled={disabled}
                        value={ratePercent}
                        onChange={(e) => {
                          const pct = Math.min(
                            100,
                            Math.max(0, Number(e.target.value) || 0)
                          )
                          updateTier(index, {
                            rate: Math.round(pct * 100) / 10000,
                          })
                        }}
                        className='pr-8'
                      />
                      <span className='text-muted-foreground pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-xs'>
                        %
                      </span>
                    </div>
                  </div>
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    className='text-destructive hover:text-destructive'
                    disabled={disabled}
                    onClick={() => removeTier(index)}
                  >
                    <Trash2 className='h-4 w-4' />
                  </Button>
                </div>
              )
            })}
          </div>
        )}
      </div>

      {/* Quick-Select Preset Cards */}
      <div className='space-y-3 rounded-xl border p-4'>
        <div className='flex items-center justify-between gap-2'>
          <div>
            <h4 className='text-sm font-semibold'>快捷红包档位卡片（最多 12 个）</h4>
            <p className='text-muted-foreground text-xs'>
              显示在钱包活动横幅中，用户点击即可一键填入对应充值金额，系统自动按阶梯算出赠金额度。
            </p>
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={disabled || config.presets.length >= 12}
            onClick={addPreset}
          >
            <Plus className='mr-1 h-3.5 w-3.5' />
            新增红包档
          </Button>
        </div>

        <div className='grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3'>
          {config.presets.map((preset, index) => {
            const preview = previewPresetBonus(preset.amount)
            return (
              <div
                key={`preset-${index}`}
                className='space-y-2 rounded-lg border bg-muted/20 p-3'
              >
                <div className='flex items-center gap-2'>
                  <Input
                    type='number'
                    min={1}
                    step='1'
                    disabled={disabled}
                    value={preset.amount}
                    onChange={(e) =>
                      updatePreset(index, {
                        amount: Math.max(1, Math.floor(Number(e.target.value) || 0)),
                      })
                    }
                    placeholder='金额'
                    className='h-8'
                  />
                  <Input
                    value={preset.label || ''}
                    disabled={disabled}
                    onChange={(e) =>
                      updatePreset(index, { label: e.target.value })
                    }
                    placeholder='标签（如：开门红）'
                    className='h-8'
                  />
                  <Button
                    type='button'
                    size='icon'
                    variant='ghost'
                    className='text-destructive hover:text-destructive h-8 w-8 shrink-0'
                    disabled={disabled}
                    onClick={() => removePreset(index)}
                  >
                    <Trash2 className='h-3.5 w-3.5' />
                  </Button>
                </div>
                <div className='text-muted-foreground text-[11px]'>
                  {preview ? (
                    <span className='text-rose-600 dark:text-rose-400'>
                      命中 +{preview.ratePct}% · 赠 +{preview.bonus}
                    </span>
                  ) : (
                    <span>当前金额未命中返利档位</span>
                  )}
                </div>
              </div>
            )
          })}
        </div>
      </div>
    </div>
  )
}
