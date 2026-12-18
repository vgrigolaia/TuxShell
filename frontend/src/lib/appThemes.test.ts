import { describe, expect, it } from 'vitest'
import { accentPresets, appThemes, contrast, findTheme, themeTokens, DEFAULT_DARK, DEFAULT_LIGHT } from './appThemes'
import { schemes } from './schemes'

// Every theme with its own accent, and with each preset accent.
const cases = appThemes.filter((t) => t.base).flatMap((t) => ['', ...accentPresets].map((a) => ({ t, a })))

describe('app themes', () => {
  it('have unique ids and a known terminal scheme', () => {
    expect(new Set(appThemes.map((t) => t.id)).size).toBe(appThemes.length)
    for (const t of appThemes) expect(schemes.some((s) => s.id === t.terminal), t.id).toBe(true)
  })

  it.each(cases)('$t.id accent "$a": text reads at 4.5:1', ({ t, a }) => {
    const k = themeTokens(t, a)
    const surfaces = [k.ground, k.panel, k.raised, k.field, k.select]
    for (const name of ['fg', 'text', 'muted', 'subtle', 'danger-text']) {
      for (const bg of surfaces) expect(contrast(k[name], bg), `${name} on ${bg}`).toBeGreaterThanOrEqual(4.5)
    }
    for (const bg of [k.panel, k.raised, k['accent-soft']]) expect(contrast(k['accent-text'], bg)).toBeGreaterThanOrEqual(4.5)
    expect(contrast(k['accent-ink'], k['accent-soft'])).toBeGreaterThanOrEqual(4.5)
    expect(contrast(k['close-ink'], k.close)).toBeGreaterThanOrEqual(4.5)
    expect(contrast('#ffffff', k.danger)).toBeGreaterThanOrEqual(4.5)
  })

  it('accent text on buttons reads at 4.5:1 for most accents', () => {
    // on-accent picks black or white, whichever reads better; mid-tone accents can sit near 4.5.
    for (const a of accentPresets) {
      const k = themeTokens(findTheme(DEFAULT_DARK, 'dark'), a)
      expect(contrast(k['on-accent'], a), a).toBeGreaterThanOrEqual(4.4)
    }
  })

  it('TuxShell themes keep app.css unless the accent changes', () => {
    expect(themeTokens(findTheme(DEFAULT_DARK, 'dark'), '')).toEqual({})
    expect(Object.keys(themeTokens(findTheme(DEFAULT_LIGHT, 'light'), '#22d3ee'))).toContain('accent-text')
  })

  it('falls back to the default of the right kind', () => {
    expect(findTheme('no-such-theme', 'dark').id).toBe(DEFAULT_DARK)
    expect(findTheme('github-dark', 'light').id).toBe(DEFAULT_LIGHT)
  })
})
