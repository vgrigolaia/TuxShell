/** The folder a terminal says it is in, for the file panel's "follow terminal". */

/** "file://host/path" (percent-encoded) to "/path". */
export function cwdFromOsc7(data: string): string {
  try {
    const u = new URL(data)
    return u.protocol === 'file:' ? decodeURIComponent(u.pathname) : ''
  } catch {
    return ''
  }
}

/** The folder in titles like "user@host: ~/app" or "user@host:/etc" (bash's defaults). */
export function cwdFromTitle(t: string): string {
  const m = /^[^\s@]+@[^\s:]+: ?([~/].*)$/.exec(t.trim())
  return m ? m[1] : ''
}

/**
 * A folder a local tab on Windows reports, if it is on a drive or in the home folder, else "". Anything printed in the
 * tab can report one, and Windows sends the user's login hash to the computer in a path like \\server\share.
 */
export function localCwd(p: string): string {
  if (/^~([\\/]|$)/.test(p)) return p
  const m = /^\/?([A-Za-z]:[\\/].*)$/.exec(p)
  return m ? m[1] : ''
}
