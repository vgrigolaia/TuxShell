// Files picked with "Copy" in the Files panel, waiting to be pasted on another
// server (or in another folder). Shared by every tab, since the one Files panel
// follows the active tab. Only names and paths, never file contents.

import type { Location } from '../../bindings/github.com/vgrigolaia/tuxshell/internal/files/models'

export interface CopiedFiles {
  from: Location
  /** Where they come from, as the panel names it ("fj-db01", "This computer"). */
  fromLabel: string
  /** The Files panel source they belong to ("host:3", "target:x", "local"). */
  source: string
  dir: string
  names: string[]
}

let copied = $state<CopiedFiles | null>(null)

export const fileCopy = {
  get value() {
    return copied
  },
  set(c: CopiedFiles) {
    copied = c
  },
  clear() {
    copied = null
  },
}

/** Whether two locations are the same place (host and login user, target, or this computer). */
export function sameLocation(a: Location, b: Location): boolean {
  return a.kind === b.kind && a.hostId === b.hostId && a.user === b.user && a.target === b.target
}
