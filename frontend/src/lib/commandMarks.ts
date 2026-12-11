import type { IDisposable, IMarker, Terminal } from '@xterm/xterm'

/**
 * Marks where commands were run, so a long output can be skipped back to its
 * start: a mark on the scrollbar (click it to go there; hover shows the
 * command) and jumps to the previous or next command, which light up the
 * line for a moment.
 *
 * Nothing is installed on the server. A command is Enter typed in the normal
 * screen (not in vim, less, htop…) after something was typed at the prompt;
 * Enter on an empty prompt marks nothing. The mark goes on the cursor line, or
 * on the prompt's first line when the shell reported it with OSC 133;A (shell
 * integration). That report counts for the current prompt only: after ssh to a
 * server whose shell doesn't report, the cursor line is used again.
 */
export class CommandMarks {
  private marks: { marker: IMarker; text: string }[] = []
  // Absolute line of the current prompt as the shell reported it, if it did.
  private promptLine: number | null = null
  // Something other than Enter was typed since the last Enter.
  private typedSince = false
  private subs: IDisposable[] = []
  private ruler: HTMLDivElement
  private frame = 0
  private flash: IDisposable | undefined
  private flashTimer: ReturnType<typeof setTimeout> | undefined

  constructor(
    private term: Terminal,
    host: HTMLElement,
    private color: () => string,
    private enabled: () => boolean,
  ) {
    // OSC 133 ; A = prompt start (FinalTerm / shell integration).
    this.subs.push(
      term.parser.registerOscHandler(133, (data) => {
        if (data.startsWith('A')) {
          const buf = term.buffer.active
          this.promptLine = buf.baseY + buf.cursorY
          this.typedSince = false
        }
        return true
      }),
      term.onWriteParsed(() => this.schedule()),
      term.onResize(() => this.schedule()),
      term.buffer.onBufferChange(() => this.schedule()),
    )
    // Drawn over the scrollbar (xterm.css puts it at z-index 11), so a click on a
    // mark reaches the mark and not the track; only the marks take clicks.
    this.ruler = document.createElement('div')
    Object.assign(this.ruler.style, { position: 'absolute', top: '0', right: '0', bottom: '0', width: '12px', pointerEvents: 'none', zIndex: '12' })
    this.ruler.setAttribute('aria-hidden', 'true')
    host.appendChild(this.ruler)
  }

  /** Called for typed input; Enter after a command in the normal screen marks it. */
  typed(data: string) {
    if (this.term.buffer.active.type !== 'normal') return
    const enter = data.indexOf('\r')
    if (enter < 0) {
      if (data) this.typedSince = true
      return
    }
    // "ls\r" can come in one piece (fast typing, a pasted line).
    const command = this.typedSince || enter > 0
    const buf = this.term.buffer.active
    const line = this.promptLine ?? buf.baseY + buf.cursorY
    this.typedSince = false
    this.promptLine = null
    if (command) this.add(line)
  }

  private add(line: number) {
    if (!this.enabled()) return
    this.prune()
    if (this.marks.some((m) => m.marker.line === line)) return
    const buf = this.term.buffer.active
    const marker = this.term.registerMarker(line - (buf.baseY + buf.cursorY))
    if (!marker) return
    marker.onDispose(() => this.schedule())
    const text = buf.getLine(line)?.translateToString(true).trim() ?? ''
    this.marks.push({ marker, text })
    this.schedule()
  }

  private prune() {
    this.marks = this.marks.filter((m) => !m.marker.isDisposed)
  }

  // Redraws the scrollbar marks once per frame at most.
  private schedule() {
    if (this.frame) return
    this.frame = requestAnimationFrame(() => {
      this.frame = 0
      this.draw()
    })
  }

  private draw() {
    this.prune()
    const buf = this.term.buffer.active
    this.ruler.replaceChildren()
    // Full-screen programs have no scrollback; their screen has no marks.
    if (buf.type !== 'normal' || buf.baseY === 0) return
    const height = this.ruler.clientHeight
    const color = this.color()
    for (const m of this.marks) {
      const el = document.createElement('div')
      const top = Math.min(height - 4, Math.max(0, Math.round((m.marker.line / buf.length) * height) - 2))
      Object.assign(el.style, {
        position: 'absolute',
        top: `${top}px`,
        right: '1px',
        left: '1px',
        height: '4px',
        borderRadius: '2px',
        background: color,
        cursor: 'pointer',
        pointerEvents: 'auto',
      })
      el.title = m.text || 'Command'
      el.addEventListener('mousedown', (e) => {
        e.preventDefault()
        e.stopPropagation()
        if (!m.marker.isDisposed) this.go(m.marker)
      })
      this.ruler.appendChild(el)
    }
  }

  /** The marked lines, oldest first. */
  lines(): number[] {
    this.prune()
    return this.marks.map((m) => m.marker.line).sort((a, b) => a - b)
  }

  /**
   * Scrolls to the previous (-1) or next (+1) command above or below the top
   * of the view. Returns false when there is none (next past the last one
   * scrolls to the bottom).
   */
  jump(dir: -1 | 1): boolean {
    const top = this.term.buffer.active.viewportY
    const lines = this.lines()
    const target = dir < 0 ? lines.filter((l) => l < top).pop() : lines.find((l) => l > top)
    if (target === undefined) {
      if (dir > 0) this.term.scrollToBottom()
      return false
    }
    const m = this.marks.find((x) => x.marker.line === target)
    if (m) this.go(m.marker)
    return true
  }

  // Scrolls to a mark and lights its line up for a moment.
  private go(marker: IMarker) {
    this.term.scrollToLine(marker.line)
    this.flash?.dispose()
    clearTimeout(this.flashTimer)
    const color = this.color()
    const deco = this.term.registerDecoration({ marker, width: this.term.cols, layer: 'top' })
    deco?.onRender((el) => {
      el.style.pointerEvents = 'none'
      el.style.background = `color-mix(in srgb, ${color} 25%, transparent)`
    })
    this.flash = deco
    this.flashTimer = setTimeout(() => deco?.dispose(), 900)
  }

  /** Removes every mark (when the setting is turned off). */
  clear() {
    for (const m of this.marks) m.marker.dispose()
    this.marks = []
    this.schedule()
  }

  dispose() {
    cancelAnimationFrame(this.frame)
    clearTimeout(this.flashTimer)
    this.flash?.dispose()
    for (const s of this.subs) s.dispose()
    for (const m of this.marks) m.marker.dispose()
    this.marks = []
    this.ruler.remove()
  }
}
