import { describe, expect, it } from 'vitest'
import { isTerminalReport } from './broadcast'

describe('isTerminalReport', () => {
  it('recognises automatic terminal replies', () => {
    for (const r of ['\x1b[12;40R', '\x1b[?1;2c', '\x1b[>0;276;0c', '\x1b[0n', '\x1b[I', '\x1b[O', '\x1b[<0;10;5M', '\x1b]11;rgb:0000/0000/0000\x07', '\x1b[8;24;80t'])
      expect(isTerminalReport(r), JSON.stringify(r)).toBe(true)
  })

  it('lets typed input through to broadcast', () => {
    for (const k of ['a', 'ls -la\r', '\x1b[A', '\x03', '\x1b[1;5C'])
      expect(isTerminalReport(k), JSON.stringify(k)).toBe(false)
  })
})
