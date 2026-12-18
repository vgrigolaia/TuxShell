import type { ITheme } from '@xterm/xterm'
import type { Palette, Profile } from './settings.svelte'

export interface Scheme {
  id: string
  name: string
  theme: ITheme
}

/** xterm.js palettes per theme. */
export const terminalThemes = {
  dark: {
    background: '#0c0d12',
    foreground: '#c7cbd4',
    cursor: '#8b7cff',
    cursorAccent: '#0c0d12',
    selectionBackground: '#8b7cff55',
    black: '#1e212a',
    brightBlack: '#5c6170',
    green: '#a3e635',
    brightGreen: '#bef264',
    yellow: '#fb923c',
    brightYellow: '#fdba74',
    blue: '#7aa2ff',
    brightBlue: '#a5c0ff',
    magenta: '#8b7cff',
    brightMagenta: '#b1a7ff',
  },
  light: {
    background: '#ffffff',
    foreground: '#16181d',
    cursor: '#2f5bff',
    cursorAccent: '#ffffff',
    selectionBackground: '#2f5bff33',
    black: '#16181d',
    brightBlack: '#5e6474',
    white: '#c9ccd4',
    brightWhite: '#9aa0ad',
    red: '#c0262d',
    brightRed: '#dc2f37',
    green: '#3f6212',
    brightGreen: '#4d7c0f',
    yellow: '#a1520b',
    brightYellow: '#b4410c',
    blue: '#1d4ed8',
    brightBlue: '#2563eb',
    magenta: '#5b4be0',
    brightMagenta: '#7262f0',
    cyan: '#0e7490',
    brightCyan: '#0891b2',
  },
}

/** Builds a palette from the 16 ANSI colours (normal then bright). */
function ansi(
  base: {
    background: string
    foreground: string
    cursor: string
    selection: string
  },
  c: string[],
): ITheme {
  const names = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white'] as const
  const theme: ITheme = {
    background: base.background,
    foreground: base.foreground,
    cursor: base.cursor,
    cursorAccent: base.background,
    selectionBackground: base.selection,
  }
  names.forEach((n, i) => {
    theme[n] = c[i]
    theme[`bright${n[0].toUpperCase()}${n.slice(1)}` as keyof ITheme] = c[i + 8] as never
  })
  return theme
}

const solarized = ['#073642', '#dc322f', '#859900', '#b58900', '#268bd2', '#d33682', '#2aa198', '#eee8d5', '#002b36', '#cb4b16', '#586e75', '#657b83', '#839496', '#6c71c4', '#93a1a1', '#fdf6e3']

/** Well-known terminal colour schemes. "auto" (follow the app theme) is handled by schemeTheme. */
export const schemes: Scheme[] = [
  { id: 'tuxshell-dark', name: 'TuxShell Dark', theme: terminalThemes.dark },
  { id: 'tuxshell-light', name: 'TuxShell Light', theme: terminalThemes.light },
  {
    id: 'solarized-dark',
    name: 'Solarized Dark',
    theme: ansi(
      {
        background: '#002b36',
        foreground: '#839496',
        cursor: '#93a1a1',
        selection: '#073642',
      },
      solarized,
    ),
  },
  {
    id: 'solarized-light',
    name: 'Solarized Light',
    theme: ansi(
      {
        background: '#fdf6e3',
        foreground: '#657b83',
        cursor: '#586e75',
        selection: '#eee8d5',
      },
      solarized,
    ),
  },
  {
    id: 'dracula',
    name: 'Dracula',
    theme: ansi(
      {
        background: '#282a36',
        foreground: '#f8f8f2',
        cursor: '#f8f8f2',
        selection: '#44475a',
      },
      ['#21222c', '#ff5555', '#50fa7b', '#f1fa8c', '#bd93f9', '#ff79c6', '#8be9fd', '#f8f8f2', '#6272a4', '#ff6e6e', '#69ff94', '#ffffa5', '#d6acff', '#ff92df', '#a4ffff', '#ffffff'],
    ),
  },
  {
    id: 'nord',
    name: 'Nord',
    theme: ansi(
      {
        background: '#2e3440',
        foreground: '#d8dee9',
        cursor: '#d8dee9',
        selection: '#434c5e',
      },
      ['#3b4252', '#bf616a', '#a3be8c', '#ebcb8b', '#81a1c1', '#b48ead', '#88c0d0', '#e5e9f0', '#4c566a', '#bf616a', '#a3be8c', '#ebcb8b', '#81a1c1', '#b48ead', '#8fbcbb', '#eceff4'],
    ),
  },
  {
    id: 'gruvbox-dark',
    name: 'Gruvbox Dark',
    theme: ansi(
      {
        background: '#282828',
        foreground: '#ebdbb2',
        cursor: '#ebdbb2',
        selection: '#504945',
      },
      ['#282828', '#cc241d', '#98971a', '#d79921', '#458588', '#b16286', '#689d6a', '#a89984', '#928374', '#fb4934', '#b8bb26', '#fabd2f', '#83a598', '#d3869b', '#8ec07c', '#ebdbb2'],
    ),
  },
  {
    id: 'one-dark',
    name: 'One Dark',
    theme: ansi(
      {
        background: '#282c34',
        foreground: '#abb2bf',
        cursor: '#528bff',
        selection: '#3e4451',
      },
      ['#3f4451', '#e06c75', '#98c379', '#e5c07b', '#61afef', '#c678dd', '#56b6c2', '#d7dae0', '#5c6370', '#e06c75', '#98c379', '#e5c07b', '#61afef', '#c678dd', '#56b6c2', '#ffffff'],
    ),
  },
  {
    id: 'tango-dark',
    name: 'Tango Dark',
    theme: ansi(
      {
        background: '#2e3436',
        foreground: '#d3d7cf',
        cursor: '#d3d7cf',
        selection: '#555753',
      },
      ['#2e3436', '#cc0000', '#4e9a06', '#c4a000', '#3465a4', '#75507b', '#06989a', '#d3d7cf', '#555753', '#ef2929', '#8ae234', '#fce94f', '#729fcf', '#ad7fa8', '#34e2e2', '#eeeeec'],
    ),
  },
  {
    id: 'dark-modern',
    name: 'Dark Modern',
    theme: ansi(
      { background: '#181818', foreground: '#cccccc', cursor: '#aeafad', selection: '#264f78' },
      ['#000000', '#cd3131', '#0dbc79', '#e5e510', '#2472c8', '#bc3fbc', '#11a8cd', '#e5e5e5', '#666666', '#f14c4c', '#23d18b', '#f5f543', '#3b8eea', '#d670d6', '#29b8db', '#e5e5e5'],
    ),
  },
  {
    id: 'light-modern',
    name: 'Light Modern',
    theme: ansi(
      { background: '#ffffff', foreground: '#3b3b3b', cursor: '#005fb8', selection: '#add6ff' },
      ['#000000', '#cd3131', '#107c10', '#949800', '#0451a5', '#bc05bc', '#0598bc', '#555555', '#666666', '#cd3131', '#14ce14', '#b5ba00', '#0451a5', '#bc05bc', '#0598bc', '#a5a5a5'],
    ),
  },
  {
    id: 'catppuccin-mocha',
    name: 'Catppuccin Mocha',
    theme: ansi(
      { background: '#1e1e2e', foreground: '#cdd6f4', cursor: '#f5e0dc', selection: '#585b70' },
      ['#45475a', '#f38ba8', '#a6e3a1', '#f9e2af', '#89b4fa', '#f5c2e7', '#94e2d5', '#bac2de', '#585b70', '#f38ba8', '#a6e3a1', '#f9e2af', '#89b4fa', '#f5c2e7', '#94e2d5', '#a6adc8'],
    ),
  },
  {
    id: 'catppuccin-latte',
    name: 'Catppuccin Latte',
    theme: ansi(
      { background: '#eff1f5', foreground: '#4c4f69', cursor: '#dc8a78', selection: '#acb0be' },
      ['#5c5f77', '#d20f39', '#40a02b', '#df8e1d', '#1e66f5', '#ea76cb', '#179299', '#acb0be', '#6c6f85', '#d20f39', '#40a02b', '#df8e1d', '#1e66f5', '#ea76cb', '#179299', '#bcc0cc'],
    ),
  },
  {
    id: 'tokyo-night',
    name: 'Tokyo Night',
    theme: ansi(
      { background: '#1a1b26', foreground: '#c0caf5', cursor: '#c0caf5', selection: '#33467c' },
      ['#15161e', '#f7768e', '#9ece6a', '#e0af68', '#7aa2f7', '#bb9af7', '#7dcfff', '#a9b1d6', '#414868', '#f7768e', '#9ece6a', '#e0af68', '#7aa2f7', '#bb9af7', '#7dcfff', '#c0caf5'],
    ),
  },
  {
    id: 'github-dark',
    name: 'GitHub Dark',
    theme: ansi(
      { background: '#0d1117', foreground: '#c9d1d9', cursor: '#2f81f7', selection: '#264f78' },
      ['#484f58', '#ff7b72', '#3fb950', '#d29922', '#58a6ff', '#bc8cff', '#39c5cf', '#b1bac4', '#6e7681', '#ffa198', '#56d364', '#e3b341', '#79c0ff', '#d2a8ff', '#56d4dd', '#ffffff'],
    ),
  },
  {
    id: 'github-light',
    name: 'GitHub Light',
    theme: ansi(
      { background: '#ffffff', foreground: '#1f2328', cursor: '#0969da', selection: '#b6d7ff' },
      ['#24292f', '#cf222e', '#116329', '#4d2d00', '#0969da', '#8250df', '#1b7c83', '#6e7781', '#57606a', '#a40e26', '#1a7f37', '#633c01', '#218bff', '#a475f9', '#3192aa', '#8c959f'],
    ),
  },
]

/** The xterm palette for a scheme id; "auto" or an unknown id uses `auto` (the app theme's palette). */
export function schemeTheme(id: string, auto: ITheme): ITheme {
  return schemes.find((s) => s.id === id)?.theme ?? auto
}

/** A background to paint around the terminal, or undefined to keep the panel colour. */
export function schemeBackground(id: string): string | undefined {
  return schemes.find((s) => s.id === id)?.theme.background
}

/** The xterm palette of a custom scheme. */
export function paletteTheme(p: Palette): ITheme {
  return ansi({ background: p.background, foreground: p.foreground, cursor: p.cursor, selection: p.selection }, p.colors ?? [])
}

/** A profile's xterm palette ("custom" uses its own palette). */
export function profileTheme(p: Profile, auto: ITheme): ITheme {
  return p.colorScheme === 'custom' ? paletteTheme(p.palette) : schemeTheme(p.colorScheme, auto)
}

/** A profile's colour behind the terminal, or undefined for the panel colour. */
export function profileBackground(p: Profile): string | undefined {
  return p.colorScheme === 'custom' ? p.palette.background : schemeBackground(p.colorScheme)
}

/** The ANSI colour names in palette order, for editors. */
export const ansiNames = ['Black', 'Red', 'Green', 'Yellow', 'Blue', 'Magenta', 'Cyan', 'White']
