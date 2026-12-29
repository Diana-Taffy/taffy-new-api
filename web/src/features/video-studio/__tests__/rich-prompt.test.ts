import { describe, expect, it } from 'vitest'

import { readPrompt, tokenize } from '../ohf/rich-prompt'

describe('tokenize', () => {
  it('splits text and chips', () => {
    expect(tokenize('@参考图1 里的人在跳舞')).toEqual([
      { kind: 'chip', value: '@参考图1' },
      { kind: 'text', value: ' 里的人在跳舞' },
    ])
  })

  it('keeps a plain prompt as one text run', () => {
    expect(tokenize('海边日落')).toEqual([{ kind: 'text', value: '海边日落' }])
  })

  it('handles chips at both ends', () => {
    expect(tokenize('@首帧1 到 @尾帧2')).toEqual([
      { kind: 'chip', value: '@首帧1' },
      { kind: 'text', value: ' 到 ' },
      { kind: 'chip', value: '@尾帧2' },
    ])
  })
})

describe('readPrompt', () => {
  it('reads chips as their label and keeps surrounding text', () => {
    const host = document.createElement('div')
    const chip = document.createElement('span')
    chip.dataset.mention = '@参考图2'
    chip.textContent = '@参考图2'
    host.appendChild(document.createTextNode('把'))
    host.appendChild(chip)
    host.appendChild(document.createTextNode(' 变清晰'))
    expect(readPrompt(host)).toBe('把@参考图2 变清晰')
  })
})
