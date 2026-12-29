import { describe, expect, it } from 'vitest'

import { promptForUpstream } from '../ohf/composer'

describe('promptForUpstream', () => {
  it('strips the @ from a reference label', () => {
    expect(promptForUpstream('@参考图1 里的人物在跳舞')).toBe(
      '参考图1 里的人物在跳舞'
    )
  })

  it('leaves an ordinary @ alone', () => {
    expect(promptForUpstream('发邮件给 a@b.com')).toBe('发邮件给 a@b.com')
    expect(promptForUpstream('@这个人物在跳舞')).toBe('@这个人物在跳舞')
  })

  it('rewrites every mention in a long prompt', () => {
    expect(
      promptForUpstream('@首帧 的构图，@参考图2 的衣服，@参考视频1 的动作')
    ).toBe('首帧 的构图，参考图2 的衣服，参考视频1 的动作')
  })
})
