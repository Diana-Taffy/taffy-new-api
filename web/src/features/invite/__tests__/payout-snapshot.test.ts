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

import { parsePayoutSnapshot } from '../lib/payout-snapshot'

describe('parsePayoutSnapshot', () => {
  it('reads the payment code and the real name of an Alipay snapshot', () => {
    expect(
      parsePayoutSnapshot(
        'alipay\ncode=https://qr.alipay.com/abc123\nname=Zhang San'
      )
    ).toEqual({
      method: 'alipay',
      code: 'https://qr.alipay.com/abc123',
      name: 'Zhang San',
    })
  })

  it('reads a WeChat snapshot and ignores surrounding blank lines', () => {
    expect(
      parsePayoutSnapshot('\nwechat\ncode=wxp://code-1\nname=Li Si\n\n')
    ).toEqual({ method: 'wechat', code: 'wxp://code-1', name: 'Li Si' })
  })

  it('treats an empty snapshot as a balance request with no code', () => {
    expect(parsePayoutSnapshot('')).toEqual({
      method: 'balance',
      code: '',
      name: '',
    })
  })
})
