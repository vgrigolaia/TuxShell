<script lang="ts">
  import { isMac, isWindows, keyringName, keys } from '../platform'
  import { onMount } from 'svelte'
  import { BUNDLED_FONT, DEFAULT_PROFILE, defaultPalette, limits, loginShells, prefs, systemFonts, type Palette, type Profile } from '../settings.svelte'
  import { ansiNames, paletteTheme, profileTheme, schemes, schemeTheme } from '../schemes'
  import { backgroundImages } from '../profiles.svelte'
  import { theme } from '../theme.svelte'
  import { accentPresets, appThemes, previewColors, type AppTheme } from '../appThemes'
  import Icon from './Icon.svelte'
  import { hostStatus } from '../status.svelte'
  import { updates, VERSION } from '../updates.svelte'
  import { Browser, Clipboard, Window } from '@wailsio/runtime'
  import * as Terminals from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/terminal/service'
  import * as UpdateService from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/updates/service'
  import type { System } from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/updates/models'
  import Logo from './Logo.svelte'
  import ExportHosts from './ExportHosts.svelte'
  import ShortcutsSettings from './ShortcutsSettings.svelte'
  import SshKeys from './SshKeys.svelte'
  import AppLockSettings from './AppLockSettings.svelte'
  import { keybindings } from '../keybindings.svelte'
  import { logins } from '../logins.svelte'
  import { onePassword } from '../onepassword.svelte'
  import { keePassXC } from '../keepassxc.svelte'
  import * as Login from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/login/service'
  import { hostStore } from '../hosts.svelte'
  import * as HostIO from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/hostio/service'
  import * as SettingsService from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/settings/service'
  import * as Recordings from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/recordings/service'
  import * as VSTheme from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/vstheme/service'
  import { MAX_GPU, perf } from '../perf.svelte'

  const REPO = 'https://github.com/vgrigolaia/TuxShell'

  interface Props {
    onClose: () => void
    /** Opens the import window (it stacks over Preferences). */
    onImport: () => void
  }
  let { onClose, onImport }: Props = $props()

  type Section = 'profiles' | 'text' | 'cursor' | 'colours' | 'scrolling' | 'bell' | 'command' | 'general' | 'appearance' | 'hosts' | 'security' | 'shortcuts' | 'about'
  // Profile sections edit the profile chosen at their top; app sections apply everywhere.
  const groups: { label: string; sections: { id: Section; label: string }[] }[] = [
    {
      label: 'Terminal profile',
      sections: [
        { id: 'profiles', label: 'Profiles' },
        { id: 'text', label: 'Text' },
        { id: 'cursor', label: 'Cursor' },
        { id: 'colours', label: 'Colours' },
        { id: 'scrolling', label: 'Scrolling' },
        { id: 'bell', label: 'Bell' },
        { id: 'command', label: 'Command & keys' },
      ],
    },
    {
      label: 'App',
      sections: [
        { id: 'general', label: 'General' },
        { id: 'appearance', label: 'Appearance' },
        { id: 'hosts', label: 'Hosts' },
        { id: 'security', label: 'Security' },
        { id: 'shortcuts', label: 'Shortcuts' },
        { id: 'about', label: 'About' },
      ],
    },
  ]
  // Picking a theme of the other kind switches the mode to it, unless the mode follows the system.
  function pickTheme(th: AppTheme) {
    const look = th.kind === 'dark' ? { dark: th.id } : { light: th.id }
    prefs.setLook(theme.mode === 'system' || theme.mode === th.kind ? look : { ...look, mode: th.kind })
  }

  let themeError = $state('')
  let importingTheme = $state(false)
  async function importTheme() {
    themeError = ''
    importingTheme = true
    try {
      const t = await VSTheme.Import()
      if (t) prefs.addCustomTheme(t)
    } catch (e) {
      themeError = e instanceof Error ? e.message : String(e)
    } finally {
      importingTheme = false
    }
  }

  const profileSections: Section[] = ['text', 'cursor', 'colours', 'scrolling', 'bell', 'command']
  let section = $state<Section>('text')
  let dialog: HTMLDialogElement
  let fonts = $state<string[] | null>(null)
  let shells = $state<string[]>([])
  let confirmReset = $state(false)
  let templateSaved = $state('')
  let confirmForget = $state(false)
  let forgetError = $state('')

  $effect(() => {
    if (section === 'security') {
      void logins.refresh()
      void onePassword.refresh()
      void keePassXC.refresh()
    }
  })

  async function setSavePasswords(on: boolean) {
    forgetError = ''
    if (on || logins.status.saved === 0) {
      prefs.setSavePasswords(on)
      confirmForget = false
      return
    }
    confirmForget = true
  }

  async function forgetAndTurnOff() {
    try {
      await Login.ForgetAll()
      prefs.setSavePasswords(false)
      confirmForget = false
      await Promise.all([logins.refresh(), hostStore.load()])
    } catch (e) {
      forgetError = e instanceof Error ? e.message : String(e)
    }
  }
  const id = $props.id()

  // The profile being edited; a deleted one falls back to the default.
  let editingId = $state(DEFAULT_PROFILE)
  const editing = $derived(prefs.value.profiles?.some((p) => p.id === editingId) ? editingId : DEFAULT_PROFILE)
  const t = $derived(prefs.profile(editing))
  // App-wide terminal settings.
  const g = $derived(prefs.value.terminal)
  const setP = (patch: Partial<Profile>) => prefs.updateProfile(editing, patch)
  const editingName = $derived(editing === DEFAULT_PROFILE ? 'Default' : (prefs.value.profiles?.find((p) => p.id === editing)?.name ?? 'Default'))
  const hostsUsing = (pid: string) => hostStore.all.filter((h) => (h.profile || DEFAULT_PROFILE) === pid).length

  let bgError = $state('')
  async function chooseBackground() {
    bgError = ''
    try {
      const name = await backgroundImages.choose()
      if (name) setP({ background: name })
    } catch (e) {
      bgError = e instanceof Error ? e.message : String(e)
    }
  }

  function setPaletteColor(key: keyof Palette, value: string, index = 0) {
    const pal: Palette = { ...(t.palette ?? defaultPalette()), colors: [...(t.palette?.colors ?? defaultPalette().colors ?? [])] }
    if (key === 'colors') pal.colors![index] = value
    else (pal as unknown as Record<string, string>)[key] = value
    setP({ palette: pal, colorScheme: 'custom' })
  }

  /** Starts a custom palette from the scheme shown now. */
  function customize() {
    const th = profileTheme(t, theme.terminal)
    const names = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white'] as const
    const colors = [...names.map((n) => th[n]), ...names.map((n) => th[`bright${n[0].toUpperCase()}${n.slice(1)}` as 'brightBlack'])]
    const hex = (c: string | undefined, d: string) => (c && /^#[0-9a-fA-F]{6}$/.test(c) ? c.toLowerCase() : d)
    const d = defaultPalette()
    setP({
      colorScheme: 'custom',
      palette: {
        background: hex(th.background, d.background),
        foreground: hex(th.foreground, d.foreground),
        cursor: hex(th.cursor, d.cursor),
        selection: hex(th.selectionBackground, d.selection),
        colors: colors.map((c, i) => hex(c, d.colors![i])),
      },
    })
  }

  let newName = $state('')
  function addProfile(from: string) {
    const base = from === DEFAULT_PROFILE ? 'Default' : (prefs.value.profiles?.find((p) => p.id === from)?.name ?? 'Profile')
    const name = newName.trim() || (from === DEFAULT_PROFILE && !newName.trim() ? 'New profile' : `${base} copy`)
    editingId = prefs.addProfile(name.slice(0, 40), from)
    newName = ''
  }
  let confirmDelete = $state<string | null>(null)

  const headerColors = ['#8b7cff', '#22d3ee', '#a3e635', '#facc15', '#fb923c', '#f43f5e', '#ec4899', '#94a3b8']
  const fontMissing = $derived(!!fonts && !!t.fontFamily && t.fontFamily !== BUNDLED_FONT && !fonts.includes(t.fontFamily))
  const weights = [100, 200, 300, 400, 500, 600, 700, 800, 900]

  // Where settings and recordings are kept (in ~/.var/app/… for the Flatpak).
  let files = $state({
    settings: isMac ? '~/Library/Application Support/TuxShell/settings.json' : '~/.config/tuxshell/settings.json',
    recordings: isMac ? '~/Library/Application Support/TuxShell/recordings' : '~/.local/share/tuxshell/recordings',
  })

  // Wayland gives apps no way to stay on top, so the option is off there.
  let displayServer = $state('')
  const noOnTop = $derived(displayServer === 'Wayland')
  function setOnTop(on: boolean) {
    prefs.setWindow({ alwaysOnTop: on })
    void Window.SetAlwaysOnTop(on)
  }

  onMount(() => {
    dialog.showModal()
    void Terminals.DisplayServer().then((d) => (displayServer = d), () => {})
    void UpdateService.System().then((s) => (system = s), () => {})
    void systemFonts().then((l) => (fonts = l))
    void loginShells().then((l) => (shells = l))
    void Promise.all([SettingsService.File(), Recordings.Folder()]).then(
      ([settings, recordings]) => (files = { settings, recordings }),
      () => {},
    )
  })

  function setNumber(key: keyof Profile, raw: string, [lo, hi]: readonly [number, number]) {
    const v = Number(raw)
    if (raw.trim() !== '' && Number.isFinite(v)) setP({ [key]: Math.min(Math.max(v, lo), hi) })
  }

  const label = 'mb-1.5 block text-xs font-medium text-muted'
  const field = 'h-9 rounded-lg border border-line bg-ground px-2.5 text-[13px] text-fg focus:border-accent focus:outline-none'
  const check = 'flex items-start gap-2.5 text-[13px]'
  const hint = 'mt-0.5 block text-xs text-subtle'

  // About → Performance.
  const rendererKinds = $derived(Object.values(perf.renderer))
  const gpuCount = $derived(rendererKinds.filter((k) => k === 'gpu').length)

  // Plain text for a bug report: no host names, paths or anything typed.
  let system = $state<System | null>(null)
  const systemLine = $derived(
    [system ? `${system.os} (${system.arch})` : navigator.platform || 'unknown', displayServer, system && `installed as ${system.install}`]
      .filter(Boolean)
      .join(' · '),
  )
  let diagCopied = $state(false)
  async function copyDiagnostics() {
    const lines = [
      `TuxShell ${VERSION}`,
      `System: ${systemLine}`,
      `SSH: ${system?.ssh || 'unknown'}`,
      `Web view: ${navigator.userAgent}`,
      `Typing: ${perf.echo ? `${Math.round(perf.echo.avgMs)} ms echo (last ${Math.round(perf.echo.lastMs)} ms)` : 'not measured'}`,
      `Tab switch: ${perf.tabSwitch ? `${Math.round(perf.tabSwitch.avg)} ms average, last ${Math.round(perf.tabSwitch.last)} ms` : 'not measured'}`,
      `New tab: ${perf.newTab ? `${Math.round(perf.newTab.avg)} ms average; last: font ${Math.round(perf.newTab.last.font)}, terminal ${Math.round(perf.newTab.last.terminal)}, graphics ${Math.round(perf.newTab.last.gpu)}, start ${Math.round(perf.newTab.last.start)}, first output ${Math.round(perf.newTab.last.output)} ms` : 'not measured'}`,
      `Graphics: ${gpuCount} of ${rendererKinds.length} terminals on the GPU (limit ${MAX_GPU})`,
      `Pauses: ${perf.freezes.length ? perf.freezes.map((f) => `${new Date(f.at).toLocaleTimeString()} ${f.ms} ms`).join(', ') : 'none'}`,
    ]
    await Clipboard.SetText(lines.join('\n'))
    diagCopied = true
    setTimeout(() => (diagCopied = false), 1500)
  }

  // Opens GitHub's bug form with the version and system already filled in.
  function reportProblem() {
    const q = new URLSearchParams({ template: 'bug_report.yml', version: VERSION, system: `${systemLine}${system?.ssh ? ` · ${system.ssh}` : ''}` })
    void Browser.OpenURL(`${REPO}/issues/new?${q}`)
  }
</script>

<dialog
  bind:this={dialog}
  aria-labelledby="{id}-title"
  class="m-auto flex h-[min(600px,90vh)] w-[min(820px,94vw)] flex-col overflow-hidden rounded-2xl border border-line bg-panel p-0 text-fg shadow-2xl backdrop:bg-black/60"
  onclose={onClose}
  oncancel={(e) => keybindings.recording && e.preventDefault()}
>
  <header class="flex items-center gap-3 border-b border-line px-5 py-3.5">
    <span class="text-accent"><Icon name="gear" size={16} /></span>
    <h2 id="{id}-title" class="flex-1 font-display text-[15px] font-semibold">Preferences</h2>
    <button class="grid size-7 place-items-center rounded-lg text-muted hover:bg-raised hover:text-fg" aria-label="Close preferences" onclick={() => dialog.close()}>
      <Icon name="x" size={14} />
    </button>
  </header>

  <div class="flex min-h-0 flex-1">
    <nav aria-label="Preference sections" class="w-44 shrink-0 overflow-y-auto border-r border-line p-2">
      {#each groups as grp (grp.label)}
        <h3 class="px-3 pt-2 pb-1 text-[10px] font-semibold tracking-wider text-subtle uppercase">{grp.label}</h3>
        <ul class="mb-2">
          {#each grp.sections as s (s.id)}
            <li>
              <button
                class="w-full rounded-lg px-3 py-1.5 text-left text-[13px] {section === s.id ? 'bg-raised font-medium text-fg' : 'text-muted hover:bg-raised/60 hover:text-fg'}"
                aria-current={section === s.id ? 'page' : undefined}
                onclick={() => (section = s.id)}
              >
                {s.label}
              </button>
            </li>
          {/each}
        </ul>
      {/each}
    </nav>

    <div class="min-w-0 flex-1 overflow-y-auto px-6 py-5">
      {#if profileSections.includes(section)}
        <div class="mb-5 flex items-center gap-2 rounded-xl border border-line bg-ground/60 px-3 py-2">
          <label class="text-xs font-medium text-muted" for="{id}-editing">Editing profile</label>
          <select id="{id}-editing" class="{field} h-8 min-w-0 flex-1" value={editing} onchange={(e) => (editingId = e.currentTarget.value)}>
            <option value={DEFAULT_PROFILE}>Default</option>
            {#each prefs.value.profiles ?? [] as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
          </select>
          <button class="rounded-lg px-2.5 py-1.5 text-xs text-muted hover:bg-raised hover:text-fg" onclick={() => (section = 'profiles')}>Manage…</button>
        </div>
      {/if}
      {#if section === 'profiles'}
        <h3 class="sr-only">Profiles</h3>
        <p class="text-[13px] text-muted">
          A profile is a set of terminal settings: text, cursor, colours, background, scrolling, bell and a command to run on connect. Pick one per host in the host form. Local tabs and hosts
          without a profile use <span class="text-fg">Default</span>.
        </p>
        <ul class="mt-4 divide-y divide-line rounded-xl border border-line">
          {#each [{ id: DEFAULT_PROFILE, name: 'Default' }, ...(prefs.value.profiles ?? [])] as p (p.id)}
            {@const isDefault = p.id === DEFAULT_PROFILE}
            {@const pal = profileTheme(prefs.profile(p.id), theme.terminal)}
            <li class="flex items-center gap-3 px-3 py-2.5">
              <span class="grid size-8 shrink-0 place-items-center rounded-lg border border-line font-mono text-[11px]" style:background={pal.background} style:color={pal.green} aria-hidden="true">$_</span>
              {#if isDefault}
                <span class="min-w-0 flex-1 text-[13px] font-medium">Default</span>
              {:else}
                <input
                  class="{field} h-8 min-w-0 flex-1"
                  aria-label="Profile name"
                  maxlength="40"
                  value={p.name}
                  onchange={(e) => e.currentTarget.value.trim() && prefs.renameProfile(p.id, e.currentTarget.value.trim())}
                />
              {/if}
              <span class="shrink-0 text-xs text-subtle">{isDefault ? 'local tabs + ' : ''}{hostsUsing(p.id)} host{hostsUsing(p.id) === 1 ? '' : 's'}</span>
              <button
                class="rounded-lg px-2 py-1 text-xs text-muted hover:bg-raised hover:text-fg"
                onclick={() => {
                  editingId = p.id
                  section = 'text'
                }}>Edit</button
              >
              <button class="rounded-lg px-2 py-1 text-xs text-muted hover:bg-raised hover:text-fg" onclick={() => addProfile(p.id)} aria-label="Duplicate {p.name}">Duplicate</button>
              {#if !isDefault}
                {#if confirmDelete === p.id}
                  <button class="rounded-lg bg-danger px-2 py-1 text-xs font-medium text-white hover:bg-danger/90" onclick={() => (prefs.deleteProfile(p.id), (confirmDelete = null))}>Delete</button>
                  <button class="rounded-lg px-2 py-1 text-xs text-muted hover:bg-raised" onclick={() => (confirmDelete = null)}>Keep</button>
                {:else}
                  <button class="grid size-7 place-items-center rounded-lg text-muted hover:bg-raised hover:text-danger" aria-label="Delete {p.name}" onclick={() => (confirmDelete = p.id)}><Icon name="trash" size={14} /></button>
                {/if}
              {/if}
            </li>
          {/each}
        </ul>
        {#if confirmDelete}
          <p class="mt-2 text-xs text-muted" role="status">Hosts using it will use Default instead.</p>
        {/if}
        <form
          class="mt-4 flex items-center gap-2"
          onsubmit={(e) => {
            e.preventDefault()
            addProfile(DEFAULT_PROFILE)
          }}
        >
          <input class="{field} w-64" placeholder="New profile name, e.g. Production" maxlength="40" aria-label="New profile name" bind:value={newName} />
          <button class="rounded-lg bg-accent px-3 py-2 text-xs font-medium text-on-accent hover:bg-accent/90" disabled={(prefs.value.profiles?.length ?? 0) >= 50}>New profile</button>
          <span class="text-xs text-subtle">Starts as a copy of Default.</span>
        </form>
      {:else if section === 'text'}
        <h3 class="sr-only">Text</h3>
        <div class="grid grid-cols-2 gap-x-5 gap-y-4">
          <div class="col-span-2">
            <label class={label} for="{id}-font">Font</label>
            <select id="{id}-font" class="{field} w-full" value={t.fontFamily || BUNDLED_FONT} onchange={(e) => setP({ fontFamily: e.currentTarget.value === BUNDLED_FONT ? '' : e.currentTarget.value })}>
              <optgroup label="Bundled">
                <option value={BUNDLED_FONT}>JetBrains Mono (default)</option>
              </optgroup>
              {#if fontMissing}
                <option value={t.fontFamily}>{t.fontFamily} (not installed)</option>
              {/if}
              <optgroup label={fonts === null ? 'Installed (loading…)' : `Installed monospace fonts (${fonts.length})`}>
                {#each fonts ?? [] as f (f)}
                  <option value={f}>{f}</option>
                {/each}
              </optgroup>
            </select>
            {#if fontMissing}
              <p class="mt-1 text-xs text-warning">This font isn't installed, so terminals use JetBrains Mono.</p>
            {/if}
          </div>

          <div>
            <label class={label} for="{id}-size">Size</label>
            <div class="flex items-center gap-1.5">
              <button class="{field} w-9 px-0 hover:bg-raised" aria-label="Smaller text" onclick={() => setP({ fontSize: Math.max(t.fontSize - 1, limits.fontSize[0]) })}>−</button>
              <input id="{id}-size" type="number" class="{field} w-20 text-center" min={limits.fontSize[0]} max={limits.fontSize[1]} value={t.fontSize} oninput={(e) => setNumber('fontSize', e.currentTarget.value, limits.fontSize)} />
              <button class="{field} w-9 px-0 hover:bg-raised" aria-label="Larger text" onclick={() => setP({ fontSize: Math.min(t.fontSize + 1, limits.fontSize[1]) })}>+</button>
              <span class="text-xs text-subtle">px</span>
            </div>
            {#if prefs.zoom}
              <p class="mt-1 text-xs text-subtle">
                Zoomed to {prefs.fontSize}px ·
                <button class="underline hover:text-fg" onclick={() => (prefs.zoom = 0)}>{keybindings.title('reset', 'zoomReset')}</button>
              </p>
            {/if}
          </div>

          <div>
            <label class={label} for="{id}-letter">Letter spacing</label>
            <div class="flex items-center gap-1.5">
              <input id="{id}-letter" type="number" class="{field} w-20 text-center" min={limits.letterSpacing[0]} max={limits.letterSpacing[1]} value={t.letterSpacing} oninput={(e) => setNumber('letterSpacing', e.currentTarget.value, limits.letterSpacing)} />
              <span class="text-xs text-subtle">px</span>
            </div>
          </div>

          <div class="col-span-2">
            <label class={label} for="{id}-line">Line spacing <span class="font-mono text-subtle">{t.lineHeight.toFixed(2)}</span></label>
            <input id="{id}-line" type="range" class="w-full accent-accent" min={limits.lineHeight[0]} max={limits.lineHeight[1]} step="0.05" value={t.lineHeight} oninput={(e) => setNumber('lineHeight', e.currentTarget.value, limits.lineHeight)} />
          </div>

          <div>
            <label class={label} for="{id}-weight">Weight</label>
            <select id="{id}-weight" class="{field} w-full" value={t.fontWeight} onchange={(e) => setP({ fontWeight: Number(e.currentTarget.value) })}>
              {#each weights as w (w)}<option value={w}>{w}{w === 400 ? ' (normal)' : ''}</option>{/each}
            </select>
          </div>
          <div>
            <label class={label} for="{id}-bold">Bold weight</label>
            <select id="{id}-bold" class="{field} w-full" value={t.fontWeightBold} onchange={(e) => setP({ fontWeightBold: Number(e.currentTarget.value) })}>
              {#each weights as w (w)}<option value={w}>{w}{w === 700 ? ' (bold)' : ''}</option>{/each}
            </select>
          </div>
        </div>
        {@render preview()}
      {:else if section === 'cursor'}
        <fieldset>
          <legend class={label}>Cursor shape</legend>
          <div class="flex gap-2">
            {#each [['block', 'Block'], ['bar', 'Bar'], ['underline', 'Underline']] as [value, name] (value)}
              <label class="flex flex-1 cursor-pointer flex-col items-center gap-2 rounded-xl border px-3 py-3 text-[13px] {t.cursorStyle === value ? 'border-accent bg-accent/10' : 'border-line hover:bg-raised'}">
                <input type="radio" class="sr-only" name="{id}-cursor" {value} checked={t.cursorStyle === value} onchange={() => setP({ cursorStyle: value })} />
                <span class="flex h-6 items-end font-mono text-base" aria-hidden="true">
                  $&nbsp;<span class={value === 'block' ? 'h-5 w-2.5 bg-accent' : value === 'bar' ? 'h-5 w-0.5 bg-accent' : 'mb-0.5 h-0.5 w-2.5 bg-accent'}></span>
                </span>
                {name}
              </label>
            {/each}
          </div>
        </fieldset>
        <label class="{check} mt-5">
          <input type="checkbox" class="mt-0.5 accent-accent" checked={t.cursorBlink} onchange={(e) => setP({ cursorBlink: e.currentTarget.checked })} />
          <span>Blinking cursor</span>
        </label>
      {:else if section === 'colours'}
        <fieldset>
          <legend class={label}>Terminal colours</legend>
          <div class="grid grid-cols-3 gap-2">
            {#each [{ id: 'auto', name: 'Match app theme' }, ...schemes, { id: 'custom', name: 'Custom' }] as s (s.id)}
              {@const palette = s.id === 'custom' ? paletteTheme(t.palette ?? defaultPalette()) : schemeTheme(s.id, theme.terminal)}
              <label class="cursor-pointer rounded-xl border p-1.5 text-xs {t.colorScheme === s.id ? 'border-accent ring-1 ring-accent' : 'border-line hover:border-subtle'}">
                <input type="radio" class="sr-only" name="{id}-scheme" value={s.id} checked={t.colorScheme === s.id} onchange={() => setP({ colorScheme: s.id })} />
                <span class="block rounded-lg px-2.5 py-2 font-mono text-[11px]" style:background={palette.background} style:color={palette.foreground}>
                  <span style:color={palette.green}>user@host</span>:<span style:color={palette.blue}>~</span>$ ls
                  <span class="mt-1.5 flex gap-1" aria-hidden="true">
                    {#each [palette.red, palette.green, palette.yellow, palette.blue, palette.magenta, palette.cyan] as c, i (i)}
                      <span class="size-2.5 rounded-full" style:background={c}></span>
                    {/each}
                  </span>
                </span>
                <span class="mt-1.5 block px-1 pb-0.5">{s.name}</span>
              </label>
            {/each}
          </div>
        </fieldset>

        <section class="mt-6" aria-labelledby="{id}-palette">
          <div class="flex items-center gap-3">
            <h4 id="{id}-palette" class="{label} mb-0 flex-1">Custom colours</h4>
            <button class="rounded-lg border border-line px-2.5 py-1 text-xs text-muted hover:bg-raised hover:text-fg" onclick={customize}>Start from the scheme shown</button>
          </div>
          <div class="mt-2 grid grid-cols-4 gap-2">
            {#each [['background', 'Background'], ['foreground', 'Text'], ['cursor', 'Cursor'], ['selection', 'Selection']] as const as [key, name] (key)}
              <label class="flex items-center gap-2 text-xs text-muted">
                <input type="color" class="h-7 w-9 cursor-pointer rounded border border-line bg-ground" value={t.palette?.[key] ?? defaultPalette()[key]} oninput={(e) => setPaletteColor(key, e.currentTarget.value)} />
                {name}
              </label>
            {/each}
          </div>
          <div class="mt-3 grid grid-cols-8 gap-1.5" role="group" aria-label="ANSI colours, normal then bright">
            {#each t.palette?.colors ?? defaultPalette().colors ?? [] as c, i (i)}
              <input
                type="color"
                class="h-7 w-full cursor-pointer rounded border border-line bg-ground"
                value={c}
                aria-label="{i >= 8 ? 'Bright ' : ''}{ansiNames[i % 8]}"
                title="{i >= 8 ? 'Bright ' : ''}{ansiNames[i % 8]}"
                oninput={(e) => setPaletteColor('colors', e.currentTarget.value, i)}
              />
            {/each}
          </div>
          <p class={hint}>Changing a colour switches this profile to Custom.</p>
        </section>

        <section class="mt-6" aria-labelledby="{id}-bg">
          <h4 id="{id}-bg" class={label}>Background image</h4>
          <div class="flex items-center gap-3">
            {#if t.background}
              {@const url = backgroundImages.url(t.background)}
              <span class="h-12 w-20 shrink-0 rounded-lg border border-line bg-cover bg-center" style:background-image={url ? `url(${url})` : undefined} aria-hidden="true"></span>
            {/if}
            <button class="rounded-lg border border-line px-2.5 py-1.5 text-xs text-muted hover:bg-raised hover:text-fg" onclick={chooseBackground}>
              <span class="inline-flex items-center gap-1.5"><Icon name="image" size={13} />{t.background ? 'Change image…' : 'Choose image…'}</span>
            </button>
            {#if t.background}
              <button class="rounded-lg px-2.5 py-1.5 text-xs text-muted hover:bg-raised hover:text-fg" onclick={() => setP({ background: '' })}>Remove</button>
            {/if}
          </div>
          {#if bgError}<p role="alert" class="mt-1 text-xs text-warning">{bgError}</p>{/if}
          {#if t.background}
            <label class="mt-3 block {label}" for="{id}-shade">Shade <span class="font-mono text-subtle">{t.backgroundShade}%</span></label>
            <input id="{id}-shade" type="range" class="w-full accent-accent" min="0" max="100" step="5" value={t.backgroundShade} oninput={(e) => setP({ backgroundShade: Number(e.currentTarget.value) })} />
            <span class={hint}>How much of the scheme's background colour covers the image, so text stays readable.</span>
          {:else}
            <span class={hint}>PNG, JPEG or WebP. TuxShell keeps its own copy.</span>
          {/if}
        </section>

        <fieldset class="mt-6">
          <legend class={label}>Pane header colour</legend>
          <div class="flex flex-wrap items-center gap-2">
            <label class="cursor-pointer rounded-lg border px-2.5 py-1 text-xs {t.headerColor === '' ? 'border-accent bg-accent/10' : 'border-line hover:bg-raised'}">
              <input type="radio" class="sr-only" name="{id}-header" checked={t.headerColor === ''} onchange={() => setP({ headerColor: '' })} />None
            </label>
            {#each headerColors as c (c)}
              <label class="grid size-7 cursor-pointer place-items-center rounded-full border-2 {t.headerColor === c ? 'border-fg' : 'border-transparent'}" title={c}>
                <input type="radio" class="sr-only" name="{id}-header" value={c} checked={t.headerColor === c} onchange={() => setP({ headerColor: c })} aria-label="Header colour {c}" />
                <span class="size-5 rounded-full" style:background={c}></span>
              </label>
            {/each}
            <label class="flex items-center gap-1.5 text-xs text-muted">
              <input type="color" class="h-7 w-9 cursor-pointer rounded border border-line bg-ground" value={t.headerColor || '#8b7cff'} oninput={(e) => setP({ headerColor: e.currentTarget.value })} />
              Other
            </label>
          </div>
          <span class={hint}>Tints the header of panes using this profile, e.g. red for production servers.</span>
        </fieldset>
        {@render preview()}
      {:else if section === 'scrolling'}
        <div class="flex flex-col gap-4">
          <div>
            <label class={label} for="{id}-scrollback">Scrollback</label>
            <div class="flex items-center gap-2">
              <input id="{id}-scrollback" type="number" class="{field} w-32" min="0" max={limits.scrollback[1]} step="1000" value={t.scrollback} oninput={(e) => setNumber('scrollback', e.currentTarget.value, limits.scrollback)} />
              <span class="text-xs text-subtle">lines kept per terminal</span>
            </div>
          </div>
          <div>
            <label class={label} for="{id}-speed">Mouse wheel speed <span class="font-mono text-subtle">×{t.scrollSpeed}</span></label>
            <input id="{id}-speed" type="range" class="w-64 accent-accent" min={limits.scrollSpeed[0]} max={limits.scrollSpeed[1]} step="1" value={t.scrollSpeed} oninput={(e) => setNumber('scrollSpeed', e.currentTarget.value, limits.scrollSpeed)} />
          </div>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={t.scrollbar} onchange={(e) => setP({ scrollbar: e.currentTarget.checked })} />
            <span>Show the scrollbar<span class={hint}>For new panes.{keybindings.label('scrollbar') ? ` ${keybindings.label('scrollbar')} still shows or hides it per pane.` : ''}</span></span>
          </label>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={t.scrollOnOutput} onchange={(e) => setP({ scrollOnOutput: e.currentTarget.checked })} />
            <span>Scroll to the bottom on output<span class={hint}>Otherwise reading back stays put while new output arrives.</span></span>
          </label>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={t.scrollOnKeypress} onchange={(e) => setP({ scrollOnKeypress: e.currentTarget.checked })} />
            <span>Scroll to the bottom when typing</span>
          </label>
        </div>
      {:else if section === 'bell'}
        <p class="text-[13px] text-muted">What happens when a program rings the terminal bell (for example Tab completion with no match).</p>
        <div class="mt-4 flex flex-col gap-4">
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={t.bell === 'visual'} onchange={(e) => setP({ bell: e.currentTarget.checked ? 'visual' : 'off' })} />
            <span>Flash the pane</span>
          </label>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={t.bellIcon} onchange={(e) => setP({ bellIcon: e.currentTarget.checked })} />
            <span>Show a bell icon<span class={hint}>On the pane and its tab when you're looking elsewhere, until you open it.</span></span>
          </label>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={t.bellSound} onchange={(e) => setP({ bellSound: e.currentTarget.checked })} />
            <span>Play a sound<span class={hint}>A short, quiet beep.</span></span>
          </label>
        </div>
      {:else if section === 'command'}
        <div class="flex flex-col gap-4">
          <div>
            <label class={label} for="{id}-command">Run on connect</label>
            <input
              id="{id}-command"
              class="{field} w-full font-mono"
              placeholder="e.g. tmux new -A -s main"
              maxlength={limits.command}
              spellcheck="false"
              value={t.command}
              aria-describedby="{id}-command-hint"
              onchange={(e) => setP({ command: e.currentTarget.value.replace(/[\r\n]+/g, ' ').trim() })}
            />
            <span id="{id}-command-hint" class={hint}>SSH hosts only: the server runs this after you log in. Local tabs use the shell from General.</span>
          </div>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={t.keepShell} disabled={!t.command} onchange={(e) => setP({ keepShell: e.currentTarget.checked })} />
            <span>Keep a shell open after the command ends<span class={hint}>Off: the session closes when the command finishes.</span></span>
          </label>

          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={t.record} onchange={(e) => setP({ record: e.currentTarget.checked })} />
            <span
              >Record sessions automatically<span class={hint}
                >Saves what the terminal shows (never your keystrokes) to {files.recordings}, readable only by you. Watch them under Home → History → Recordings. Anything shown on screen, such as a password printed by a command, ends up in the file.</span
              ></span
            >
          </label>

          <fieldset class="mt-2 border-t border-line pt-4">
            <legend class="{label} pt-4">Compatibility</legend>
            <div class="grid grid-cols-2 gap-4">
              <div>
                <label class={label} for="{id}-bs">Backspace key sends</label>
                <select id="{id}-bs" class="{field} w-full" value={t.backspace} onchange={(e) => setP({ backspace: e.currentTarget.value })}>
                  <option value="del">ASCII DEL (^?, default)</option>
                  <option value="ctrl-h">Control-H (^H)</option>
                </select>
              </div>
              <div>
                <label class={label} for="{id}-del">Delete key sends</label>
                <select id="{id}-del" class="{field} w-full" value={t.delete} onchange={(e) => setP({ delete: e.currentTarget.value })}>
                  <option value="escape">Escape sequence (default)</option>
                  <option value="del">ASCII DEL (^?)</option>
                  <option value="ctrl-h">Control-H (^H)</option>
                </select>
              </div>
            </div>
            <span class={hint}>Change these only if Backspace or Delete type odd characters on an old server.</span>
          </fieldset>
        </div>
      {:else if section === 'general'}
        <fieldset class="mb-6">
          <legend class={label}>Open tabs</legend>
          <div class="flex gap-2">
            {#each [['left', 'In the left panel', 'sidebar'], ['top', 'In the title bar', 'tab']] as const as [value, name, icon] (value)}
              <label class="flex flex-1 cursor-pointer items-center justify-center gap-2 rounded-xl border px-3 py-2.5 text-[13px] {prefs.value.tabsPosition === value ? 'border-accent bg-accent/10' : 'border-line hover:bg-raised'}">
                <input type="radio" class="sr-only" name="{id}-tabs" {value} checked={prefs.value.tabsPosition === value} onchange={() => prefs.setTabsPosition(value)} />
                <Icon name={icon} size={15} />
                {name}
              </label>
            {/each}
          </div>
          <span class={hint}>In the left panel, open tabs are listed above your hosts; with the panel hidden they become a narrow strip of icons.</span>
        </fieldset>

        <fieldset class="mb-6">
          <legend class={label}>Window</legend>
          <div class="flex gap-2" role="radiogroup" aria-label="When TuxShell starts">
            {#each [['last', 'As I left it'], ['maximized', 'Maximized'], ['fullscreen', 'Full screen']] as const as [value, name] (value)}
              <label class="flex flex-1 cursor-pointer items-center justify-center gap-2 rounded-xl border px-3 py-2.5 text-[13px] {prefs.value.window.start === value ? 'border-accent bg-accent/10' : 'border-line hover:bg-raised'}">
                <input type="radio" class="sr-only" name="{id}-start" {value} checked={prefs.value.window.start === value} onchange={() => prefs.setWindow({ start: value })} />
                {name}
              </label>
            {/each}
          </div>
          <span class={hint}>How the window opens when TuxShell starts. “As I left it” comes back at the size it had when you closed it, maximized if it was.</span>
          <label class="{check} mt-3 {noOnTop ? 'opacity-60' : ''}">
            <input type="checkbox" class="mt-0.5 accent-accent" checked={prefs.value.window.alwaysOnTop && !noOnTop} disabled={noOnTop} onchange={(e) => setOnTop(e.currentTarget.checked)} />
            <span
              >Always on top<span class={hint}
                >{noOnTop ? 'Not available on Wayland, which doesn’t let apps keep themselves above others.' : 'Keeps TuxShell above other windows.'}</span
              ></span
            >
          </label>
        </fieldset>

        <div class="flex flex-col gap-4">
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={g.copyOnSelect} onchange={(e) => prefs.update({ copyOnSelect: e.currentTarget.checked })} />
            <span>Copy on select<span class={hint}>Selecting text with the mouse copies it to the clipboard.</span></span>
          </label>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={g.rightClickPaste} onchange={(e) => prefs.update({ rightClickPaste: e.currentTarget.checked })} />
            <span>Right-click pastes<span class={hint}>Like PuTTY and MobaXterm. Shift+right-click still opens the menu.</span></span>
          </label>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={g.confirmPaste} onchange={(e) => prefs.update({ confirmPaste: e.currentTarget.checked })} />
            <span>Ask before pasting several lines<span class={hint}>Shows the text first, so a paste can’t run commands you didn’t mean to.</span></span>
          </label>
          <fieldset class="flex flex-col gap-3 rounded-xl border border-line px-3.5 pt-1 pb-3.5">
            <legend class="px-1 text-xs font-medium text-muted">Copy from the server</legend>
            <div class="rounded-lg bg-ground/60 px-3 py-2.5 text-xs text-subtle">
              <p>When you copy inside Claude Code, vim or tmux on a server, the server sends the text to your clipboard (OSC 52). A server can only copy, never read your clipboard.</p>
              <ul class="mt-1.5 list-disc space-y-1 pl-4">
                <li><span class="text-muted">Let programs on the server copy</span>: turns this on or off.</li>
                <li><span class="text-muted">Only from the pane you’re using</span>: a server in another pane, tab or a background window can’t change your clipboard behind your back.</li>
                <li><span class="text-muted">Ask before pasting what a server copied</span>: shows the text and the server first, even one line, so a server can’t slip in a command for you to paste.</li>
              </ul>
            </div>
            <label class={check}>
              <input type="checkbox" class="mt-0.5 accent-accent" checked={g.serverCopy} onchange={(e) => prefs.update({ serverCopy: e.currentTarget.checked })} />
              <span>Let programs on the server copy to your clipboard<span class={hint}>For copy in Claude Code, vim or tmux over SSH.</span></span>
            </label>
            <label class="{check} pl-6 {g.serverCopy ? '' : 'opacity-50'}">
              <input type="checkbox" class="mt-0.5 accent-accent" checked={g.serverCopyFocusedOnly} disabled={!g.serverCopy} onchange={(e) => prefs.update({ serverCopyFocusedOnly: e.currentTarget.checked })} />
              <span>Only from the pane you’re using<span class={hint}>Copies from other panes, tabs or when TuxShell isn’t the active window are ignored.</span></span>
            </label>
            <label class="{check} pl-6 {g.serverCopy ? '' : 'opacity-50'}">
              <input type="checkbox" class="mt-0.5 accent-accent" checked={g.serverCopyConfirm} disabled={!g.serverCopy} onchange={(e) => prefs.update({ serverCopyConfirm: e.currentTarget.checked })} />
              <span>Ask before pasting what a server copied<span class={hint}>Once you paste it, the same text won’t ask again.</span></span>
            </label>
          </fieldset>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={g.ctrlWheelZoom} onchange={(e) => prefs.update({ ctrlWheelZoom: e.currentTarget.checked })} />
            <span>{keys('Ctrl+mouse wheel')} zooms text</span>
          </label>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={g.commandMarks} onchange={(e) => prefs.update({ commandMarks: e.currentTarget.checked })} />
            <span
              >Mark commands on the scrollbar<span class={hint}
                >A red mark for each command you run; click it, or press {keybindings.label('prevCommand')} / {keybindings.label('nextCommand')}, to go back to
                the start of its output. Nothing is installed on the server.</span
              ></span
            >
          </label>
          <label class={check}>
            <input
              type="checkbox"
              class="mt-0.5 accent-accent"
              checked={prefs.value.hostStatus}
              onchange={(e) => {
                prefs.setHostStatus(e.currentTarget.checked)
                if (e.currentTarget.checked) setTimeout(() => hostStatus.refresh(), 400)
              }}
            />
            <span
              >Show which hosts are up<span class={hint}
                >Pings saved hosts once a minute (ICMP, never the SSH port, so server logs and fail2ban aren't affected). Hosts behind a jump host show as up while a session is open.</span
              ></span
            >
          </label>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={g.confirmClose} onchange={(e) => prefs.update({ confirmClose: e.currentTarget.checked })} />
            <span>Ask before closing running sessions<span class={hint}>When closing a pane, tabs or the window.</span></span>
          </label>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={g.closeOnExit} onchange={(e) => prefs.update({ closeOnExit: e.currentTarget.checked })} />
            <span
              >Close the tab when you log out<span class={hint}
                >After exit or logout, or when the server shuts down or the connection drops, the pane closes by itself. If the connection or login fails, it stays open so you can read why and reconnect.</span
              ></span
            >
          </label>
          <label class={check}>
            <input type="checkbox" class="mt-0.5 accent-accent" checked={prefs.value.statusTimings ?? false} onchange={(e) => prefs.setStatusTimings(e.currentTarget.checked)} />
            <span
              >Show typing times in the status bar<span class={hint}
                >How long typed keys take to reach the server and come back. When this is off, the status bar only says when a connection is slow.</span
              ></span
            >
          </label>

          <fieldset class="flex flex-col gap-3 border-t border-line pt-4">
            <legend class="{label} pt-4">Connection history</legend>
            <label class={check}>
              <input type="checkbox" class="mt-0.5 accent-accent" checked={prefs.value.history?.enabled ?? true} onchange={(e) => prefs.setHistory({ enabled: e.currentTarget.checked })} />
              <span
                >Keep a history of connections<span class={hint}>Host, time, how long and whether it worked, shown under Home → History. Never what you typed or what was on screen.</span></span
              >
            </label>
            <div class="flex items-center gap-2 text-[13px]">
              <label for="{id}-hdays">Keep for</label>
              <input
                id="{id}-hdays"
                type="number"
                class="{field} w-20 text-center"
                min="1"
                max="3650"
                value={prefs.value.history?.days ?? 90}
                oninput={(e) => {
                  const v = Number(e.currentTarget.value)
                  if (v >= 1 && v <= 3650) prefs.setHistory({ days: Math.round(v) })
                }}
              />
              <span class="text-subtle">days, at most</span>
              <label class="sr-only" for="{id}-hmax">Most entries kept</label>
              <input
                id="{id}-hmax"
                type="number"
                class="{field} w-24 text-center"
                min="50"
                max="100000"
                step="50"
                value={prefs.value.history?.max ?? 1000}
                oninput={(e) => {
                  const v = Number(e.currentTarget.value)
                  if (v >= 50 && v <= 100000) prefs.setHistory({ max: Math.round(v) })
                }}
              />
              <span class="text-subtle">entries</span>
            </div>
          </fieldset>

          <div>
            <label class={label} for="{id}-shell">Shell for local tabs</label>
            <select
              id="{id}-shell"
              class="{field} w-64 font-mono"
              value={g.shell}
              aria-invalid={prefs.error?.field === 'shell'}
              aria-describedby="{id}-shell-hint"
              onchange={(e) => prefs.update({ shell: e.currentTarget.value })}
            >
              <option value="">Default ($SHELL)</option>
              {#each shells as sh (sh)}<option value={sh}>{sh}</option>{/each}
            </select>
            <span id="{id}-shell-hint" class={hint}>From /etc/shells. Applies to new local tabs.</span>
            {#if prefs.error?.field === 'shell'}<p role="alert" class="mt-1 text-xs text-warning">{prefs.error.message}</p>{/if}
          </div>
        </div>
      {:else if section === 'appearance'}
        <fieldset class="mb-6">
          <legend class={label}>Mode</legend>
          <div class="flex gap-2">
            {#each [['dark', 'Dark', 'moon'], ['light', 'Light', 'sun'], ['system', 'Follow system', 'monitor']] as const as [value, name, icon] (value)}
              <label class="flex flex-1 cursor-pointer items-center justify-center gap-2 rounded-xl border px-3 py-2.5 text-[13px] {theme.mode === value ? 'border-accent bg-accent/10' : 'border-line hover:bg-raised'}">
                <input type="radio" class="sr-only" name="{id}-theme" {value} checked={theme.mode === value} onchange={() => prefs.setTheme(value)} />
                <Icon name={icon} size={15} />
                {name}
              </label>
            {/each}
          </div>
        </fieldset>

        {#each [['dark', 'Dark theme'], ['light', 'Light theme']] as const as [kind, title] (kind)}
          {@const chosen = kind === 'dark' ? theme.dark : theme.light}
          {@const list = [...appThemes, ...theme.imported].filter((x) => x.kind === kind)}
          {@const known = list.some((x) => x.id === chosen)}
          <fieldset class="mb-6">
            <legend class={label}>{title}</legend>
            <div class="grid grid-cols-3 gap-2">
              {#each list as th, i (th.id)}
                {@const c = previewColors(th)}
                {@const on = chosen === th.id || (!known && i === 0)}
                <div class="relative">
                  <label class="block cursor-pointer rounded-xl border p-1.5 text-xs {on ? 'border-accent ring-1 ring-accent' : 'border-line hover:border-subtle'}">
                    <input type="radio" class="sr-only" name="{id}-{kind}-theme" value={th.id} checked={on} onchange={() => pickTheme(th)} />
                    <span class="flex h-14 gap-1 rounded-lg p-1.5" style:background={c.ground} aria-hidden="true">
                      <span class="w-1/4 rounded-md border" style:background={c.panel} style:border-color={c.line}></span>
                      <span class="flex flex-1 flex-col gap-1 rounded-md border p-1.5" style:background={c.panel} style:border-color={c.line}>
                        <span class="h-1.5 w-3/4 rounded-full" style:background={c.text}></span>
                        <span class="h-1.5 w-1/2 rounded-full opacity-60" style:background={c.text}></span>
                        <span class="mt-auto h-2 w-1/3 rounded-full" style:background={c.accent}></span>
                      </span>
                    </span>
                    <span class="mt-1.5 block px-1 text-fg">{th.name}</span>
                    <span class="block px-1 pb-0.5 text-[11px] text-subtle">{th.note ?? '\u00a0'}</span>
                  </label>
                  {#if th.imported}
                    <button
                      class="absolute right-2.5 bottom-2 grid size-6 place-items-center rounded-md text-subtle hover:bg-raised hover:text-danger-text"
                      aria-label="Remove {th.name}"
                      title="Remove this imported theme"
                      onclick={() => prefs.removeCustomTheme(th.id)}><Icon name="trash" size={13} /></button>
                  {/if}
                </div>
              {/each}
            </div>
          </fieldset>
        {/each}
        <div class="-mt-2 mb-6">
          <button class="rounded-lg border border-line px-3 py-1.5 text-xs text-text hover:bg-raised hover:text-fg disabled:opacity-60" onclick={importTheme} disabled={importingTheme}>Import a VS Code theme…</button>
          {#if themeError}<p class="mt-1.5 text-xs text-danger-text" role="alert">{themeError}</p>{/if}
          <span class={hint}>Choose a theme's .json file; installed VS Code themes are in ~/.vscode/extensions/<em>extension</em>/themes/. Only its colours are read, and text is adjusted where needed so it stays readable. Importing a theme with the same name again replaces it.</span>
        </div>
        <span class="{hint} -mt-4 mb-6 block">"Follow system" uses the dark theme while the desktop is dark and the light theme while it is light. Terminals set to "Match app theme" (Colours) take the theme's terminal colours.</span>

        <fieldset class="mb-6">
          <legend class={label}>Accent colour</legend>
          <div class="flex flex-wrap items-center gap-2">
            <label class="cursor-pointer rounded-lg border px-2.5 py-1 text-xs {theme.accent === '' ? 'border-accent bg-accent/10 text-fg' : 'border-line text-muted hover:bg-raised hover:text-fg'}">
              <input type="radio" class="sr-only" name="{id}-accent" value="" checked={theme.accent === ''} onchange={() => prefs.setLook({ accent: '' })} />
              Theme's own
            </label>
            {#each accentPresets as c (c)}
              <label class="grid size-7 cursor-pointer place-items-center rounded-full border-2 {theme.accent === c ? 'border-fg' : 'border-transparent hover:border-subtle'}" title={c}>
                <input type="radio" class="sr-only" name="{id}-accent" value={c} checked={theme.accent === c} onchange={() => prefs.setLook({ accent: c })} aria-label="Accent {c}" />
                <span class="size-5 rounded-full" style:background={c}></span>
              </label>
            {/each}
            <label class="flex items-center gap-2 text-xs text-muted">
              Other
              <input type="color" class="h-7 w-9 cursor-pointer rounded border border-line bg-ground" value={theme.accent || '#8b7cff'} onchange={(e) => prefs.setLook({ accent: e.currentTarget.value })} />
            </label>
          </div>
          <span class={hint}>Buttons, selected items and the terminal cursor use it. Text drawn in the accent is adjusted so it stays readable.</span>
        </fieldset>
      {:else if section === 'hosts'}
        <h3 class="sr-only">Hosts</h3>
        <section aria-labelledby="{id}-import">
          <h4 id="{id}-import" class="text-[13px] font-medium">Import hosts</h4>
          <p class={hint}>From ~/.ssh/config, CSV/TSV, Excel (.xlsx), a TuxShell export, MobaXterm, Remmina, PuTTY or an Ansible inventory. You see every host before it's saved. Passwords are imported only if you allow saving them (Security).</p>
          <button class="mt-3 rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-on-accent hover:bg-accent/90" onclick={onImport}>Import hosts…</button>
          <button
            class="mt-3 ml-2 rounded-lg border border-line px-3 py-1.5 text-xs text-muted hover:bg-raised hover:text-fg"
            onclick={async () => {
              const path = await HostIO.SaveTemplate().catch(() => '')
              if (path) templateSaved = path
            }}>Download CSV template</button
          >
          {#if templateSaved}<p role="status" class="mt-2 truncate text-xs text-success" title={templateSaved}>Template saved to {templateSaved}</p>{/if}
        </section>
        <ExportHosts />
      {:else if section === 'security'}
        <h3 class="sr-only">Security</h3>
        <AppLockSettings />
        <section aria-labelledby="{id}-how">
          <h4 id="{id}-how" class="text-[13px] font-medium">How TuxShell logs you in</h4>
          <ul class="mt-2 flex flex-col gap-2 text-[13px]">
            <li class="rounded-lg border border-line bg-ground px-3 py-2">
              <span class="font-medium">SSH keys or your ssh agent</span> <span class="ml-1 rounded bg-success/15 px-1.5 py-0.5 text-[11px] text-success">safest</span>
              <span class={hint}>No password is needed or stored. Set a key file on the host, or use your agent.</span>
            </li>
            <li class="rounded-lg border border-line bg-ground px-3 py-2">
              <span class="font-medium">1Password or KeePassXC</span>
              <span class={hint}>The password stays in your password manager; TuxShell asks it when you connect. Put a reference in a host's settings.</span>
            </li>
            <li class="rounded-lg border border-line bg-ground px-3 py-2">
              <span class="font-medium">Saved password</span>
              <span class={hint}>For servers that only take passwords, if you don't use a password manager. Stored on this computer only.</span>
            </li>
          </ul>
        </section>

        <SshKeys />

        <section aria-labelledby="{id}-op" class="mt-6 border-t border-line pt-5">
          <h4 id="{id}-op" class="text-[13px] font-medium">1Password</h4>
          {#if onePassword.status}
            {@const op = onePassword.status}
            <p class="mt-2 text-xs {op.version ? 'text-success' : 'text-warning'}" role="status">
              {#if op.version}✓ 1Password CLI {op.version} found.{:else if op.installed}The 1Password CLI didn't run: {op.error}{:else}The 1Password CLI (op) isn't installed.{/if}
            </p>
            {#if !op.version}
              <ol class="mt-2 list-decimal pl-5 text-xs leading-relaxed text-muted">
                <li>Install the 1Password app and the 1Password CLI {isWindows ? '' : "from 1Password's own repository"}
                  (<button class="text-accent-text hover:underline" onclick={() => void Browser.OpenURL('https://developer.1password.com/docs/cli/get-started/')}>how to install</button>).</li>
                <li>In the 1Password app, turn on Settings → Developer → <span class="font-medium">Integrate with 1Password CLI</span>.</li>
                <li>Come back here; the status updates when you open this page.</li>
              </ol>
            {:else}
              <p class="mt-1 text-xs text-subtle">
                If a reference doesn't work, check that <span class="font-medium">Integrate with 1Password CLI</span> is on in the 1Password app (Settings → Developer).
              </p>
            {/if}
          {/if}
          {#if isWindows}
            <p class="mt-3 text-xs text-subtle">
              For SSH keys kept in 1Password, turn on Settings → Developer → <span class="font-medium">Use the SSH agent</span> in the 1Password app. Windows' ssh, which
              TuxShell runs, then finds them by itself.
            </p>
          {:else}
          <label class="{check} mt-4">
            <input
              type="checkbox"
              class="mt-0.5 accent-accent"
              checked={prefs.value.onePasswordAgent}
              onchange={(e) => prefs.setOnePasswordAgent(e.currentTarget.checked)}
            />
            <span
              >Use the 1Password SSH agent<span class={hint}
                >TuxShell's ssh uses the SSH keys in 1Password ({onePassword.status?.agentPath ?? '~/.1password/agent.sock'}), also through jump hosts. Hosts that set IdentityAgent in
                ~/.ssh/config keep it. Takes effect for new connections.</span
              ></span
            >
          </label>
          {#if onePassword.status}
            {@const op = onePassword.status}
            {#if prefs.value.onePasswordAgent && !op.agent}
              <p role="alert" class="mt-2 text-xs text-warning">
                The agent isn't running. Open the 1Password app and turn on Settings → Developer → <span class="font-medium">Use the SSH agent</span>.
              </p>
            {:else if op.configUsesAgent}
              <p class="mt-2 text-xs text-subtle">Your ~/.ssh/config already uses the 1Password agent for some hosts; that keeps working either way.</p>
            {/if}
          {/if}
          {/if}
        </section>

        <section aria-labelledby="{id}-kpxc" class="mt-6 border-t border-line pt-5">
          <h4 id="{id}-kpxc" class="text-[13px] font-medium">KeePassXC</h4>
          {#if keePassXC.status}
            {@const kp = keePassXC.status}
            <p class="mt-2 text-xs {kp.connected ? 'text-success' : kp.running ? 'text-muted' : 'text-warning'}" role="status">
              {#if kp.connected}✓ Connected to KeePassXC {kp.version} as “{kp.name}”.
              {:else if kp.locked}KeePassXC is running, but its database is locked{kp.name ? '' : '. Unlock it, then connect TuxShell'}.
              {:else if kp.running}KeePassXC {kp.version} is running. Connect TuxShell to use its passwords.
              {:else}KeePassXC isn't running, or its browser integration is off.{/if}
            </p>
            {#if !kp.running}
              <ol class="mt-2 list-decimal pl-5 text-xs leading-relaxed text-muted">
                <li>Open KeePassXC and unlock your database.</li>
                <li>In KeePassXC, turn on Settings → Browser Integration → <span class="font-medium">Enable browser integration</span>. No browser is needed.</li>
                <li>Come back here and connect TuxShell; KeePassXC asks you to name the connection.</li>
              </ol>
            {:else}
              <p class="mt-1 text-xs text-subtle">
                In a host's settings, choose <span class="font-medium">Use KeePassXC for this host</span>, and give the KeePassXC entry the same URL (for example
                <span class="font-mono">ssh://db01.example</span>). KeePassXC may ask you to allow access when you connect. Its SSH agent works with TuxShell too:
                turn it on in KeePassXC (Settings → SSH Agent).
              </p>
            {/if}
            <div class="mt-3 flex flex-wrap gap-2">
              {#if kp.connected || (kp.locked && kp.name)}
                <button class="h-8 rounded-[9px] px-3 text-[12.5px] font-medium text-muted hover:bg-raised hover:text-fg" onclick={() => keePassXC.disconnect()}>Disconnect</button>
              {:else}
                <button
                  class="h-8 rounded-[9px] bg-accent px-3.5 text-[12.5px] font-semibold text-on-accent hover:bg-accent/90 disabled:opacity-50"
                  disabled={!kp.running || keePassXC.connecting}
                  onclick={() => keePassXC.connect()}>{keePassXC.connecting ? 'Waiting for KeePassXC…' : 'Connect to KeePassXC'}</button
                >
              {/if}
              <button class="h-8 rounded-[9px] px-3 text-[12.5px] font-medium text-muted hover:bg-raised hover:text-fg" onclick={() => keePassXC.refresh()}>Check again</button>
            </div>
            {#if keePassXC.connecting}<p class="mt-2 text-xs text-muted">Switch to KeePassXC: it asks whether to allow TuxShell and what to call it.</p>{/if}
            {#if keePassXC.error}<p role="alert" class="mt-2 text-xs text-warning">{keePassXC.error}</p>{/if}
          {/if}
        </section>

        <section aria-labelledby="{id}-save" class="mt-6 border-t border-line pt-5">
          <h4 id="{id}-save" class="sr-only">Saved passwords</h4>
          <label class={check}>
            <input
              type="checkbox"
              class="mt-0.5 accent-accent"
              checked={prefs.value.savePasswords}
              disabled={!logins.status.available && !prefs.value.savePasswords}
              onchange={(e) => {
                const on = e.currentTarget.checked
                void setSavePasswords(on)
                if (!on && logins.status.saved > 0) e.currentTarget.checked = true
              }}
            />
            <span
              >Allow saving passwords on this computer<span class={hint}
                >Passwords are stored encrypted in your system keyring ({keyringName}) and unlocked when you log in to your {isWindows || isMac ? 'computer' : 'desktop'}. Anyone using
                your logged-in session can use them. They're never put in exports, logs or ssh's command line.</span
              ></span
            >
          </label>
          {#if !logins.status.available}
            <p role="alert" class="mt-2 text-xs text-warning">{isWindows || isMac ? `${keyringName} can't be used now, so passwords can't be saved.` : 'No system keyring found. Install and unlock GNOME Keyring or KWallet to save passwords.'}</p>
          {/if}
          {#if prefs.value.savePasswords}
            <p class="mt-3 text-xs text-muted">
              {logins.status.saved === 0 ? 'No passwords saved yet.' : `${logins.status.saved} ${logins.status.saved === 1 ? 'password' : 'passwords'} saved.`}
              When ssh asks for a password, TuxShell shows a box where you can choose to remember it. You can also set one in a host's settings.
            </p>
          {/if}
          {#if confirmForget}
            <div role="alertdialog" aria-labelledby="{id}-forget" class="mt-3 rounded-lg border border-warning/40 bg-warning/10 p-3 text-xs">
              <p id="{id}-forget" class="text-fg">Turn off saved passwords and delete the {logins.status.saved} saved {logins.status.saved === 1 ? 'password' : 'passwords'}?</p>
              <div class="mt-2 flex gap-2">
                <button class="rounded-lg px-2.5 py-1.5 text-muted hover:bg-raised hover:text-fg" onclick={() => (confirmForget = false)}>Keep them</button>
                <button class="rounded-lg bg-danger px-2.5 py-1.5 font-medium text-white hover:bg-danger/90" onclick={forgetAndTurnOff}>Delete and turn off</button>
              </div>
              {#if forgetError}<p role="alert" class="mt-2 text-warning">{forgetError}</p>{/if}
            </div>
          {/if}
        </section>
      {:else if section === 'about'}
        <h3 class="sr-only">About</h3>
        <div class="flex items-center gap-4">
          <Logo size={56} />
          <div>
            <p class="font-display text-xl font-bold tracking-[-0.02em]">TuxShell</p>
            <p class="text-[13px] text-muted">Version <span class="font-mono text-fg">{VERSION}</span></p>
          </div>
        </div>
        <p class="mt-4 text-[13px] text-muted">A free, open-source SSH connection manager for Linux, macOS and Windows.{isMac ? ' The macOS version is a beta.' : isWindows ? ' The Windows version is a beta.' : ''}</p>
        <p class="mt-1 text-xs text-subtle">© vgrigolaia · GPL-3.0-or-later</p>

        <div class="mt-5 flex flex-wrap gap-2">
          {#each [['Website', 'https://tuxshell.io'], ['Source code', REPO], ['Releases', `${REPO}/releases`]] as [name, url] (url)}
            <button class="rounded-lg border border-line px-2.5 py-1.5 text-xs text-muted hover:bg-raised hover:text-fg" onclick={() => void Browser.OpenURL(url)}>{name}</button>
          {/each}
          <button
            class="rounded-lg border border-line px-2.5 py-1.5 text-xs text-muted hover:bg-raised hover:text-fg"
            title="Opens a bug report on GitHub with your TuxShell version and system filled in"
            onclick={reportProblem}>Report a problem</button
          >
        </div>

        <section class="mt-6 border-t border-line pt-5" aria-labelledby="{id}-updates">
          <h4 id="{id}-updates" class={label}>Updates</h4>
          {#if updates.managed}
            <p class="text-[13px] text-muted">
              This is the Flathub version: updates come through your software center (GNOME Software, Discover) or <span class="font-mono">flatpak update</span>.
            </p>
          {:else}
            <div class="flex flex-wrap items-center gap-3">
              <button
                class="rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-on-accent hover:bg-accent/90 disabled:opacity-60"
                disabled={updates.checking}
                onclick={() => void updates.check()}>{updates.checking ? 'Checking…' : 'Check for updates'}</button
              >
              <span class="text-[13px]" aria-live="polite">
                {#if updates.error}
                  <span class="text-warning">{updates.error}</span>
                {:else if updates.result?.newer}
                  TuxShell <span class="font-mono">{updates.result.latest}</span> is available.
                  {#if updates.command}
                    Update with <span class="font-mono select-all">{updates.command}</span>.
                    <button class="ml-1 text-accent underline-offset-2 hover:underline" onclick={() => void Browser.OpenURL(updates.result!.url)}>What's new</button>
                  {:else}
                    <button class="ml-1 text-accent underline-offset-2 hover:underline" onclick={() => void Browser.OpenURL(updates.result!.url)}>{updates.steps ? 'Open the release page' : 'Download'}</button>
                  {/if}
                {:else if updates.result}
                  <span class="text-success">You're up to date.</span>
                {/if}
              </span>
            </div>
            {#if updates.result?.newer && updates.steps}<p class="mt-2 max-w-prose text-xs leading-relaxed text-subtle">{updates.steps}</p>{/if}
            <label class="{check} mt-4">
              <input type="checkbox" class="mt-0.5 accent-accent" checked={prefs.value.updateCheck} onchange={(e) => prefs.setUpdateCheck(e.currentTarget.checked)} />
              <span>Check for updates at startup<span class={hint}>Asks GitHub for the latest release once when TuxShell starts. Nothing is downloaded or installed.{#if updates.tool} TuxShell came from its package repository, so <span class="font-mono">{updates.tool} upgrade</span> installs new releases.{/if}</span></span>
            </label>
          {/if}
        </section>

        <details class="mt-6 border-t border-line pt-5">
          <summary class="{label} cursor-pointer select-none">Diagnostics</summary>
          <p class="mt-1 text-xs text-subtle">Use this when reporting a slow or frozen window: copy it into the report.</p>
          <dl class="mt-3 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-[13px]">
            <dt class="text-muted">System</dt>
            <dd>{systemLine}</dd>
            <dt class="text-muted">SSH</dt>
            <dd class="font-mono text-xs">{system?.ssh || '…'}</dd>
            <dt class="text-muted">Typing</dt>
            <dd>
              {#if perf.echo}
                Keys come back in <span class="font-mono">{Math.round(perf.echo.avgMs)} ms</span>
              {:else}
                <span class="text-subtle">Type in a terminal to measure.</span>
              {/if}
            </dd>
            <dt class="text-muted">Tab switch</dt>
            <dd>
              {#if perf.tabSwitch}
                <span class="font-mono">{Math.round(perf.tabSwitch.avg)} ms</span>
              {:else}
                <span class="text-subtle">Switch between open tabs to measure.</span>
              {/if}
            </dd>
            <dt class="text-muted">New tab</dt>
            <dd>
              {#if perf.newTab}
                {@const n = perf.newTab.last}
                <span class="font-mono">{Math.round(perf.newTab.avg)} ms</span>
                <span class="text-subtle">(last: font {Math.round(n.font)} · terminal {Math.round(n.terminal)} · graphics {Math.round(n.gpu)} · start {Math.round(n.start)} · first output {Math.round(n.output)} ms)</span>
              {:else}
                <span class="text-subtle">Open a tab to measure.</span>
              {/if}
            </dd>
            <dt class="text-muted">Graphics</dt>
            <dd>{gpuCount} of {rendererKinds.length} {rendererKinds.length === 1 ? 'terminal' : 'terminals'} drawn by the graphics card</dd>
            <dt class="text-muted">Pauses</dt>
            <dd>{perf.freezes.length ? `${perf.freezes.length}, longest ${Math.max(...perf.freezes.map((f) => f.ms))} ms` : 'None'}</dd>
          </dl>
          <div class="mt-3 flex items-center gap-2">
            <button class="rounded-lg border border-line px-2.5 py-1 text-xs text-muted hover:bg-raised hover:text-fg" onclick={copyDiagnostics}>Copy diagnostics</button>
            {#if perf.freezes.length}
              <button class="rounded-lg border border-line px-2.5 py-1 text-xs text-muted hover:bg-raised hover:text-fg" onclick={() => (perf.freezes = [])}>Clear pauses</button>
            {/if}
            {#if diagCopied}<span class="text-xs text-success" role="status">Copied</span>{/if}
          </div>
        </details>
      {:else}
        <ShortcutsSettings />
      {/if}
    </div>
  </div>

  <footer class="flex items-center gap-3 border-t border-line px-5 py-3 text-xs">
    <span class="min-w-0 flex-1 truncate text-subtle" aria-live="polite">
      {#if prefs.error && prefs.error.field !== 'shell'}
        <span class="text-warning">Not saved: {prefs.error.message}</span>
      {:else}
        Changes apply right away · saved in <span class="font-mono">{files.settings}</span>
      {/if}
    </span>
    {#if confirmReset}
      <span class="text-muted">Reset everything?</span>
      <button class="rounded-lg px-2.5 py-1.5 text-muted hover:bg-raised hover:text-fg" onclick={() => (confirmReset = false)}>Cancel</button>
      <button
        class="rounded-lg bg-danger px-2.5 py-1.5 font-medium text-white hover:bg-danger/90"
        onclick={async () => {
          await prefs.reset()
          confirmReset = false
        }}>Reset</button
      >
    {:else}
      <button class="rounded-lg px-2.5 py-1.5 text-muted hover:bg-raised hover:text-fg" onclick={() => (confirmReset = true)}>Reset to defaults</button>
    {/if}
    <button class="rounded-lg bg-accent px-3 py-1.5 font-medium text-on-accent hover:bg-accent/90" onclick={() => dialog.close()}>Done</button>
  </footer>
</dialog>

{#snippet preview()}
  {@const palette = profileTheme(t, theme.terminal)}
  <figure class="mt-6">
    <figcaption class={label}>Preview</figcaption>
    <div
      class="overflow-hidden rounded-xl border border-line px-4 py-3"
      style:background={palette.background}
      style:color={palette.foreground}
      style:font-family={prefs.fontFamilyOf(t)}
      style:font-size="{prefs.fontSizeOf(t)}px"
      style:line-height={t.lineHeight}
      style:letter-spacing="{t.letterSpacing}px"
      style:font-weight={t.fontWeight}
    >
      <div><span style:color={palette.green} style:font-weight={t.fontWeightBold}>admin@web-01</span>:<span style:color={palette.blue}>~/app</span>$ git status</div>
      <div>On branch <span style:color={palette.cyan}>main</span> · <span style:color={palette.red}>2 files changed</span>, <span style:color={palette.yellow}>1 warning</span></div>
      <div>0O 1lI {'{}'} [] =&gt; != ~ ä ü ß
        <span class="inline-block align-middle" style:background={palette.cursor} style:width={t.cursorStyle === 'bar' ? '2px' : '0.6em'} style:height={t.cursorStyle === 'underline' ? '2px' : '1.1em'}></span>
      </div>
    </div>
  </figure>
{/snippet}
