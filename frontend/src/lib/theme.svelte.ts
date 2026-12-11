import type { ITheme } from '@xterm/xterm'
import { DEFAULT_DARK, DEFAULT_LIGHT, findTheme, isHex, themeTokens, type AppTheme, type Resolved } from './appThemes'
import { paletteTheme, schemeTheme, terminalThemes } from './schemes'
import type { CustomTheme } from '../../bindings/github.com/vgrigolaia/tuxshell/internal/settings/models'

export type ThemeMode = 'dark' | 'light' | 'system'
export type { Resolved }

/** The app's look: mode, the theme used in each mode, and an optional accent colour. */
export interface Look {
  mode: ThemeMode
  dark: string
  light: string
  /** "#rrggbb", or "" for the theme's own accent. */
  accent: string
  /** Themes imported from VS Code theme files. */
  custom: CustomTheme[]
}

/** An imported theme as an app theme. */
function asAppTheme(c: CustomTheme): AppTheme {
  return {
    id: c.id,
    name: c.name,
    kind: c.kind === 'light' ? 'light' : 'dark',
    note: 'Imported',
    terminal: '',
    base: c.colors,
    terminalTheme: paletteTheme(c.terminal),
    imported: true,
  }
}

// A cache of the saved look, read synchronously so the first paint has the right colours.
// Older versions stored only the mode as a plain string.
const KEY = 'tuxshell.theme'

function readCache(): Partial<Look> {
  try {
    const saved = localStorage.getItem(KEY)
    if (!saved) return {}
    if (saved === 'dark' || saved === 'light' || saved === 'system') return { mode: saved }
    const v = JSON.parse(saved)
    return typeof v === 'object' && v ? v : {}
  } catch {
    return {}
  }
}

// The cache is ours, but a broken entry must not break the first paint.
function validCustom(c: CustomTheme): boolean {
  if (!c || typeof c !== 'object' || typeof c.id !== 'string' || !c.colors || !c.terminal) return false
  return Object.values(c.colors).every((v) => typeof v === 'string' && isHex(v))
}

const isMode = (m: unknown): m is ThemeMode => m === 'dark' || m === 'light' || m === 'system'

/** App colour theme. Dark is the default; "system" follows the desktop setting. */
class Theme {
  mode = $state<ThemeMode>('dark')
  dark = $state(DEFAULT_DARK)
  light = $state(DEFAULT_LIGHT)
  accent = $state('')
  custom = $state<CustomTheme[]>([])
  private systemLight = $state(false)
  // Token names set inline on :root by the last apply, so they can be cleared.
  private applied: string[] = []

  resolved = $derived<Resolved>(this.mode === 'system' ? (this.systemLight ? 'light' : 'dark') : this.mode)

  /** Imported themes, ready to list next to the built-in ones. */
  imported = $derived<AppTheme[]>(this.custom.map(asAppTheme))

  /** The theme in use now. */
  current = $derived<AppTheme>(findTheme(this.resolved === 'dark' ? this.dark : this.light, this.resolved, this.imported))

  /** The terminal palette for profiles set to "Match app theme". */
  terminal = $derived<ITheme>(this.terminalFor())

  constructor() {
    const c = readCache()
    if (isMode(c.mode)) this.mode = c.mode
    if (typeof c.dark === 'string') this.dark = c.dark
    if (typeof c.light === 'string') this.light = c.light
    if (typeof c.accent === 'string' && (c.accent === '' || isHex(c.accent))) this.accent = c.accent
    if (Array.isArray(c.custom)) this.custom = c.custom.filter(validCustom)
    const mq = window.matchMedia('(prefers-color-scheme: light)')
    this.systemLight = mq.matches
    mq.addEventListener('change', (e) => (this.systemLight = e.matches))
    // Apply before first paint to avoid a flash of the wrong theme.
    this.apply()
    $effect.root(() => {
      $effect(() => this.apply())
    })
  }

  private terminalFor(): ITheme {
    const base = this.current.terminalTheme ?? schemeTheme(this.current.terminal, terminalThemes[this.resolved])
    if (!isHex(this.accent)) return base
    return { ...base, cursor: this.accent, selectionBackground: this.accent + '55' }
  }

  private apply() {
    const root = document.documentElement
    root.dataset.theme = this.resolved
    const tokens = themeTokens(this.current, this.accent)
    for (const name of this.applied) if (!(name in tokens)) root.style.removeProperty(`--color-${name}`)
    for (const [name, value] of Object.entries(tokens)) root.style.setProperty(`--color-${name}`, value)
    this.applied = Object.keys(tokens)
  }

  /** Changes any part of the look and caches it for the next start. */
  set(look: Partial<Look>) {
    if (isMode(look.mode)) this.mode = look.mode
    if (typeof look.dark === 'string' && look.dark) this.dark = look.dark
    if (typeof look.light === 'string' && look.light) this.light = look.light
    if (typeof look.accent === 'string') this.accent = isHex(look.accent) ? look.accent.toLowerCase() : ''
    if (Array.isArray(look.custom)) this.custom = look.custom.filter(validCustom)
    try {
      const cache: Look = { mode: this.mode, dark: this.dark, light: this.light, accent: this.accent, custom: this.custom }
      localStorage.setItem(KEY, JSON.stringify(cache))
    } catch {
      // Not persisted this time; the choice still applies now.
    }
  }
}

export const theme = new Theme()
