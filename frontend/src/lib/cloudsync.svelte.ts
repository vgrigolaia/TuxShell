import { Events } from '@wailsio/runtime'
import * as SyncService from '../../bindings/github.com/vgrigolaia/tuxshell/internal/cloudsync/service'
import type { Status } from '../../bindings/github.com/vgrigolaia/tuxshell/internal/cloudsync/models'
import { errorMessage, hostStore } from './hosts.svelte'
import { snippets } from './snippets.svelte'

export type { Status as SyncStatus }

/** The hosted service; the server field in Preferences can point elsewhere (a test server on this computer). */
export const DEFAULT_SYNC_SERVER = 'https://sync.tuxshell.io'

/** Sign-in state of end-to-end encrypted sync. Never holds a key, token or the Secret Key. */
class CloudSync {
  status = $state<Status>({ signedIn: false, email: '', server: '', syncing: false, lastSync: 0, lastError: '', kitPending: false })
  busy = $state(false)
  error = $state('')

  start() {
    void this.refresh()
    const offStatus = Events.On('sync:status', (ev) => (this.status = ev.data as Status))
    // Records changed here by a sync: reload the lists.
    const offChanged = Events.On('sync:changed', () => {
      void hostStore.load()
      void snippets.load()
    })
    return () => {
      offStatus()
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
      this.error = errorMessage(e)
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

  syncNow() {
    return this.act(() => SyncService.SyncNow())
  }

  saveKit() {
    return this.act(() => SyncService.SaveEmergencyKit())
  }

  signOut() {
    return this.act(() => SyncService.SignOut())
  }
}

export const cloudSync = new CloudSync()
