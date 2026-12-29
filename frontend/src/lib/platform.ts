/** True in the macOS build (WebKit there reports a Macintosh user agent). */
export const isMac = /Macintosh|Mac OS X/.test(navigator.userAgent)

/** True in the Windows build (WebView2). */
export const isWindows = /Windows NT/.test(navigator.userAgent)

/** Where saved passwords are kept on this system. */
export const keyringName = isWindows ? 'Windows Credential Manager' : isMac ? 'macOS Keychain' : 'GNOME Keyring or KWallet'

/** A shortcut label for this platform: "Ctrl+Shift+L" becomes "⇧⌘L" on macOS. */
export function keys(label: string): string {
  if (!isMac) return label
  return label
    .replace(/Ctrl\+Shift\+/g, '⇧⌘')
    .replace(/Ctrl\+Alt\+/g, '⌥⌘')
    .replace(/Ctrl\+click/g, '⌘-click')
    .replace(/Ctrl\+mouse wheel/g, '⌘+scroll')
    .replace(/Ctrl[+ ]/g, '⌘')
    .replace(/Cmd\+/g, '⌘')
    .replace(/Shift\+/g, '⇧')
}
