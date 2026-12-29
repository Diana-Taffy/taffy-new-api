import { describe, expect, it } from 'vitest'

import { modelPriceLabel } from '../ohf/data'
import { buildModelEntry } from '../generation/catalog'

describe('modelPriceLabel', () => {
  it('prices a metered model by the second', () => {
    const entry = buildModelEntry({
      model: 'ov-seedance-2.5-480p-nv',
      group: 'default',
      price: 0.19,
      priceUnit: 'second',
    })
    expect(modelPriceLabel(entry)).toBe('¥0.19/秒')
  })

  it('prices a fixed-length model as one clip', () => {
    const entry = buildModelEntry({
      model: '特价seedance-2.5-480p-30s',
      group: 'default',
      price: 3.8,
      priceUnit: 'request',
    })
    expect(modelPriceLabel(entry)).toBe('¥3.8/次')
  })

  it('keeps trailing zeros off a whole number', () => {
    const entry = buildModelEntry({
      model: 'x-30s',
      group: 'default',
      price: 5.0,
      priceUnit: 'request',
    })
    expect(modelPriceLabel(entry)).toBe('¥5/次')
  })

  it('says nothing when the catalog has no single price', () => {
    const entry = buildModelEntry({ model: 'x', group: 'default' })
    expect(modelPriceLabel(entry)).toBeNull()
  })

  it('says nothing for a zero price', () => {
    const entry = buildModelEntry({ model: 'x', group: 'default', price: 0 })
    expect(modelPriceLabel(entry)).toBeNull()
  })
})
