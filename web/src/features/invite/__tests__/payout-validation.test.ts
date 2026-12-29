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
import { describe, expect, it } from 'vitest'

import {
  PAYOUT_CONTENT_MAX_LENGTH,
  validatePayoutContent,
} from '../constants'

describe('validatePayoutContent', () => {
  it('accepts an Alipay payment code with the expected prefix', () => {
    expect(
      validatePayoutContent('alipay', 'https://qr.alipay.com/abc123')
    ).toBeNull()
  })

  it('accepts WeChat codes in both supported forms', () => {
    expect(validatePayoutContent('wechat', 'wxp://wechat-code')).toBeNull()
    expect(
      validatePayoutContent('wechat', 'https://qr.weixin.qq.com/xyz')
    ).toBeNull()
  })

  it('rejects a code that only looks like the right provider', () => {
    expect(
      validatePayoutContent('alipay', 'https://evil.example.com/abc123')
    ).toBe('The Alipay payment code is invalid')
    expect(
      validatePayoutContent('wechat', 'https://qr.alipay.com/abc123')
    ).toBe('The WeChat payment code is invalid')
  })

  it('rejects an empty value and a prefix without any payload', () => {
    expect(validatePayoutContent('alipay', '   ')).toBe(
      'Enter the payment code content'
    )
    expect(validatePayoutContent('alipay', 'https://qr.alipay.com/')).toBe(
      'The Alipay payment code is invalid'
    )
  })

  it('rejects a value longer than the backend accepts', () => {
    const longCode = `https://qr.alipay.com/${'a'.repeat(
      PAYOUT_CONTENT_MAX_LENGTH
    )}`
    expect(validatePayoutContent('alipay', longCode)).toBe(
      'The payment code is too long'
    )
  })
})
