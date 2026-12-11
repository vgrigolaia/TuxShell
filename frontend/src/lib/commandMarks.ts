import type { IDecoration, IDisposable, IMarker, Terminal } from '@xterm/xterm'

/**
 * Marks where commands were run, so a long output can be skipped back to its
 * start: a mark on the scrollbar (click it to go there; hover shows the
 * command), a bar at the left edge of the line, and jumps to the previous or
 * next command.
 *
 * Nothing is installed on the server. A command is the line the cursor was on
 * when Enter was typed in the normal screen (not in vim, less, htop…). A shell
 * that reports its prompts with OSC 133 (shell integration) marks the prompt
 * itself; Enter then adds nothing for that prompt. Only the current prompt
 * counts: after ssh to a server whose shell doesn't report, Enter marks again.
 */
export class CommandMarks {
  private marks: { marker: IMarker; deco?: IDecoration; text: string }[] = []
  // The shell marked the current prompt (OSC 133;A) since the last Enter.
  private promptReported = false
  private subs: IDisposable[] = []
  private ruler: HTMLDivElement
  private frame = 0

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
          this.promptReported = true
          this.add()
        }
        return true
      }),
      term.onWriteParsed(() => this.schedule()),
      term.onResize(() => this.schedule()),
      term.buffer.onBufferChange(() => this.schedule()),
    )
    // Drawn over the scrollbar's track; only the marks take clicks.
    this.ruler = document.createElement('div')
    Object.assign(this.ruler.style, { position: 'absolute', top: '0', right: '0', bottom: '0', width: '12px', pointerEvents: 'none', zIndex: '10' })
    this.ruler.setAttribute('aria-hidden', 'true')
    host.appendChild(this.ruler)
  }

  /** Called for typed input; Enter in the normal screen marks the cursor line. */
  typed(data: string) {
    if (!data.includes('\r') || this.term.buffer.active.type !== 'normal') return
    const reported = this.promptReported
    this.promptReported = false
    if (!reported) this.add()
  }

  private add() {
    if (!this.enabled()) return
    this.prune()
    const buf = this.term.buffer.active
    const line = buf.baseY + buf.cursorY
    if (this.marks.some((m) => m.marker.line === line)) return
    const marker = this.term.registerMarker(0)
    if (!marker) return
    const color = this.color()
    const deco = this.term.registerDecoration({ marker, width: 1, layer: 'top' })
    deco?.onRender((el) => {
      el.style.pointerEvents = 'none'
      el.style.width = '3px'
      el.style.background = color
      el.style.borderRadius = '2px'
    })
    marker.onDispose(() => {
      deco?.dispose()
      this.schedule()
    })
    const text = buf.getLine(line)?.translateToString(true).trim() ?? ''
    this.marks.push({ marker, deco, text })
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
        if (!m.marker.isDisposed) this.term.scrollToLine(m.marker.line)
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
    this.term.scrollToLine(target)
    return true
  }

  /** Removes every mark (when the setting is turned off). */
  clear() {
    for (const m of this.marks) m.marker.dispose()
    this.marks = []
    this.schedule()
  }

  dispose() {
    cancelAnimationFrame(this.frame)
    for (const s of this.subs) s.dispose()
    for (const m of this.marks) m.marker.dispose()
    this.marks = []
    this.ruler.remove()
  }
}
