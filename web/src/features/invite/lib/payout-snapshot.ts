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
/** Parsed payout details frozen on a withdrawal request. */
export interface PayoutSnapshotDetails {
  method: 'alipay' | 'wechat' | 'balance'
  code: string
  name: string
}

/**
 * Parse the payout snapshot text stored by the backend.
 *
 * The stored shape is one header line followed by `code=` and `name=` lines,
 * for example:
 *
 * ```
 * alipay
 * code=https://qr.alipay.com/xxxx
 * name=Zhang San
 * ```
 */
export function parsePayoutSnapshot(snapshot: string): PayoutSnapshotDetails {
  const lines = snapshot
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line.length > 0)
  const details: PayoutSnapshotDetails = {
    method: 'balance',
    code: '',
    name: '',
  }
  for (const line of lines) {
    if (line === 'alipay' || line === 'wechat') {
      details.method = line
      continue
    }
    if (line.startsWith('code=')) {
      details.code = line.slice('code='.length)
      continue
    }
    if (line.startsWith('name=')) {
      details.name = line.slice('name='.length)
    }
  }
  return details
}
