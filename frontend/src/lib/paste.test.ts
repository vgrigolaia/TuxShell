import { describe, expect, it } from 'vitest'
import { cleanPaste } from './paste'

describe('cleanPaste', () => {
  it('keeps text, tabs and line breaks', () => {
    const text = 'if true; then\n\techo "გამარჯობა 🐧"\r\nfi\r'
    expect(cleanPaste(text)).toBe(text)
  })

  it('drops what a terminal takes as keys', () => {
    expect(cleanPaste('uptime\x1b[201~\x0fid\x03\x7f\x9b201~\x00')).toBe('uptime[201~id201~')
  })
})
