import { Events } from '@wailsio/runtime'
import * as SyncService from '../../bindings/github.com/vgrigolaia/tuxshell/internal/cloudsync/service'
import type { Emails, KitInfo, Status } from '../../bindings/github.com/vgrigolaia/tuxshell/internal/cloudsync/models'
import { errorMessage, hostStore } from './hosts.svelte'
import { prefs } from './settings.svelte'
import { snippets } from './snippets.svelte'
import { tunnels } from './tunnels.svelte'

export type { Status as SyncStatus }

/** cloudsync.Progress in Go, the data of sync:progress. */
export interface SyncProgress {
  /** "" for the user's own hosts. */
  vaultId: string
  upload: boolean
  done: number
  /** 0 while it isn't known yet. */
  total: number
}

/** The hosted service; the server field in Preferences can point elsewhere (a test server on this computer). */
export const DEFAULT_SYNC_SERVER = 'https://sync.tuxshell.io'

/** Sign-in state of end-to-end encrypted sync. Never holds a key, token or the Secret Key. */
class CloudSync {
  status = $state<Status>({ signedIn: false, email: '', server: '', syncing: false, lastSync: 0, lastError: '', sent: 0, received: 0, kitPending: false, needsPassword: false, needsVerify: false, codeNotSent: false, deleteKind: '', deleteCount: 0, signUpKey: false })
  /** Added addresses, for invites to a work address. They can't sign in. */
  emails = $state<Emails>({ available: false, emails: [], adding: '' })
  /** How far the running sync is; null when there is nothing to show. */
  progress = $state<SyncProgress | null>(null)
  busy = $state(false)
  error = $state('')

  /** One word for icons and labels. */
  state = $derived.by((): 'off' | 'syncing' | 'problem' | 'kit' | 'ok' => {
    const st = this.status
    if (!st.signedIn) return 'off'
    if (st.syncing) return 'syncing'
    if (st.lastError) return 'problem'
    if (st.kitPending) return 'kit'
    return 'ok'
  })

  start() {
    void this.refresh()
    const offStatus = Events.On('sync:status', (ev) => {
      this.status = ev.data as Status
      if (!this.status.syncing) this.progress = null
    })
    const offProgress = Events.On('sync:progress', (ev) => (this.progress = ev.data as SyncProgress))
    // Back at the window: see what teammates changed without waiting for the next timed sync (Go limits how often).
    const onFocus = () => void SyncService.Focused().catch(() => {})
    window.addEventListener('focus', onFocus)
    // Records changed here by a sync: reload the lists.
    const offChanged = Events.On('sync:changed', () => {
      void hostStore.load()
      void snippets.load()
      void tunnels.load()
      void prefs.reloadSynced()
    })
    return () => {
      offStatus()
      offProgress()
      window.removeEventListener('focus', onFocus)
      offChanged()
    }
  }

  async refresh() {
    try {
      this.status = await SyncService.Status()
    } catch {
      // keep the last status
    }
  }

  private async act(f: () => Promise<unknown>): Promise<boolean> {
    this.busy = true
    this.error = ''
    try {
      await f()
      await this.refresh()
      return true
    } catch (e) {
      const msg = errorMessage(e)
      this.error = msg.charAt(0).toUpperCase() + msg.slice(1)
      return false
    } finally {
      this.busy = false
    }
  }

  signUp(server: string, email: string, password: string) {
    return this.act(() => SyncService.SignUp(server, email, password))
  }

  signIn(server: string, email: string, password: string, secretKey: string) {
    return this.act(() => SyncService.SignIn(server, email, password, secretKey))
  }

  /** Picks a saved Emergency Kit; Go keeps the Secret Key and returns only the file name, email and server.
   *  null when cancelled or unreadable (the reason is in error). */
  async loadKit(): Promise<KitInfo | null> {
    this.error = ''
    try {
      const info = await SyncService.LoadEmergencyKit()
      return info.file ? info : null
    } catch (e) {
      const msg = errorMessage(e)
      this.error = msg.charAt(0).toUpperCase() + msg.slice(1)
      return null
    }
  }

  forgetKit() {
    void SyncService.ForgetEmergencyKit()
  }

  changePassword(current: string, next: string) {
    return this.act(() => SyncService.ChangePassword(current, next))
  }

  /** Emails a code for resetPassword, or another one. */
  requestPasswordCode() {
    return this.act(() => SyncService.RequestPasswordCode())
  }

  /** A new password when the current one is forgotten; only while this computer is signed in. */
  resetPassword(code: string, next: string) {
    return this.act(() => SyncService.ResetPassword(code, next))
  }

  deleteAccount(password: string) {
    return this.act(() => SyncService.DeleteAccount(password))
  }

  verifyEmail(code: string) {
    return this.act(() => SyncService.VerifyEmail(code))
  }

  async loadEmails() {
    try {
      this.emails = await SyncService.Emails()
    } catch {
      // keep the last list; nothing depends on it
    }
  }

  forgetEmails() {
    this.emails = { available: false, emails: [], adding: '' }
  }

  private async emailAct(f: () => Promise<unknown>) {
    const ok = await this.act(f)
    await this.loadEmails()
    return ok
  }

  /** Sends a code to another address, or another code. */
  addEmail(email: string) {
    return this.emailAct(() => SyncService.AddEmail(email))
  }

  verifyAddedEmail(code: string) {
    return this.emailAct(() => SyncService.VerifyAddedEmail(code))
  }

  removeEmail(email: string) {
    return this.emailAct(() => SyncService.RemoveEmail(email))
  }

  resendCode() {
    return this.act(() => SyncService.ResendCode())
  }

  signInAgain(password: string) {
    return this.act(() => SyncService.SignInAgain(password))
  }

  syncNow() {
    return this.act(() => SyncService.SyncNow())
  }

  /** Sync stopped before a mass deletion: the user deleted them on purpose. */
  confirmDeletions() {
    return this.act(() => SyncService.ConfirmDeletions())
  }

  /** Sync stopped before a mass deletion: they went missing here, bring them back from the synced copy. */
  restoreDeleted() {
    return this.act(() => SyncService.RestoreDeleted())
  }

  saveKit() {
    return this.act(() => SyncService.SaveEmergencyKit())
  }

  signOut() {
    return this.act(() => SyncService.SignOut())
  }
}

export const cloudSync = new CloudSync()

/** "Uploading 40 of 165 · 125 left"; the total of a download isn't known at first. */
export function progressText(p: SyncProgress): string {
  const what = p.upload ? 'Uploading' : 'Downloading'
  if (!p.total) return `${what} · ${p.done} so far`
  return `${what} ${p.done} of ${p.total} · ${p.total - p.done} left`
}

/** What the last sync moved: "5 sent, 2 received"; "" when nothing changed. */
export const syncedText = (st: Pick<Status, 'sent' | 'received'>) => [st.sent ? `${st.sent} sent` : '', st.received ? `${st.received} received` : ''].filter(Boolean).join(', ')

/** "just now", "5 min ago", or a date. */
export function syncedAgo(ms: number, now = Date.now()): string {
  if (!ms) return 'not yet'
  const s = Math.round((now - ms) / 1000)
  if (s < 60) return 'just now'
  if (s < 3600) return `${Math.round(s / 60)} min ago`
  return new Date(ms).toLocaleString()
}
