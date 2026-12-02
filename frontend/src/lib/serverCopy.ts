// Text that programs on a server copied to the clipboard (OSC 52), so a paste
// of it can ask first. Kept in memory only, never saved.

const recent = new Map<string, string>() // text → host that copied it
const keep = 20

/** Notes that `from` (a host name) copied `text`. */
export function rememberServerCopy(text: string, from: string) {
  recent.delete(text)
  recent.set(text, from)
  if (recent.size > keep) recent.delete(recent.keys().next().value as string)
}

/** The host that copied `text`, or undefined when a server didn't copy it. */
export function serverCopySource(text: string): string | undefined {
  return recent.get(text)
}

/** Forgets `text` once you chose to paste it, so it doesn't ask again. */
export function forgetServerCopy(text: string) {
  recent.delete(text)
}

/** The text of an OSC 52 "targets;base64" copy; "" for a read request ("?"),
 *  bad data, text with a NUL, or more than about 1 MB. */
export function textFromOsc52(data: string): string {
  const b64 = data.slice(data.indexOf(';') + 1)
  if (!b64 || b64 === '?' || b64.length > 1_400_000 || !data.includes(';')) return ''
  try {
    const bin = atob(b64)
    const text = new TextDecoder('utf-8', { fatal: true }).decode(Uint8Array.from(bin, (c) => c.charCodeAt(0)))
    // The clipboard keeps only the part before a NUL (C strings), so that part
    // would paste without the "copied by a server" box. Refuse such copies.
    return text.includes('\0') ? '' : text
  } catch {
    return ''
  }
}
