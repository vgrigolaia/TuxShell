import * as SnippetService from '../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/snippetservice'
import * as TeamHostService from '../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/teamhostservice'
import type { Snippet, TeamSnippet } from '../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/models'
import { errorMessage } from './hosts.svelte'

export type { Snippet, TeamSnippet }

export const emptySnippet = (): Snippet => ({ id: 0, name: '', command: '', group: '' })

/** Saved commands, pasted into terminals from quick connect or the Snippets page. */
class Snippets {
  /** The user's own. */
  list = $state<Snippet[]>([])
  /** Those of the team vaults. */
  team = $state<TeamSnippet[]>([])
  all = $derived<Snippet[]>([...this.list, ...this.team])
  loaded = $state(false)
  error = $state<string | null>(null)

  async load() {
    try {
      this.list = (await SnippetService.List()) ?? []
      this.team = (await TeamHostService.Snippets()) ?? []
      this.error = null
    } catch (e) {
      this.error = errorMessage(e)
    } finally {
      this.loaded = true
    }
  }

  /** Saves a snippet; throws the backend error (with cause.field) on failure. */
  async save(sn: Snippet, vaultId = ''): Promise<Snippet> {
    const { id, name, command, group } = sn
    const saved = vaultId ? await TeamHostService.SaveSnippet(vaultId, { id, name, command, group }) : await SnippetService.Save({ id, name, command, group })
    await this.load()
    return saved
  }

  async remove(id: number, vaultId = '') {
    if (vaultId) await TeamHostService.DeleteSnippet(vaultId, id)
    else await SnippetService.Delete(id)
    await this.load()
  }
}

export const snippets = new Snippets()
