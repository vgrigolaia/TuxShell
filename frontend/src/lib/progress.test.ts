import { describe, expect, it, vi } from 'vitest'

// No window or backend here: only the texts.
vi.mock('@wailsio/runtime', () => ({ Events: { On: () => () => {} }, Call: { ByID: async () => null } }))
vi.mock('./hosts.svelte', () => ({ hostStore: {}, errorMessage: String }))
vi.mock('./settings.svelte', () => ({ prefs: { value: {} } }))
vi.mock('./snippets.svelte', () => ({ snippets: {} }))
vi.mock('./tunnels.svelte', () => ({ tunnels: {} }))

const { progressText, syncedText } = await import('./cloudsync.svelte')

describe('sync progress', () => {
  it('says what went and what is left', () => {
    expect(progressText({ vaultId: '', upload: true, done: 40, total: 165 })).toBe('Uploading 40 of 165 · 125 left')
    expect(progressText({ vaultId: 'v1', upload: false, done: 3, total: 3 })).toBe('Downloading 3 of 3 · 0 left')
    expect(progressText({ vaultId: '', upload: false, done: 200, total: 0 })).toBe('Downloading · 200 so far')
  })
  it('sums up the last sync', () => {
    expect(syncedText({ sent: 5, received: 2 })).toBe('5 sent, 2 received')
    expect(syncedText({ sent: 0, received: 1 })).toBe('1 received')
    expect(syncedText({ sent: 0, received: 0 })).toBe('')
  })
})
