// App colour themes. Each theme gives a few base colours; the rest of the design tokens
// (app.css @theme) are derived from them, and every text colour is pushed until it reads
// at 4.5:1 or better on the surfaces it is drawn on. Pure data and maths: no runes, no
// imports from theme.svelte.ts (keeps module loading free of cycles).

import type { ITheme } from '@xterm/xterm'

export type Resolved = 'dark' | 'light'

export interface AppTheme {
  id: string
  name: string
  kind: Resolved
  /** Shown under the name in Preferences. */
  note?: string
  /** Terminal scheme id (schemes.ts) used by profiles set to "Match app theme". */
  terminal: string
  /** Base colours; undefined for TuxShell's own themes, whose tokens live in app.css. */
  base?: Base
  /** Imported themes carry their own terminal palette (terminal is then unused). */
  terminalTheme?: ITheme
  imported?: boolean
}

export interface Base {
  ground: string
  panel: string
  raised: string
  field: string
  line: string
  fg: string
  text: string
  muted: string
  accent: string
  success: string
  warning: string
  danger: string
}

export const DEFAULT_DARK = 'tuxshell-dark'
export const DEFAULT_LIGHT = 'tuxshell-light'

export const appThemes: AppTheme[] = [
  { id: DEFAULT_DARK, name: 'TuxShell Dark', kind: 'dark', note: 'Default', terminal: 'tuxshell-dark' },
  {
    id: 'dark-modern',
    name: 'Dark Modern',
    kind: 'dark',
    note: 'VS Code colours',
    terminal: 'dark-modern',
    base: {
      ground: '#181818',
      panel: '#1f1f1f',
      raised: '#262626',
      field: '#181818',
      line: '#2b2b2b',
      fg: '#ffffff',
      text: '#cccccc',
      muted: '#9d9d9d',
      accent: '#0078d4',
      success: '#89d185',
      warning: '#cca700',
      danger: '#f14c4c',
    },
  },
  {
    id: 'dracula',
    name: 'Dracula',
    kind: 'dark',
    terminal: 'dracula',
    base: {
      ground: '#191a21',
      panel: '#21222c',
      raised: '#282a36',
      field: '#282a36',
      line: '#343746',
      fg: '#f8f8f2',
      text: '#e2e2dc',
      muted: '#a6acc8',
      accent: '#bd93f9',
      success: '#50fa7b',
      warning: '#ffb86c',
      danger: '#ff5555',
    },
  },
  {
    id: 'nord',
    name: 'Nord',
    kind: 'dark',
    terminal: 'nord',
    base: {
      ground: '#242933',
      panel: '#2e3440',
      raised: '#353c4a',
      field: '#2e3440',
      line: '#3b4252',
      fg: '#eceff4',
      text: '#d8dee9',
      muted: '#a8b1c2',
      accent: '#88c0d0',
      success: '#a3be8c',
      warning: '#ebcb8b',
      danger: '#bf616a',
    },
  },
  {
    id: 'one-dark',
    name: 'One Dark',
    kind: 'dark',
    terminal: 'one-dark',
    base: {
      ground: '#1e2227',
      panel: '#21252b',
      raised: '#282c34',
      field: '#282c34',
      line: '#333842',
      fg: '#e6e6e6',
      text: '#abb2bf',
      muted: '#8b92a0',
      accent: '#61afef',
      success: '#98c379',
      warning: '#e5c07b',
      danger: '#e06c75',
    },
  },
  {
    id: 'gruvbox-dark',
    name: 'Gruvbox Dark',
    kind: 'dark',
    terminal: 'gruvbox-dark',
    base: {
      ground: '#1d2021',
      panel: '#282828',
      raised: '#32302f',
      field: '#282828',
      line: '#3c3836',
      fg: '#fbf1c7',
      text: '#ebdbb2',
      muted: '#bdae93',
      accent: '#fabd2f',
      success: '#b8bb26',
      warning: '#fe8019',
      danger: '#fb4934',
    },
  },
  {
    id: 'solarized-dark',
    name: 'Solarized Dark',
    kind: 'dark',
    terminal: 'solarized-dark',
    base: {
      ground: '#00212b',
      panel: '#002b36',
      raised: '#073642',
      field: '#002b36',
      line: '#134552',
      fg: '#fdf6e3',
      text: '#93a1a1',
      muted: '#839496',
      accent: '#268bd2',
      success: '#859900',
      warning: '#cb4b16',
      danger: '#dc322f',
    },
  },
  {
    id: 'catppuccin-mocha',
    name: 'Catppuccin Mocha',
    kind: 'dark',
    terminal: 'catppuccin-mocha',
    base: {
      ground: '#11111b',
      panel: '#1e1e2e',
      raised: '#252536',
      field: '#1e1e2e',
      line: '#313244',
      fg: '#cdd6f4',
      text: '#bac2de',
      muted: '#a6adc8',
      accent: '#cba6f7',
      success: '#a6e3a1',
      warning: '#fab387',
      danger: '#f38ba8',
    },
  },
  {
    id: 'tokyo-night',
    name: 'Tokyo Night',
    kind: 'dark',
    terminal: 'tokyo-night',
    base: {
      ground: '#16161e',
      panel: '#1a1b26',
      raised: '#1f2335',
      field: '#1a1b26',
      line: '#292e42',
      fg: '#c0caf5',
      text: '#a9b1d6',
      muted: '#8089b3',
      accent: '#7aa2f7',
      success: '#9ece6a',
      warning: '#ff9e64',
      danger: '#f7768e',
    },
  },
  {
    id: 'github-dark',
    name: 'GitHub Dark',
    kind: 'dark',
    terminal: 'github-dark',
    base: {
      ground: '#010409',
      panel: '#0d1117',
      raised: '#151b23',
      field: '#0d1117',
      line: '#30363d',
      fg: '#f0f6fc',
      text: '#c9d1d9',
      muted: '#9198a1',
      accent: '#4493f8',
      success: '#3fb950',
      warning: '#d29922',
      danger: '#f85149',
    },
  },
  { id: DEFAULT_LIGHT, name: 'TuxShell Light', kind: 'light', note: 'Default', terminal: 'tuxshell-light' },
  {
    id: 'light-modern',
    name: 'Light Modern',
    kind: 'light',
    note: 'VS Code colours',
    terminal: 'light-modern',
    base: {
      ground: '#f8f8f8',
      panel: '#ffffff',
      raised: '#f8f8f8',
      field: '#ffffff',
      line: '#e5e5e5',
      fg: '#1f1f1f',
      text: '#3b3b3b',
      muted: '#616161',
      accent: '#005fb8',
      success: '#388a34',
      warning: '#bf8803',
      danger: '#e51400',
    },
  },
  {
    id: 'solarized-light',
    name: 'Solarized Light',
    kind: 'light',
    terminal: 'solarized-light',
    base: {
      ground: '#eee8d5',
      panel: '#fdf6e3',
      raised: '#f5efdc',
      field: '#fdf6e3',
      line: '#ddd6c1',
      fg: '#073642',
      text: '#3f555c',
      muted: '#586e75',
      accent: '#268bd2',
      success: '#859900',
      warning: '#cb4b16',
      danger: '#dc322f',
    },
  },
  {
    id: 'catppuccin-latte',
    name: 'Catppuccin Latte',
    kind: 'light',
    terminal: 'catppuccin-latte',
    base: {
      ground: '#dce0e8',
      panel: '#eff1f5',
      raised: '#e6e9ef',
      field: '#eff1f5',
      line: '#ccd0da',
      fg: '#4c4f69',
      text: '#4c4f69',
      muted: '#5c5f77',
      accent: '#8839ef',
      success: '#40a02b',
      warning: '#fe640b',
      danger: '#d20f39',
    },
  },
  {
    id: 'github-light',
    name: 'GitHub Light',
    kind: 'light',
    terminal: 'github-light',
    base: {
      ground: '#f6f8fa',
      panel: '#ffffff',
      raised: '#f6f8fa',
      field: '#ffffff',
      line: '#d1d9e0',
      fg: '#1f2328',
      text: '#25292e',
      muted: '#59636e',
      accent: '#0969da',
      success: '#1a7f37',
      warning: '#9a6700',
      danger: '#cf222e',
    },
  },
]

/** Accent presets offered next to the colour picker. */
export const accentPresets = ['#8b7cff', '#2f5bff', '#0078d4', '#22d3ee', '#14b8a6', '#a3e635', '#facc15', '#fb923c', '#f43f5e', '#ec4899']

/** The theme for an id (built-in or in `extra`), or the default of that kind when the id is unknown or of the other kind. */
export function findTheme(id: string, kind: Resolved, extra: AppTheme[] = []): AppTheme {
  const t = [...appThemes, ...extra].find((x) => x.id === id && x.kind === kind)
  return t ?? appThemes.find((x) => x.id === (kind === 'dark' ? DEFAULT_DARK : DEFAULT_LIGHT))!
}

// --- colour maths ---

type RGB = [number, number, number]

const HEX = /^#[0-9a-f]{6}$/i

export function isHex(c: string): boolean {
  return HEX.test(c)
}

function rgb(hex: string): RGB {
  const n = parseInt(hex.slice(1), 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

function hex([r, g, b]: RGB): string {
  return '#' + [r, g, b].map((v) => Math.round(Math.min(255, Math.max(0, v))).toString(16).padStart(2, '0')).join('')
}

/** Mixes a toward b; t = 0 gives a, 1 gives b. */
export function mix(a: string, b: string, t: number): string {
  const x = rgb(a)
  const y = rgb(b)
  return hex([x[0] + (y[0] - x[0]) * t, x[1] + (y[1] - x[1]) * t, x[2] + (y[2] - x[2]) * t])
}

function luminance(c: string): number {
  const [r, g, b] = rgb(c).map((v) => {
    const s = v / 255
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

/** WCAG contrast ratio between two colours (1–21). */
export function contrast(a: string, b: string): number {
  const x = luminance(a)
  const y = luminance(b)
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05)
}

/** Moves color toward `toward` until it reaches `ratio` against every background. */
export function ensureContrast(color: string, backgrounds: string[], ratio: number, toward: string): string {
  for (let t = 0; t <= 1.0001; t += 0.04) {
    const c = mix(color, toward, t)
    if (backgrounds.every((bg) => contrast(c, bg) >= ratio)) return c
  }
  return toward
}

// --- tokens ---

export type Tokens = Record<string, string>

/** The accent tokens for an accent colour on a theme's surfaces. */
export function accentTokens(accent: string, s: { panel: string; raised: string; fg: string; kind: Resolved }): Tokens {
  const toward = s.kind === 'dark' ? '#ffffff' : '#000000'
  const onAccent = contrast(accent, '#0b0c10') >= contrast(accent, '#ffffff') ? '#0b0c10' : '#ffffff'
  const soft = mix(s.panel, accent, s.kind === 'dark' ? 0.16 : 0.1)
  const chip = mix(s.panel, accent, s.kind === 'dark' ? 0.28 : 0.18)
  return {
    accent,
    'accent-text': ensureContrast(accent, [s.panel, s.raised, soft], 4.5, toward),
    'on-accent': onAccent,
    'accent-soft': soft,
    'accent-line': mix(s.panel, accent, s.kind === 'dark' ? 0.4 : 0.25),
    'accent-chip': chip,
    'accent-ink': ensureContrast(mix(s.fg, accent, 0.25), [soft, chip], 4.5, toward),
  }
}

/** Every design token of a theme with base colours (see app.css @theme for their uses). */
export function baseTokens(b: Base, kind: Resolved): Tokens {
  const toward = kind === 'dark' ? '#ffffff' : '#000000'
  const select = mix(b.panel, b.accent, kind === 'dark' ? 0.14 : 0.08)
  const surfaces = [b.ground, b.panel, b.raised, b.field, select]
  const danger = ensureContrast(b.danger, ['#ffffff'], 4.5, '#000000')
  const dangerText = ensureContrast(kind === 'dark' ? mix(b.danger, '#ffffff', 0.3) : b.danger, surfaces, 4.5, toward)
  const close = mix(b.panel, b.danger, kind === 'dark' ? 0.16 : 0.1)
  return {
    ground: b.ground,
    panel: b.panel,
    raised: b.raised,
    select,
    tab: kind === 'dark' ? mix(b.panel, b.fg, 0.07) : b.panel,
    'tab-ring': mix(b.line, b.fg, 0.14),
    field: b.field,
    hop: b.raised,
    line: b.line,
    strong: mix(b.line, b.fg, 0.08),
    fg: ensureContrast(b.fg, surfaces, 7, toward),
    text: ensureContrast(b.text, surfaces, 4.5, toward),
    muted: ensureContrast(b.muted, surfaces, 4.5, toward),
    subtle: ensureContrast(mix(b.muted, b.panel, 0.15), surfaces, 4.5, toward),
    success: ensureContrast(b.success, [b.panel, b.raised], 4.5, toward),
    warning: ensureContrast(b.warning, [b.panel, b.raised], 4.5, toward),
    danger,
    'danger-text': dangerText,
    close,
    'close-ink': ensureContrast(dangerText, [close], 4.5, toward),
    ...accentTokens(b.accent, { panel: b.panel, raised: b.raised, fg: b.fg, kind }),
  }
}

/** TuxShell's own surfaces (app.css), for deriving a replaced accent on them. */
const ownSurfaces = {
  dark: { panel: '#111318', raised: '#15171e', fg: '#eceef2', kind: 'dark' as const },
  light: { panel: '#ffffff', raised: '#f8f9fb', fg: '#141824', kind: 'light' as const },
}

/**
 * The tokens to set on :root for a theme and an optional accent ("" keeps the theme's).
 * TuxShell's own themes return only the accent tokens (or nothing): app.css has the rest.
 */
export function themeTokens(t: AppTheme, accent: string): Tokens {
  const a = isHex(accent) ? accent.toLowerCase() : ''
  if (!t.base) return a ? accentTokens(a, ownSurfaces[t.kind]) : {}
  const tokens = baseTokens(t.base, t.kind)
  if (a) Object.assign(tokens, accentTokens(a, { panel: t.base.panel, raised: t.base.raised, fg: t.base.fg, kind: t.kind }))
  return tokens
}

/** Colours for a theme card in Preferences: ground, panel, line, text, accent. */
export function previewColors(t: AppTheme) {
  if (!t.base) {
    return t.kind === 'dark'
      ? { ground: '#08090c', panel: '#111318', line: '#1e212a', text: '#c7cbd4', accent: '#8b7cff' }
      : { ground: '#eef0f5', panel: '#ffffff', line: '#e2e5ec', text: '#3d4454', accent: '#2f5bff' }
  }
  const b = t.base
  return { ground: b.ground, panel: b.panel, line: b.line, text: b.text, accent: b.accent }
}
