import { describe, expect, it } from 'vitest'
import { checkTree, dividers, drag, fromOrientation, leaves, MAX_PANES, neighbour, paneRects, removePane, single, splitPane, swapPanes, type Node } from './layout'

describe('split tree', () => {
  it('splits, swaps and removes panes', () => {
    let t: Node = single(1)
    t = splitPane(t, 1, 2, 'row')
    t = splitPane(t, 2, 3, 'column')
    expect(leaves(t)).toEqual([1, 2, 3])
    expect(leaves(swapPanes(t, 1, 3))).toEqual([3, 2, 1])
    expect(leaves(removePane(t, 2)!)).toEqual([1, 3])
    expect(removePane(single(1), 1)).toBeNull()
  })

  it('gives each pane a rectangle that fills the area', () => {
    const t = splitPane(splitPane(single(1), 1, 2, 'row'), 2, 3, 'column')
    const r = paneRects(t)
    expect(r.get(1)).toEqual({ left: 0, top: 0, width: 50, height: 100 })
    expect(r.get(2)).toEqual({ left: 50, top: 0, width: 50, height: 50 })
    expect(r.get(3)).toEqual({ left: 50, top: 50, width: 50, height: 50 })
  })

  it('keeps a dragged divider inside its split', () => {
    const t = splitPane(single(1), 1, 2, 'row')
    const [d] = dividers(t)
    expect(d.axis).toBe('x')
    const moved = drag(t, d, 0.99) as { ratio: number }
    expect(moved.ratio).toBeCloseTo(0.9)
    expect((drag(t, d, 0.3) as { ratio: number }).ratio).toBeCloseTo(0.3)
  })

  it('builds old saved layouts', () => {
    expect(leaves(fromOrientation([1, 2, 3, 4], 'grid'))).toEqual([1, 2, 3, 4])
    const shares = paneRects(fromOrientation([1, 2, 3], 'row', [0.5, 0.25, 0.25]))
    expect(shares.get(1)!.width).toBeCloseTo(50)
    expect(shares.get(3)!.width).toBeCloseTo(25)
    expect(() => fromOrientation([], 'row')).toThrow()
  })

  it('finds the pane in a direction', () => {
    const rects = [...paneRects(splitPane(splitPane(single(0), 0, 1, 'row'), 1, 2, 'column')).values()]
    expect(neighbour(rects, 0, 'right')).toBe(1)
    expect(neighbour(rects, 1, 'down')).toBe(2)
    expect(neighbour(rects, 0, 'left')).toBe(-1)
  })
})

describe('checkTree (layouts read from settings)', () => {
  const good = { dir: 'row', ratio: 0.5, a: { pane: 1 }, b: { pane: 2 } }

  it('accepts a split of exactly the given panes', () => {
    expect(checkTree(good, [1, 2])).toEqual(good)
  })

  it('refuses broken or mismatched trees', () => {
    expect(checkTree(null, [1])).toBeNull()
    expect(checkTree({ ...good, dir: 'diagonal' }, [1, 2])).toBeNull()
    expect(checkTree(good, [1, 2, 3])).toBeNull() // a pane missing
    expect(checkTree(good, [1])).toBeNull() // an unknown pane
    expect(checkTree({ ...good, b: { pane: 1 } }, [1, 2])).toBeNull() // a pane twice
  })

  it('clamps bad ratios', () => {
    expect((checkTree({ ...good, ratio: 5 }, [1, 2]) as { ratio: number }).ratio).toBe(0.9)
    expect((checkTree({ ...good, ratio: 'x' }, [1, 2]) as { ratio: number }).ratio).toBe(0.5)
  })

  it('refuses trees deeper than the pane limit', () => {
    let deep: unknown = { pane: 0 }
    for (let i = 1; i <= MAX_PANES + 1; i++) deep = { dir: 'row', ratio: 0.5, a: deep, b: { pane: i } }
    expect(checkTree(deep, Array.from({ length: MAX_PANES + 2 }, (_, i) => i))).toBeNull()
  })
})
