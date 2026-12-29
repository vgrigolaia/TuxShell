import { Events } from '@wailsio/runtime'
import * as AppLock from '../../bindings/github.com/vgrigolaia/tuxshell/internal/applock/service'
import type { Options, Status } from '../../bindings/github.com/vgrigolaia/tuxshell/internal/applock/models'

const errorMessage = (e: unknown) => (e && typeof e === 'object' && 'message' in e ? String(e.message) : String(e))

export type { Options }

/** Options offered when the lock is turned on (the same as Go's DefaultOptions). */
export const defaultLockOptions: Options = { startup: 'session', idleMinutes: 30, onScreenLock: true, systemUnlock: false, preferSystem: false }

/** What the computer's own login is called: on a button and in a sentence. */
export const systemLoginName = (system: string) =>
  system === 'touchid' ? 'Touch ID' : system === 'hello' ? 'Windows Hello' : "the computer's login"

/** How often user activity is reported to Go at most (it only needs minutes). */
const ACTIVITY_EVERY_MS = 20_000

/**
 * The optional app lock. Go decides: it starts locked or not, locks on idle and screen lock, and refuses guarded
 * calls while locked. This store mirrors the status, and the lock screen sits over the app while locked.
 */
class AppLockState {
  status = $state<Status>({ enabled: false, locked: false, options: { ...defaultLockOptions }, retryInMs: 0, system: '' })
  /** false until Go answered once, so nothing of the app shows before Go said whether it's locked. */
  ready = $state(false)
  private lastActivity = 0

  get locked() {
    return this.status.locked
  }

  async start() {
    const off = Events.On('applock:changed', (ev) => (this.status = ev.data as Status))
    try {
      this.status = await AppLock.Status()
    } catch {
      // keep the default (unlocked): an app without the service can't be locked
    }
    this.ready = true
    const onActivity = () => {
      if (!this.status.enabled || this.status.locked || !this.status.options.idleMinutes) return
      const now = Date.now()
      if (now - this.lastActivity < ACTIVITY_EVERY_MS) return
      this.lastActivity = now
      void AppLock.Activity()
    }
    const opts = { capture: true, passive: true }
    for (const ev of ['keydown', 'pointerdown', 'wheel'] as const) window.addEventListener(ev, onActivity, opts)
    return () => {
      off()
      for (const ev of ['keydown', 'pointerdown', 'wheel'] as const) window.removeEventListener(ev, onActivity, opts)
    }
  }

  private async call(f: () => Promise<unknown>): Promise<string> {
    try {
      await f()
      this.status = await AppLock.Status()
      return ''
    } catch (e) {
      try {
        this.status = await AppLock.Status() // a wrong password may start a wait
      } catch {
        // keep the last status
      }
      const msg = errorMessage(e)
      return msg.charAt(0).toUpperCase() + msg.slice(1)
    }
  }

  /** Each returns '' on success, else the reason. */
  unlock = (password: string) => this.call(() => AppLock.Unlock(password))
  /** Asks the computer's own login (polkit, Touch ID, Windows Hello); '' also when the dialog was cancelled. */
  unlockWithSystem = () => this.call(() => AppLock.UnlockWithSystem())
  enable = (password: string, opts: Options) => this.call(() => AppLock.Enable(password, opts))
  setOptions = (password: string, opts: Options) => this.call(() => AppLock.SetOptions(password, opts))
  changePassword = (current: string, next: string) => this.call(() => AppLock.ChangePassword(current, next))
  disable = (password: string) => this.call(() => AppLock.Disable(password))

  lock() {
    if (this.status.enabled) void AppLock.Lock()
  }
}

export const appLock = new AppLockState()
