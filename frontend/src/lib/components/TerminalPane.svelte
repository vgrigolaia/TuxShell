<script lang="ts">
  import { isMac, isWindows } from '../platform'
  import { cwdFromOsc7, cwdFromTitle, localCwd } from '../cwd'
  import { keybindings } from '../keybindings.svelte'
  import { CommandMarks } from '../commandMarks'
  import { onMount } from 'svelte'
  import { Terminal, type FontWeight } from '@xterm/xterm'
  import { FitAddon } from '@xterm/addon-fit'
  import { WebglAddon } from '@xterm/addon-webgl'
  import { SearchAddon } from '@xterm/addon-search'
  import { WebLinksAddon } from '@xterm/addon-web-links'
  import { Unicode11Addon } from '@xterm/addon-unicode11'
  import { Browser, Clipboard, Events } from '@wailsio/runtime'
  import { claim, release } from '../terminal-events'
  import { isTerminalReport } from '../broadcast'
  import * as Terminals from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/terminal/service'
  import * as HostKeys from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/hostkeys/service'
  import type { PaneActions, Source } from '../tabs'
  import { errorMessage, hostStore } from '../hosts.svelte'
  import { notices } from '../notices.svelte'
  import { changedHosts } from '../teams.svelte'
  import LoginPrompt from './LoginPrompt.svelte'
  import PasswordPrompt from './PasswordPrompt.svelte'
  import { logins } from '../logins.svelte'
  import ContextMenu, { type MenuItem } from './ContextMenu.svelte'
  import { clipboardHistory } from '../clipboard.svelte'
  import { cleanPaste } from '../paste'
  import { forgetServerCopy, rememberServerCopy, serverCopySource, textFromOsc52 } from '../serverCopy'
  import { theme } from '../theme.svelte'
  import { prefs } from '../settings.svelte'
  import { profileTheme } from '../schemes'
  import { beep, paneProfile } from '../profiles.svelte'
  import { perf } from '../perf.svelte'
  import { workspace } from '../workspace.svelte'

  interface Props {
    source: Source
    /** The pane's tab is showing. */
    visible: boolean
    /** This pane gets keyboard focus. */
    focused: boolean
    /** The session started; id is its terminal session. */
    onStart?: (id: string) => void
    /** Claims typed input (e.g. to broadcast it); return true when handled. */
    onInput?: (data: string) => boolean
    /** Reports the username typed in the login prompt. */
    onLogin?: (user: string) => void
    onTitle?: (title: string) => void
    onSize?: (cols: number, rows: number) => void
    onExit?: (code: number) => void
    /** The session ended the way a user ends it (exit, logout), not with an error. */
    onEnded?: () => void
    /** The shell reported its folder (OSC 7, or a "user@host:path" title). */
    onCwd?: (path: string) => void
    /** The bell rang and the profile marks it with an icon. */
    onBell?: () => void
    /** Typing and pasting are blocked. */
    readOnly?: boolean
    showScrollbar?: boolean
    /** Pane is in a split (enables maximize). */
    split?: boolean
    maximized?: boolean
    /** Right-click menu actions; splits reuse this pane's connection. */
    actions?: PaneActions
  }

  let { source, visible, focused, onStart, onInput, onLogin, onTitle, onSize, onExit, onEnded, onBell, onCwd, readOnly = false, showScrollbar = true, split = false, maximized = false, actions }: Props = $props()

  let host: HTMLDivElement
  let term: Terminal | undefined
  let marks: CommandMarks | undefined
  let fit: FitAddon | undefined
  let exited = $state<number | null>(null)
  let failed = $state<string | null>(null)
  let reconnect: () => void = () => {}

  // Username typed in the login prompt (or carried over from the pane this
  // one was split from); overrides the host's saved user.
  // svelte-ignore state_referenced_locally
  let loginUser = $state<string | null>(source.kind === 'host' && source.user ? source.user : null)
  // svelte-ignore state_referenced_locally
  let asking = $state(source.kind === 'host' && !!source.askUser)
  let loginError = $state<string | null>(null)
  const hostName = $derived(source.kind === 'host' ? (hostStore.get(source.hostId)?.name ?? 'host') : '')
  // Shown on clipboard entries copied here ("This host" filter).
  const clipSource = $derived(source.kind === 'host' ? hostName : source.kind === 'target' ? source.target : 'local shell')
  const savedUser = $derived(source.kind === 'host' ? (hostStore.get(source.hostId)?.user ?? '') : '')

  // The host's terminal profile (fonts, colours, scrolling, bell, keys).
  const profile = $derived(paneProfile(source))

  let bell = $state(false)
  // Shown briefly when a program on the server copies to the clipboard (OSC 52).
  let serverCopied = $state(false)
  // The running session's recording (the file name), and why one stopped by itself.
  let recording = $state('')
  let recordError = $state('')
  let menu = $state<{ x: number; y: number } | null>(null)
  // ssh refused the server because its key changed since it was saved.
  let hostKey = $state<{ host: string; fingerprint: string } | null>(null)
  let hostKeyBusy = $state(false)
  let hostKeyError = $state('')

  function launch(cols: number, rows: number): Promise<string> {
    switch (source.kind) {
      case 'host':
        return loginUser !== null
          ? Terminals.StartHostAs(source.hostId, loginUser, cols, rows)
          : Terminals.StartHost(source.hostId, cols, rows)
      case 'target':
        return Terminals.StartTarget(source.target, cols, rows)
      default:
        return Terminals.StartShell(cols, rows)
    }
  }

  let submitLogin: (user: string, save: boolean) => void = () => {}

  // Handles typed input (read-only, broadcast, then the session).
  let typed: (data: string) => void = () => {}

  // Set once the session machinery exists; writes to this pane's session only.
  let sendToSession: (data: string) => void = () => {}

  /** Writes input straight to this pane's session (used by broadcast). */
  export function send(data: string) {
    sendToSession(data)
  }

  /** Ends the session if it's running and connects again (tab menu → Reconnect). */
  export function restart() {
    if (!asking) restartSession()
  }
  let restartSession: () => void = () => {}
  // Sends the size held back while a divider was dragged.
  let flushSize: () => void = () => {}
  $effect(() => {
    if (!workspace.resizing) flushSize()
  })

  /** Pastes text into the session (used by clipboard history). */
  export function paste(text: string) {
    pasteText(text)
    term?.focus()
  }

  // Text with line breaks runs line by line in a shell without bracketed
  // paste, so every paste route asks first (Preferences → General can turn it off).
  // Text a server copied (OSC 52) asks too, even one line: `from` names that server.
  let pasteAsk = $state<{ text: string; lines: number; preview: string; from?: string } | null>(null)
  let pasteDontAsk = $state(false)
  const lineBreak = /\r\n|\r|\n/

  function pasteText(text: string) {
    if (!text || asking || exited !== null || readOnly) return
    const from = copiedByServer(text)
    text = cleanPaste(text)
    if (!text) return
    if (from !== undefined || (prefs.value.terminal.confirmPaste && lineBreak.test(text))) {
      const lines = text.replace(/(\r\n|\r|\n)$/, '').split(lineBreak)
      pasteAsk = { text, lines: lines.length, preview: lines.slice(0, 4).join('\n'), from }
      pasteDontAsk = false
      return
    }
    term?.paste(text)
  }

  function answerPaste(ok: boolean) {
    const ask = pasteAsk
    pasteAsk = null
    if (ok && ask && !asking && exited === null && !readOnly) {
      if (pasteDontAsk && ask.from === undefined) prefs.update({ confirmPaste: false })
      // Checked once; the same text pastes without asking from now on.
      if (ask.from !== undefined) forgetServerCopy(ask.text)
      term?.paste(ask.text)
    }
    term?.focus()
  }

  /** The server that copied `text`, when pastes of server copies should ask. */
  function copiedByServer(text: string): string | undefined {
    return prefs.value.terminal.serverCopyConfirm ? serverCopySource(text) : undefined
  }

  // The running session, for password boxes ssh asks for.
  let liveSession = $state<string | undefined>()

  onMount(() =>
    Events.On('terminal:recording', (ev) => {
      const r = ev.data as { id: string; recording: boolean; name: string; error: string }
      if (r.id !== liveSession) return
      recording = r.recording ? r.name : ''
      recordError = r.error
    }),
  )

  async function startRecording() {
    if (!liveSession) return
    recordError = ''
    try {
      recording = await Terminals.StartRecording(liveSession, clipSource)
    } catch (e) {
      recordError = errorMessage(e)
    }
  }

  function stopRecording() {
    if (liveSession) void Terminals.StopRecording(liveSession)
    recording = ''
  }
  const passwordRequest = $derived(logins.forSession(liveSession))

  // How long this pane took to come up (see perf.NewTab); reported once, at its first output.
  const born = performance.now()
  const steps = { font: 0, terminal: 0, gpu: 0, start: 0, output: 0 }
  let stepsReported = false
  let started = 0

  onMount(() => {
    let sessionId: string | undefined
    // A key was sent and its echo hasn't come back yet.
    let awaitingEcho = false
    let disposed = false
    const cleanups: (() => void)[] = []

    const start = async () => {
      // Measure cell size with the real font, not the fallback.
      await loadFont(prefs.fontFamilyOf(profile))
      if (disposed) return
      steps.font = performance.now() - born
      const built = performance.now()

      const opts = termOptions()
      applied = { ...opts }
      // Links whose text hides the address (OSC 8): show it first, then open the browser. xterm would open a window of
      // our own on Windows, which shows no address. It passes on http(s) links only.
      const linkHandler = {
        activate: (_e: MouseEvent, uri: string) => {
          if (confirm(`Open this link in your browser?\n\n${uri}`)) void Browser.OpenURL(uri)
        },
      }
      term = new Terminal({ allowProposedApi: true, linkHandler, ...opts })
      fit = new FitAddon()
      term.loadAddon(fit)
      term.loadAddon(new SearchAddon())
      term.loadAddon(new WebLinksAddon((_e, uri) => void Browser.OpenURL(uri)))
      term.loadAddon(new Unicode11Addon())
      term.unicode.activeVersion = '11'
      // Linux terminal conventions; xterm.js leaves copy/paste keys to the embedder.
      term.attachCustomKeyEventHandler((e) => {
        if (e.type !== 'keydown') return true
        // What Backspace and Delete send, for servers that expect other codes.
        const plain = !e.ctrlKey && !e.altKey && !e.metaKey && !e.shiftKey
        const keyCode =
          plain && e.key === 'Backspace' && profile.backspace !== 'del'
            ? eraseCode(profile.backspace)
            : plain && e.key === 'Delete' && profile.delete !== 'escape'
              ? eraseCode(profile.delete)
              : undefined
        if (keyCode !== undefined) {
          e.preventDefault()
          typed(keyCode)
          return false
        }
        // Copy and paste keys come from Preferences → Shortcuts (by default
        // Ctrl+Shift+C/V, so Ctrl+C still interrupts; ⌘C/⌘V on macOS).
        const action = keybindings.match(e)
        if (action === 'copy') {
          e.preventDefault()
          copySelection()
          return false
        }
        if (action === 'paste') {
          e.preventDefault()
          pasteClipboard()
          return false
        }
        if ((action === 'prevCommand' || action === 'nextCommand') && term?.buffer.active.type === 'normal') {
          e.preventDefault()
          marks?.jump(action === 'prevCommand' ? -1 : 1)
          return false
        }
        return true
      })
      term.open(host)
      marks = new CommandMarks(
        term,
        host,
        () => getComputedStyle(host).getPropertyValue('--color-danger').trim() || '#dc2626',
        () => prefs.value.terminal.commandMarks,
      )
      opened = true
      fit.fit()
      steps.terminal = performance.now() - built

      // One write to Go at a time: keys typed meanwhile wait in the outbox and
      // go together in the next one. Separate calls each cross the main
      // thread and could stack up (or overtake each other) when it's busy.
      let outbox = ''
      let writing = false
      const flush = async () => {
        writing = true
        while (outbox && sessionId) {
          const id = sessionId
          const data = outbox
          outbox = ''
          const t = performance.now()
          try {
            await Terminals.Write(id, data)
            perf.sent(id, performance.now() - t)
          } catch {
            // The session ended; its exit event says so.
          }
        }
        outbox = ''
        writing = false
      }
      sendToSession = (data) => {
        if (!sessionId) return
        awaitingEcho = true
        outbox += data
        if (!writing) void flush()
      }
      typed = (data) => {
        // Read-only drops keystrokes; terminal reports (e.g. cursor position) still go through.
        if (readOnly && !isTerminalReport(data)) return
        if (onInput?.(data)) return
        sendToSession(data)
      }
      const input = term.onData((data) => {
        if (!readOnly) marks?.typed(data)
        typed(data)
      })
      // Every size the server hears about makes the shell redraw its prompt, and a
      // long prompt that wraps leaves a cut-off copy each time. While a divider is
      // dragged only the last size is sent, when the drag ends.
      let pendingSize: { cols: number; rows: number } | null = null
      const resize = term.onResize(({ cols, rows }) => {
        onSize?.(cols, rows)
        if (workspace.resizing) return void (pendingSize = { cols, rows })
        pendingSize = null
        if (sessionId) void Terminals.Resize(sessionId, cols, rows)
      })
      flushSize = () => {
        const size = pendingSize
        pendingSize = null
        if (size && sessionId) void Terminals.Resize(sessionId, size.cols, size.rows)
      }
      // The prompt's folder, for the file panel's "follow terminal". A shell
      // that sends OSC 7 is trusted over titles, which programs also set.
      let osc7 = false
      const safeCwd = (p: string) => (isWindows && source.kind === 'shell' ? localCwd(p) : p)
      const cwdReport = term.parser.registerOscHandler(7, (data) => {
        const p = safeCwd(cwdFromOsc7(data))
        if (p) {
          osc7 = true
          onCwd?.(p)
        }
        return true
      })
      // OSC 52: a program on the server (Claude Code, vim, tmux…) copies text to
      // the clipboard. Write only: a request to read the clipboard ("?") is
      // ignored, so a server can never see what you copied. With "only from the
      // pane you're using", copies from background panes, tabs or windows are dropped.
      let copiedTimer: ReturnType<typeof setTimeout> | undefined
      const serverCopy = term.parser.registerOscHandler(52, (data) => {
        const t = prefs.value.terminal
        const inUse = visible && focused && document.hasFocus()
        const text = t.serverCopy && (inUse || !t.serverCopyFocusedOnly) ? textFromOsc52(data) : ''
        if (text) {
          rememberServerCopy(text, clipSource)
          void Clipboard.SetText(text)
          clipboardHistory.record(text, clipSource)
          serverCopied = true
          clearTimeout(copiedTimer)
          copiedTimer = setTimeout(() => (serverCopied = false), 1500)
        }
        return true
      })
      const title = term.onTitleChange((t) => {
        onTitle?.(t)
        const p = osc7 ? '' : safeCwd(cwdFromTitle(t))
        if (p) onCwd?.(p)
      })
      let bellTimer: ReturnType<typeof setTimeout> | undefined
      const ring = term.onBell(() => {
        if (profile.bellSound) beep()
        if (profile.bellIcon) onBell?.()
        if (profile.bell !== 'visual') return
        bell = true
        clearTimeout(bellTimer)
        bellTimer = setTimeout(() => (bell = false), 150)
      })
      // Copy on select: copy when the mouse selection is finished, not on every change.
      const onMouseUp = () => {
        const text = prefs.value.terminal.copyOnSelect && term?.hasSelection() ? term.getSelection() : ''
        if (text) {
          void Clipboard.SetText(text)
          clipboardHistory.record(text, clipSource)
        }
      }
      // Our own menu replaces WebKit's (Cut/Inspect Element) over the terminal.
      // With right-click paste on, Shift+right-click still opens the menu.
      const onContextMenu = (e: MouseEvent) => {
        e.preventDefault()
        if (prefs.value.terminal.rightClickPaste && !e.shiftKey) pasteClipboard()
        else menu = { x: e.clientX, y: e.clientY }
      }
      // Ctrl+wheel zooms; trackpads send many small deltas, so add them up.
      let wheel = 0
      const onWheel = (e: WheelEvent) => {
        if (!(isMac ? e.metaKey : e.ctrlKey) || !prefs.value.terminal.ctrlWheelZoom) return
        e.preventDefault()
        e.stopPropagation()
        wheel += e.deltaMode === WheelEvent.DOM_DELTA_PIXEL ? e.deltaY : e.deltaY * 40
        if (Math.abs(wheel) < 40) return
        prefs.zoomBy(wheel < 0 ? 1 : -1)
        wheel = 0
      }
      // Pastes the browser delivers itself (middle-click on Linux, the Edit
      // menu on macOS) reach xterm's textarea; catch them first so they ask too.
      const onPaste = (e: ClipboardEvent) => {
        const text = e.clipboardData?.getData('text/plain') ?? ''
        if (copiedByServer(text) === undefined && cleanPaste(text) === text && (!prefs.value.terminal.confirmPaste || !lineBreak.test(text))) return
        e.preventDefault()
        e.stopPropagation()
        pasteText(text)
      }
      host.addEventListener('paste', onPaste, { capture: true })
      host.addEventListener('mouseup', onMouseUp)
      host.addEventListener('contextmenu', onContextMenu)
      // Capture, so xterm doesn't scroll the buffer as well.
      host.addEventListener('wheel', onWheel, { capture: true, passive: false })
      cleanups.push(() => {
        input.dispose()
        marks?.dispose()
        marks = undefined
        resize.dispose()
        title.dispose()
        cwdReport.dispose()
        serverCopy.dispose()
        clearTimeout(copiedTimer)
        ring.dispose()
        clearTimeout(bellTimer)
        host.removeEventListener('paste', onPaste, { capture: true })
        host.removeEventListener('mouseup', onMouseUp)
        host.removeEventListener('contextmenu', onContextMenu)
        host.removeEventListener('wheel', onWheel, { capture: true })
      })

      // Fit once the size settles: a maximize or panel drag resizes every frame,
      // and each fit reflows the scrollback and makes the remote side redraw.
      let settle: ReturnType<typeof setTimeout> | undefined
      const observer = new ResizeObserver(() => {
        clearTimeout(settle)
        // Hidden tabs have zero size; fitting them would shrink the PTY to 1x1.
        // A window being resized sends many sizes; wait until it stops.
        settle = setTimeout(() => host.offsetWidth > 0 && fit?.fit(), workspace.resizing ? 30 : 150)
      })
      observer.observe(host)
      cleanups.push(() => {
        observer.disconnect()
        clearTimeout(settle)
      })

      onSize?.(term.cols, term.rows)
      reconnect = () => void connect()
      restartSession = () => {
        if (sessionId) {
          // Stop listening first, so this hang-up isn't taken for a logout that closes the tab.
          const old = sessionId
          release(old)
          void Terminals.Close(old)
          perf.forgetSession(old)
          sessionId = undefined
          liveSession = undefined
          recording = ''
          exited = 0
        }
        void connect()
      }
      submitLogin = async (user: string, save: boolean) => {
        loginError = null
        if (save && source.kind === 'host') {
          try {
            await hostStore.setUser(source.hostId, user)
          } catch (e) {
            loginError = (e as { cause?: { message?: string } })?.cause?.message ?? errorMessage(e)
            return
          }
        }
        loginUser = user
        onLogin?.(user)
        asking = false
        await connect()
      }
      if (!asking) await connect()
    }

    // ssh exits 255 for its own errors (refused, lost connection, failed login);
    // other codes come from the remote shell. A run-once command keeps its
    // output on screen.
    const endedByUser = (code: number) =>
      code >= 0 && (source.kind === 'shell' || code !== 255 || serverGone()) && !(source.kind !== 'shell' && profile.command && !profile.keepShell)

    // ssh prints "Shared connection to X closed." (or "Connection to X closed
    // [by remote host].") only after a login worked, so a 255 with it means the
    // server shut down, rebooted or dropped; refused or failed logins don't print it.
    function serverGone(): boolean {
      const buf = term?.buffer.active
      if (!buf) return false
      const end = buf.baseY + buf.cursorY
      for (let y = end; y >= Math.max(0, end - 3); y--) {
        if (/\bConnection to \S+ closed\b/i.test(buf.getLine(y)?.translateToString(true) ?? '')) return true
      }
      return false
    }

    // ssh's own warning, printed before any login, so no server can fake it
    // into a session that worked (that one wouldn't end with 255 right here).
    function changedHostKey(): { host: string; fingerprint: string } | null {
      const buf = term?.buffer.active
      if (!buf || source.kind === 'shell') return null
      const end = buf.baseY + buf.cursorY
      let changed = false
      let host = ''
      let fingerprint = ''
      for (let y = Math.max(0, end - 30); y <= end; y++) {
        const line = buf.getLine(y)?.translateToString(true) ?? ''
        if (line.includes('REMOTE HOST IDENTIFICATION HAS CHANGED')) {
          changed = true
          host = ''
          fingerprint = ''
        }
        fingerprint = /^(SHA256:[A-Za-z0-9+/=]+)\.?$/.exec(line.trim())?.[1] ?? fingerprint
        host = /^Host key for (\S+) has changed/.exec(line.trim())?.[1] ?? host
      }
      return changed && host ? { host, fingerprint } : null
    }

    const connect = async () => {
      if (!term) return
      hostKey = null
      hostKeyError = ''
      if (exited !== null) term.write('\r\n\x1b[90m── reconnecting ──\x1b[0m\r\n')
      exited = null
      failed = null
      try {
        const asked = performance.now()
        sessionId = await changedHosts.around(() => launch(term!.cols, term!.rows))
        started = performance.now()
        if (!stepsReported) steps.start = started - asked
      } catch (err) {
        // A bad typed username goes back to the prompt rather than the error bar.
        const cause = (err as { cause?: { field?: string; message?: string } })?.cause
        if (loginUser !== null && cause?.field === 'user') {
          loginError = cause.message ?? 'Invalid username'
          asking = true
          return
        }
        failed = (err as Error)?.message ?? String(err)
        exited = -1
        onExit?.(-1)
        return
      }
      if (disposed) {
        release(sessionId)
        void Terminals.Close(sessionId)
        return
      }
      const id = sessionId
      onStart?.(id)
      liveSession = id
      recording = ''
      if (profile.record) void startRecording()
      claim(id, {
        data: (bytes) => {
          if (!stepsReported && started) {
            stepsReported = true
            const now = performance.now()
            steps.output = now - started
            perf.newTabDone({ ...steps, total: now - born })
          }
          if (awaitingEcho) {
            // Time the echo from arriving to the frame that shows it.
            awaitingEcho = false
            const t = performance.now()
            term?.write(bytes, () => requestAnimationFrame(() => perf.drawn(id, performance.now() - t)))
          } else term?.write(bytes)
          if (profile.scrollOnOutput) term?.scrollToBottom()
        },
        exit: (code) => {
          perf.forgetSession(id)
          if (sessionId === id) sessionId = undefined
          if (liveSession === id) liveSession = undefined
          recording = ''
          exited = code
          onExit?.(code)
          // Wait for xterm to parse the last output, which serverGone() reads.
          term?.write('', () => {
            hostKey = code === 255 ? changedHostKey() : null
            if (endedByUser(code)) onEnded?.()
          })
        },
      })
      if (focused) term.focus()
    }
    void start()

    return () => {
      disposed = true
      if (sessionId) {
        release(sessionId)
        void Terminals.Close(sessionId)
      }
      cleanups.forEach((fn) => fn())
      term?.dispose()
    }
  })

  async function forgetHostKey() {
    if (!hostKey || hostKeyBusy) return
    hostKeyBusy = true
    hostKeyError = ''
    try {
      await HostKeys.Forget(source.kind === 'host' ? source.hostId : 0, source.kind === 'target' ? source.target : '', hostKey.host)
      reconnect()
    } catch (e) {
      hostKeyError = errorMessage(e)
    } finally {
      hostKeyBusy = false
    }
  }

  function copySelection() {
    const text = term?.getSelection()
    if (text) {
      void Clipboard.SetText(text)
      clipboardHistory.record(text, clipSource)
    }
  }

  function pasteClipboard() {
    if (asking || exited !== null || readOnly) return
    void Clipboard.Text().then((text) => pasteText(text))
  }

  const serial = $derived(source.kind === 'host' && hostStore.get(source.hostId)?.protocol === 'serial')

  /** Sends a break signal on a serial console, e.g. to stop a switch while it starts. */
  export async function sendBreak() {
    if (!liveSession || readOnly) return
    try {
      await Terminals.SendBreak(liveSession)
    } catch (e) {
      notices.show(errorMessage(e))
    }
    term?.focus()
  }

  function menuItems(): MenuItem[] {
    const live = !asking && exited === null
    const a = actions
    const items: MenuItem[] = [
      { label: 'Copy', icon: 'copy', shortcut: keybindings.combo('copy'), disabled: !term?.hasSelection(), run: copySelection },
      { label: 'Paste', icon: 'clipboard', shortcut: keybindings.combo('paste'), disabled: !live || readOnly, run: pasteClipboard },
      { label: 'Select all', icon: 'selectAll', run: () => term?.selectAll() },
      { label: 'Clear scrollback', icon: 'eraser', run: () => term?.clear() },
      recording
        ? { label: 'Stop recording', icon: 'record', run: stopRecording }
        : { label: 'Start recording', icon: 'record', disabled: !live || !liveSession, run: () => void startRecording() },
    ]
    if (serial) items.push({ label: 'Send break', icon: 'zap', disabled: !live || readOnly, run: () => void sendBreak() })
    if (!a) return items
    items.push({ label: 'Set title…', icon: 'tag', shortcut: keybindings.combo('rename'), separator: true, run: a.rename })
    if (a.split) {
      const sp = a.split
      items.push(
        { label: 'Split auto', icon: 'splitAuto', shortcut: keybindings.combo('splitAuto'), run: () => sp('auto') },
        { label: 'Split right', icon: 'splitRight', shortcut: keybindings.combo('splitRight'), run: () => sp('row') },
        { label: 'Split down', icon: 'splitDown', shortcut: keybindings.combo('splitDown'), run: () => sp('column') },
      )
    }
    if (a.splitOther) items.push({ label: 'Split right with another host…', icon: 'server', shortcut: keybindings.combo('splitOther'), run: a.splitOther })
    if (a.splitOtherDown) items.push({ label: 'Split down with another host…', icon: 'server', shortcut: keybindings.combo('splitOtherDown'), run: a.splitOtherDown })
    items.push(
      { label: 'Open in new tab', icon: 'tab', shortcut: keybindings.combo('newTab'), run: a.newTab },
      { label: 'Close', icon: 'x', shortcut: keybindings.combo('closePane'), separator: true, run: a.close },
    )
    if (prefs.value.terminal.commandMarks) {
      items.push(
        { label: 'Previous command', icon: 'chevronsUp', shortcut: keybindings.combo('prevCommand'), separator: true, run: () => marks?.jump(-1) },
        { label: 'Next command', icon: 'chevronsDown', shortcut: keybindings.combo('nextCommand'), run: () => marks?.jump(1) },
      )
    }
    if (split) items.push({ label: maximized ? 'Restore split' : 'Maximize pane', icon: maximized ? 'restore' : 'maximize', shortcut: keybindings.combo('maximize'), run: a.toggleMaximized })
    items.push(
      { label: 'Read only', checked: readOnly, separator: !split, run: a.toggleReadOnly },
      { label: 'Show scrollbar', shortcut: keybindings.combo('scrollbar'), checked: showScrollbar, run: a.toggleScrollbar },
      { label: 'Zoom in', icon: 'zoomIn', shortcut: keybindings.combo('zoomIn'), separator: true, run: () => prefs.zoomBy(1) },
      { label: 'Zoom out', icon: 'zoomOut', shortcut: keybindings.combo('zoomOut'), run: () => prefs.zoomBy(-1) },
      { label: 'Reset zoom', icon: 'zoomReset', shortcut: keybindings.combo('zoomReset'), disabled: prefs.zoom === 0, run: () => (prefs.zoom = 0) },
      { label: 'Preferences…', icon: 'gear', shortcut: keybindings.combo('preferences'), separator: true, run: a.preferences },
    )
    return items
  }

  function eraseCode(v: string): string {
    return v === 'ctrl-h' ? '\x08' : v === 'del' ? '\x7f' : '\x1b[3~'
  }

  function termOptions() {
    const t = profile
    const palette = profileTheme(t, theme.terminal)
    // With a background image the terminal is see-through; the pane paints
    // the image and the shade behind it.
    const image = !!t.background
    return {
      fontFamily: prefs.fontFamilyOf(t),
      fontSize: prefs.fontSizeOf(t),
      lineHeight: t.lineHeight,
      letterSpacing: t.letterSpacing,
      fontWeight: t.fontWeight as FontWeight,
      fontWeightBold: t.fontWeightBold as FontWeight,
      cursorStyle: t.cursorStyle as 'block' | 'bar' | 'underline',
      cursorBlink: t.cursorBlink,
      scrollback: t.scrollback,
      scrollSensitivity: t.scrollSpeed,
      scrollOnUserInput: t.scrollOnKeypress,
      allowTransparency: image,
      theme: image ? { ...palette, background: '#00000000' } : palette,
    }
  }

  // Waits for a font so xterm measures cells with it rather than a fallback.
  async function loadFont(family: string) {
    try {
      await document.fonts.load(`${prefs.fontSizeOf(profile)}px ${family}`)
    } catch {
      // Unknown font: xterm uses the fallback in the list.
    }
  }

  // The GPU renderer, except behind a background image: WebKitGTK's WebGL
  // draws no text on a see-through terminal, so xterm's DOM renderer is used.
  // Only recently shown panes keep a GPU context (see perf.svelte.ts).
  let opened = $state(false)
  let webgl: WebglAddon | undefined
  const gpuToken = perf.token()
  // Bumped after a lost context so the effect makes a new one (a few times at most).
  let gpuLost = $state(0)
  // Turning command marks off removes the ones already made.
  $effect(() => {
    if (!prefs.value.terminal.commandMarks) marks?.clear()
  })
  // A hidden pane's output comes in fewer, larger pieces (see batch.go), so
  // busy background tabs don't slow down the one being typed in.
  $effect(() => {
    if (liveSession) void Terminals.SetVisible(liveSession, visible).catch(() => {})
  })
  $effect(() => {
    if (visible) perf.shown(gpuToken)
  })
  $effect(() => () => perf.forget(gpuToken))
  $effect(() => {
    const wanted = opened && !profile.background && perf.mayUseGpu(gpuToken) && gpuLost <= 3
    if (!term || !opened) return
    if (wanted && !webgl) {
      try {
        const t = performance.now()
        const addon = new WebglAddon()
        addon.onContextLoss(() => {
          addon.dispose()
          if (webgl === addon) {
            webgl = undefined
            perf.renderer[gpuToken] = 'standard'
            gpuLost++
          }
        })
        term.loadAddon(addon)
        webgl = addon
        if (!stepsReported) steps.gpu += performance.now() - t
      } catch {
        // No WebGL: xterm falls back to its DOM renderer.
      }
    } else if (!wanted && webgl) {
      webgl.dispose()
      webgl = undefined
    }
    perf.renderer[gpuToken] = webgl ? 'gpu' : 'standard'
  })

  // Apply preference changes to the live terminal. Only options that really
  // changed are set: saving any setting hands back new objects, and setting
  // xterm's theme (even an equal one) redraws the whole terminal.
  let applied: Record<string, unknown> = {}
  $effect(() => {
    const opts = termOptions()
    if (!term) return
    const changed = Object.fromEntries(
      Object.entries(opts).filter(([k, v]) => JSON.stringify(v) !== JSON.stringify(applied[k])),
    ) as Partial<typeof opts>
    if (Object.keys(changed).length === 0) return
    Object.assign(applied, changed)
    void loadFont(opts.fontFamily).then(() => {
      if (!term) return
      Object.assign(term.options, changed)
      // Cell size may have changed; refit so the PTY gets the new size.
      if (host.offsetWidth > 0) fit?.fit()
    })
  })

  // Also runs when the password box closes, so typing goes straight to the
  // terminal without a click (the box's field had the focus).
  $effect(() => {
    if (visible && focused && term && !asking && !passwordRequest) {
      requestAnimationFrame(() => {
        fit?.fit()
        term?.focus()
      })
    }
  })
</script>

<div class="relative h-full w-full">
  <!-- isolate keeps xterm's own z-indexed layers (e.g. the WebGL link canvas)
       inside this box, so the overlays below can sit on top and get clicks. -->
  <div bind:this={host} class="relative isolate h-full w-full select-text" class:hide-scrollbar={!showScrollbar} class:see-through={!!profile.background}></div>
  {#if recording || recordError}
    <span
      class="pointer-events-none absolute top-1.5 z-10 flex items-center gap-1 rounded-md px-2 py-0.5 font-mono text-[10px] {recordError ? 'bg-warning/15 text-warning' : 'bg-danger/15 text-danger-text'} {readOnly ? 'right-24' : 'right-3'}"
      role="status"
      title={recordError || `Recording output to ${recording}`}
    >
      {#if recordError}recording stopped{:else}<span class="size-1.5 animate-pulse rounded-full bg-danger" aria-hidden="true"></span>REC{/if}
    </span>
  {/if}
  {#if serverCopied}
    <span class="pointer-events-none absolute top-1.5 left-1/2 z-10 -translate-x-1/2 rounded-md bg-accent/15 px-2 py-0.5 font-mono text-[10px] text-accent" role="status">copied from the server</span>
  {/if}
  {#if readOnly}
    <span class="pointer-events-none absolute top-1.5 right-3 z-10 rounded-md bg-warning/15 px-2 py-0.5 font-mono text-[10px] text-warning">read only</span>
  {/if}
  {#if bell}
    <div class="pointer-events-none absolute inset-0 z-10 rounded-md bg-fg/10" aria-hidden="true"></div>
  {/if}
  {#if menu}
    <ContextMenu
      x={menu.x}
      y={menu.y}
      label="Terminal"
      items={menuItems()}
      onClose={() => {
        menu = null
        term?.focus()
      }}
    />
  {/if}
  {#if pasteAsk}
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <div
      role="alertdialog"
      aria-modal="false"
      aria-labelledby="paste-ask-title"
      tabindex="-1"
      class="absolute bottom-3 left-1/2 z-20 flex w-[min(30rem,calc(100%-2rem))] -translate-x-1/2 flex-col gap-2.5 rounded-xl border border-line bg-raised p-3.5 text-xs shadow-2xl"
      onkeydown={(e) => {
        if (e.key === 'Escape') {
          e.preventDefault()
          e.stopPropagation()
          answerPaste(false)
        }
      }}
    >
      <p id="paste-ask-title" class="text-[13px] font-medium text-fg">
        Paste {pasteAsk.lines} {pasteAsk.lines === 1 ? 'line' : 'lines'}{hostName ? ` into ${hostName}` : ''}?
      </p>
      {#if pasteAsk.from !== undefined}
        <p class="text-warning">A program on {pasteAsk.from || 'a server'} copied this text, not you. Check it before you paste.</p>
      {:else}
        <p class="text-muted">The text has line breaks; some shells run each line as soon as it arrives.</p>
      {/if}
      <pre class="max-h-24 overflow-hidden rounded-lg border border-line bg-field px-2.5 py-2 font-mono text-[11.5px] whitespace-pre-wrap text-text">{pasteAsk.preview}{pasteAsk.lines > 4 ? `\n… ${pasteAsk.lines - 4} more` : ''}</pre>
      <div class="flex items-center gap-2">
        {#if pasteAsk.from === undefined}
          <label class="mr-auto flex items-center gap-1.5 text-muted">
            <input type="checkbox" class="accent-accent" bind:checked={pasteDontAsk} />
            Don’t ask again
          </label>
        {:else}
          <span class="mr-auto"></span>
        {/if}
        <button class="rounded-md px-2.5 py-1 text-text hover:bg-fg/10" onclick={() => answerPaste(false)}>Cancel</button>
        <!-- svelte-ignore a11y_autofocus -->
        <button class="rounded-md bg-accent px-2.5 py-1 font-medium text-on-accent hover:bg-accent/90" autofocus onclick={() => answerPaste(true)}>Paste</button>
      </div>
    </div>
  {/if}
  {#if passwordRequest}
    {#key passwordRequest.requestId}<PasswordPrompt request={passwordRequest} />{/key}
  {:else if asking && source.kind === 'host'}
    <LoginPrompt
      hostId={source.hostId}
      {hostName}
      initialUser={loginUser ?? savedUser}
      error={loginError}
      onSubmit={(user, save) => submitLogin(user, save)}
    />
  {:else if exited !== null && hostKey}
    <div
      role="alert"
      class="absolute right-4 bottom-3 z-10 flex w-[min(34rem,calc(100%-2rem))] flex-col gap-2 rounded-xl border border-warning/50 bg-raised p-3.5 text-xs shadow-2xl"
    >
      <p class="text-[13px] font-semibold text-warning">The server's key changed</p>
      <p class="text-text">
        <span class="font-mono">{hostKey.host}</span> sent a different key than the one saved in your known_hosts, so ssh refused to connect.
        That's expected if the server was reinstalled or its keys were replaced. If you don't know why it changed, ask its admin first:
        someone could be in the middle of the connection.
      </p>
      {#if hostKey.fingerprint}<p class="text-muted">New key: <span class="font-mono break-all text-text">{hostKey.fingerprint}</span></p>{/if}
      {#if hostKeyError}<p class="text-warning">{hostKeyError}</p>{/if}
      <div class="flex justify-end gap-2">
        <button class="rounded-md px-2.5 py-1 text-text hover:bg-fg/10" onclick={() => reconnect()}>Reconnect</button>
        <button class="rounded-md bg-accent px-2.5 py-1 font-medium text-on-accent hover:bg-accent/90 disabled:opacity-60" disabled={hostKeyBusy} onclick={forgetHostKey}>
          Remove old key and reconnect
        </button>
      </div>
      <p class="text-[11px] text-subtle">ssh then shows the new key in the terminal and asks you to accept it.</p>
    </div>
  {:else if exited !== null}
    <div
      role="status"
      class="absolute right-4 bottom-3 z-10 flex max-w-[80%] items-center gap-3 rounded-lg border border-line bg-raised py-1.5 pr-1.5 pl-3 text-xs"
    >
      <span class="min-w-0 truncate font-mono {failed ? 'text-warning' : 'text-muted'}">
        {failed ?? `Session ended · exit code ${exited}`}
      </span>
      <button class="shrink-0 rounded-md bg-accent px-2.5 py-1 font-medium text-on-accent hover:bg-accent/90" onclick={() => reconnect()}>
        {source.kind === 'shell' ? 'Restart' : 'Reconnect'}
      </button>
    </div>
  {/if}
</div>
