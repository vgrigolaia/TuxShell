import { describe, expect, it } from 'vitest'
import { forgetServerCopy, rememberServerCopy, serverCopySource, textFromOsc52 } from './serverCopy'

const b64 = (s: string) => btoa(String.fromCharCode(...new TextEncoder().encode(s)))

describe('textFromOsc52', () => {
  it('decodes UTF-8 text', () => {
    expect(textFromOsc52(`c;${b64('héllo ✓')}`)).toBe('héllo ✓')
  })

  it('ignores read requests and bad data', () => {
    expect(textFromOsc52('c;?')).toBe('')
    expect(textFromOsc52('c;')).toBe('')
    expect(textFromOsc52(b64('no targets'))).toBe('')
    expect(textFromOsc52('c;***not base64***')).toBe('')
    expect(textFromOsc52(`c;${btoa('\xff\xfe')}`)).toBe('') // not UTF-8
  })

  it('refuses text with a NUL, which the clipboard would cut short', () => {
    expect(textFromOsc52(`c;${b64('rm -rf ~\0safe')}`)).toBe('')
  })

  it('refuses copies over the size cap', () => {
    expect(textFromOsc52(`c;${'A'.repeat(1_400_004)}`)).toBe('')
  })
})

describe('server copy memory', () => {
  it('remembers who copied, forgets on request, and keeps only the last 20', () => {
    rememberServerCopy('one', 'web1')
    expect(serverCopySource('one')).toBe('web1')
    forgetServerCopy('one')
    expect(serverCopySource('one')).toBeUndefined()

    for (let i = 0; i < 21; i++) rememberServerCopy(`t${i}`, 'db')
    expect(serverCopySource('t0')).toBeUndefined()
    expect(serverCopySource('t20')).toBe('db')
  })
})
