import { beforeEach, describe, expect, it } from 'vitest'
import type { Terminal } from '@xterm/xterm'
import { CommandMarks } from './commandMarks'

// Just enough DOM for the scrollbar layer (Vitest runs in Node).
function fakeElement(): any {
  return {
    style: {},
    children: [] as unknown[],
    clientHeight: 100,
    setAttribute() {},
    addEventListener() {},
    appendChild(c: unknown) {
      this.children.push(c)
    },
    replaceChildren() {
      this.children = []
    },
    remove() {},
  }
}
;(globalThis as any).document = { createElement: fakeElement }
;(globalThis as any).requestAnimationFrame = () => 1
;(globalThis as any).cancelAnimationFrame = () => {}

const noop = { dispose() {} }

function fakeTerm() {
  let osc: ((data: string) => boolean) | undefined
  const t = {
    scrolledTo: -1,
    buffer: {
      active: { type: 'normal', baseY: 0, cursorY: 0, viewportY: 0, length: 0, getLine: () => ({ translateToString: () => '$ cmd' }) },
      onBufferChange: () => noop,
    },
    parser: {
      registerOscHandler: (_n: number, h: (data: string) => boolean) => {
        osc = h
        return noop
      },
    },
    onWriteParsed: () => noop,
    onResize: () => noop,
    registerMarker() {
      const a = t.buffer.active
      return { line: a.baseY + a.cursorY, isDisposed: false, onDispose() {}, dispose() {} }
    },
    registerDecoration: () => undefined,
    scrollToLine(l: number) {
      t.scrolledTo = l
    },
    scrollToBottom() {
      t.scrolledTo = Infinity
    },
    osc: (d: string) => osc?.(d),
    at(line: number) {
      t.buffer.active.baseY = line
      t.buffer.active.cursorY = 0
    },
  }
  return t
}

describe('command marks', () => {
  let t: ReturnType<typeof fakeTerm>
  let on: boolean
  let marks: CommandMarks
  beforeEach(() => {
    t = fakeTerm()
    on = true
    marks = new CommandMarks(t as unknown as Terminal, fakeElement(), () => '#f00', () => on)
  })

  it('marks Enter in the normal screen only, once per line', () => {
    t.at(10)
    marks.typed('ls')
    marks.typed('\r')
    marks.typed('\r')
    t.buffer.active.type = 'alternate'
    t.at(20)
    marks.typed('\r')
    expect(marks.lines()).toEqual([10])
  })

  it('lets a shell that reports prompts mark them, and Enter again after ssh', () => {
    t.at(5)
    t.osc('A')
    marks.typed('\r') // the shell already marked this prompt
    t.at(8)
    marks.typed('\r') // a server's shell that reports nothing
    expect(marks.lines()).toEqual([5, 8])
  })

  it('jumps to the previous and next command from the top of the view', () => {
    for (const l of [10, 50, 90]) {
      t.at(l)
      marks.typed('\r')
    }
    t.buffer.active.viewportY = 60
    expect(marks.jump(-1)).toBe(true)
    expect(t.scrolledTo).toBe(50)
    expect(marks.jump(1)).toBe(true)
    expect(t.scrolledTo).toBe(90)
    t.buffer.active.viewportY = 90
    expect(marks.jump(1)).toBe(false)
    expect(t.scrolledTo).toBe(Infinity)
  })

  it('makes no marks while turned off, and clear removes them', () => {
    t.at(3)
    marks.typed('\r')
    marks.clear()
    on = false
    t.at(4)
    marks.typed('\r')
    expect(marks.lines()).toEqual([])
  })
})
