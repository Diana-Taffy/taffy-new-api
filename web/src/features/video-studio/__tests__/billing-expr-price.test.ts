import { describe, expect, it } from 'vitest'

import { perSecondFromExpr } from '../api'

/**
 * Models billed through a tiered expression carry no `model_price`, so the
 * studio has to read the expression to show a price at all. Only the flat
 * per-second form is understood; everything else stays unpriced on purpose.
 */
describe('perSecondFromExpr', () => {
  it('reads a flat per-second rate', () => {
    expect(perSecondFromExpr('tier("base", u("seconds") * 1.04)')).toBe(1.04)
  })

  it('reads a rate below one', () => {
    expect(perSecondFromExpr('tier("base", u("seconds") * 0.22)')).toBe(0.22)
  })

  it('tolerates whitespace and single quotes', () => {
    expect(perSecondFromExpr(`tier('base', u('seconds') *0.38 )`)).toBe(0.38)
  })

  it('keeps whole numbers as numbers', () => {
    expect(perSecondFromExpr('tier("base", u("seconds") * 2)')).toBe(2)
  })

  it('refuses a conditional expression', () => {
    expect(
      perSecondFromExpr('len <= 100000 ? tier("standard", p * 0.1) : tier("long", p * 0.5)')
    ).toBeUndefined()
  })

  it('refuses an expression that adds token terms', () => {
    expect(
      perSecondFromExpr('tier("base", u("seconds") * 1.04 + c * 0.5)')
    ).toBeUndefined()
  })

  it('refuses a token-only expression', () => {
    expect(perSecondFromExpr('tier("base", p * 5 + c * 30)')).toBeUndefined()
  })

  it('returns undefined when there is no expression', () => {
    expect(perSecondFromExpr(undefined)).toBeUndefined()
    expect(perSecondFromExpr('')).toBeUndefined()
  })

  it('rejects a zero or negative rate', () => {
    expect(perSecondFromExpr('tier("base", u("seconds") * 0)')).toBeUndefined()
  })
})
