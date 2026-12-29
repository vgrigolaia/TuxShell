import { describe, expect, it } from 'vitest'
import { cwdFromOsc7, cwdFromTitle, localCwd } from './cwd'

describe('terminal folder', () => {
  it('reads reports and titles', () => {
    expect(cwdFromOsc7('file://web1/srv/my%20app')).toBe('/srv/my app')
    expect(cwdFromOsc7('https://web1/srv')).toBe('')
    expect(cwdFromTitle('root@web1: ~/app')).toBe('~/app')
    expect(cwdFromTitle('vim notes.txt')).toBe('')
  })

  it('never follows a local Windows tab to another computer', () => {
    expect(localCwd(cwdFromOsc7('file:///C:/Users/me'))).toBe('C:/Users/me')
    expect(localCwd('C:\\Users\\me')).toBe('C:\\Users\\me')
    expect(localCwd('~')).toBe('~')
    expect(localCwd('~/src')).toBe('~/src')
    for (const p of ['file:////evil/share', 'file:///%5C%5Cevil/share', 'file:///%3F%3F/UNC/evil/share', 'file:///%5Cevil/share']) {
      expect(localCwd(cwdFromOsc7(p))).toBe('')
    }
    expect(localCwd(cwdFromTitle('a@b: //evil/share'))).toBe('')
    expect(localCwd('~evil')).toBe('')
  })
})
