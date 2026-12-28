// Control characters except tab and line breaks. Pasted into a terminal they act like keys: ESC [201~ ends a bracketed
// paste, so what follows would run without Enter, and Ctrl+O runs the line too. Nobody sees them in the text before.
// eslint-disable-next-line no-control-regex
const control = /[\x00-\x08\x0b\x0c\x0e-\x1f\x7f-\x9f]/g

/** Text as it may be pasted into a terminal. xterm.js doesn't filter it. */
export const cleanPaste = (text: string) => text.replace(control, '')
