package cloudsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// Engine syncs the local records with one vault.
//
// Rules: a remote change replaces a record that wasn't edited here since the last sync. When both sides changed it,
// the remote version is kept under the name and the local one is saved as a "(conflict)" copy, so nothing is lost.
// A record deleted on one side and edited on the other is kept.
type Engine struct {
	Client  *Client
	Session *Session
	Vault   Vault // the vault to sync, with its key
	State   *State
	Local   Local

	// Applied counts the records the last Sync changed here (so the UI knows to reload).
	Applied int
	// AllowDeletes lets this Sync delete more than half of a kind's synced records (see MassDeleteError).
	AllowDeletes bool

	cache map[string]map[int64][]byte // kind → local id → payload, filled per Sync

	cursor  int64  // where the last pull ended
	headSeq uint64 // seq of the head the last pull got (0: none)
	wrote   bool   // the last push wrote something
	// held has the items whose author may not write to the team vault (anymore). They wait until a writer signs them
	// again, and aren't changed from here meanwhile.
	held map[string]bool
	// damaged counts the held items that nobody can read, see DamagedError.
	damaged int
	// same: the item apply just took has the content this computer already had (sealed again with a new vault key).
	same bool
	// added is the local id of the record apply just made for an item that was new here, 0 if it made none.
	added int64

	// Progress, when set, is told how far the sync is.
	Progress func(Progress)
	// Sent counts the records this sync wrote to the service.
	Sent int
	// toSend and sent are about the current push.
	toSend, sent int
	// echo: the pull only brings this computer's own writes back, which is no progress to show.
	echo bool
}

// Progress is how far the sync of one vault is.
type Progress struct {
	VaultID string `json:"vaultId"` // "" for the personal vault
	Upload  bool   `json:"upload"`
	Done    int    `json:"done"`
	// Total is 0 while it isn't known yet: the service lists changes page by page.
	Total int `json:"total"`
}

func (e *Engine) progress(upload bool, done, total int) {
	if e.Progress == nil || (e.echo && !upload) {
		return
	}
	p := Progress{Upload: upload, Done: done, Total: total}
	if e.Vault.Kind != vaultPersonal {
		p.VaultID = e.Vault.ID
	}
	e.Progress(p)
}

// envelope is what gets encrypted: the kind is inside, so the server can't tell hosts from snippets.
type envelope struct {
	Kind string          `json:"k"`
	Data json.RawMessage `json:"d,omitempty"`
	// Deleted marks a sealed tombstone. Only a member with the vault key can make one, so the server can't fake a
	// deletion.
	Deleted bool `json:"x,omitempty"`
}

const maxAttempts = 5

// Limits on one pull, far above what a vault holds (the service allows 10,000 items), so a broken or hostile server
// can't keep the app busy forever.
const (
	maxPages = 1000
	maxItems = 100_000
)

// massDeleteMin is the smallest number of deletions that needs a confirmation when it's more than half of a kind.
const massDeleteMin = 3

// MassDeleteError stops a push that would delete more than half of a kind's synced records (and at least
// massDeleteMin) on every computer. That usually means data went missing here (a restored backup, a new hosts.db),
// not that the user deleted them. The user decides: delete everywhere, or bring them back.
type MassDeleteError struct {
	Kind  string
	Count int
	Total int
}

func (e *MassDeleteError) Error() string {
	return fmt.Sprintf("%d of %d synced %s records were deleted on this computer", e.Count, e.Total, e.Kind)
}

// errDamaged is an item of a team vault that isn't a readable record signed by who it says. Any writer can leave one,
// so it must not stop the vault for the others. (In the personal vault only the service could, and there sync stops.)
var errDamaged = errors.New("sync: damaged item")

// DamagedError means a team vault synced, except for this many damaged items. This computer keeps what it had of them.
type DamagedError struct{ Count int }

func (e *DamagedError) Error() string { return fmt.Sprintf("%d damaged records", e.Count) }

// wentThrough reports whether a vault's sync went through, with or without damaged items.
func wentThrough(err error) bool {
	var d *DamagedError
	return err == nil || errors.As(err, &d)
}

// readier is implemented by a Local that can't always sync every kind (settings that couldn't be read).
type readier interface{ Ready(kind string) bool }

func (e *Engine) ready(kind string) bool {
	r, ok := e.Local.(readier)
	return !ok || r.Ready(kind)
}

// Sync pulls remote changes, then pushes local ones. A push that races with another computer pulls again.
func (e *Engine) Sync(ctx context.Context) error {
	if err := e.sync(ctx); err != nil {
		return err
	}
	if e.damaged > 0 {
		return &DamagedError{e.damaged}
	}
	return nil
}

func (e *Engine) sync(ctx context.Context) error {
	e.Applied, e.Sent, e.echo = 0, 0, false
	v := e.Vault
	if v.ID == "" {
		return errors.New("sync: no vault")
	}
	if v.Kind == vaultPersonal {
		if err := e.State.pinVault(e.Session.AccountID, v.ID, v.KeyGen); err != nil {
			return err
		}
	}
	if ready, err := e.State.remoteReady(v.ID); err != nil {
		return err
	} else if !ready {
		// Synced before signed heads: pull once from the start to learn every item the server holds.
		if err := e.State.setCursor(v.ID, 0); err != nil {
			return err
		}
	}
	if err := e.nowReadOnly(); err != nil {
		return err
	}
	for range maxAttempts {
		e.cache, e.echo = map[string]map[int64][]byte{}, false
		if err := e.pull(ctx); err != nil {
			return fmt.Errorf("pull: %w", err)
		}
		if v.ReadOnly {
			return nil
		}
		e.wrote = false
		err := e.push(ctx)
		if IsCode(err, "version_conflict") {
			continue
		}
		if err != nil {
			return fmt.Errorf("push: %w", err)
		}
		if e.wrote {
			// Pull our own writes back, so the cursor and the remote table describe the vault as it is now.
			e.echo = true
			if err := e.pull(ctx); err != nil {
				return fmt.Errorf("pull: %w", err)
			}
		}
		if err := e.signHead(ctx, e.cursor); err != nil {
			return fmt.Errorf("head: %w", err)
		}
		return nil
	}
	return errors.New("sync: other computers keep changing the same records; try again")
}

// nowReadOnly notes a change of the right to write. Losing it undoes what was changed here and not sent, so this
// computer shows what the team has: records nobody else knows go away, the others are taken from the service again.
func (e *Engine) nowReadOnly() error {
	key := "readonly:" + e.Vault.ID
	was, err := e.State.metaUint(key)
	if err != nil || (was == 1) == e.Vault.ReadOnly {
		return err
	}
	if !e.Vault.ReadOnly {
		return e.State.setMetaUint(key, 0)
	}
	e.cache = map[string]map[int64][]byte{}
	for i := len(kinds) - 1; i >= 0; i-- { // tunnels before their hosts
		kind := kinds[i]
		if !e.ready(kind) {
			continue
		}
		recs, err := e.records(kind)
		if err != nil {
			return err
		}
		for id := range recs {
			if _, linked := e.links().itemOf(kind, id); !linked {
				if err := e.remove(kind, id); err != nil {
					return err
				}
			}
		}
	}
	if err := e.State.refetch(e.Vault.ID); err != nil {
		return err
	}
	return e.State.setMetaUint(key, 1)
}

func hashOf(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// stateRefs looks host links up in the sync state of one vault.
type stateRefs struct{ s vaultState }

func (r stateRefs) ItemOf(kind string, localID int64) (string, bool) {
	return r.s.itemOf(kind, localID)
}
func (r stateRefs) LocalOf(kind, itemID string) (int64, bool) { return r.s.localOf(kind, itemID) }

func (e *Engine) refs() Refs { return stateRefs{e.links()} }

// links is the sync state of this engine's vault.
func (e *Engine) links() vaultState { return e.State.vault(e.Vault.ID) }

func (e *Engine) records(kind string) (map[int64][]byte, error) {
	if m, ok := e.cache[kind]; ok {
		return m, nil
	}
	list, err := e.Local.Records(kind, e.refs())
	if err != nil {
		return nil, err
	}
	m := make(map[int64][]byte, len(list))
	for _, r := range list {
		m[r.LocalID] = r.Data
	}
	e.cache[kind] = m
	return m, nil
}

func (e *Engine) put(kind string, id int64, data []byte) (Record, error) {
	rec, err := e.Local.Put(kind, id, data, e.refs())
	if errors.Is(err, hosts.ErrNotFound) && id != 0 {
		rec, err = e.Local.Put(kind, 0, data, e.refs()) // deleted here meanwhile: bring it back
	}
	if err != nil {
		return rec, err
	}
	if m, ok := e.cache[kind]; ok {
		m[rec.LocalID] = rec.Data
	}
	e.Applied++
	return rec, nil
}

func (e *Engine) remove(kind string, id int64) error {
	if err := e.Local.Remove(kind, id); err != nil {
		return err
	}
	if m, ok := e.cache[kind]; ok {
		delete(m, id)
	}
	e.Applied++
	return nil
}

// pull fetches every change since the cursor, then applies them in kind order (hosts before the tunnels and layouts
// that point to them), whatever order the server wrote them in. Items that can't be stored here yet are kept in the
// pending list and tried again on every sync.
func (e *Engine) pull(ctx context.Context) error {
	v := e.Vault
	cursor, err := e.State.cursor(v.ID)
	if err != nil {
		return err
	}
	pending, err := e.links().pendingItems()
	if err != nil {
		return err
	}
	byID := make(map[string]RemoteItem, len(pending))
	for _, it := range pending {
		if it.KeyGen == v.KeyGen { // one sealed with an older vault key has a newer version on the server
			byID[it.ID] = it
		}
	}
	next := cursor
	head := ""
	for pages := 0; ; pages++ {
		if pages == maxPages || len(byID) > maxItems {
			return fmt.Errorf("%w: too many changes", ErrServerData)
		}
		page, err := e.Client.changes(ctx, v.ID, next)
		if err != nil {
			return err
		}
		head = page.Head
		for _, it := range page.Items {
			if old, ok := byID[it.ID]; !ok || it.Version >= old.Version {
				byID[it.ID] = it
			}
		}
		if len(page.Items) > 0 {
			e.progress(false, len(byID), 0)
		}
		if page.More && page.Cursor <= next {
			return fmt.Errorf("%w: the change list doesn't move on", ErrServerData)
		}
		if page.Cursor > next {
			next = page.Cursor
		}
		if !page.More {
			break
		}
	}
	type change struct {
		it     RemoteItem
		env    envelope
		author string
		order  int
	}
	all := make([]change, 0, len(byID))
	e.held, e.damaged = map[string]bool{}, 0
	served := make([]e2e.HeadEntry, 0, len(byID))
	var hold []RemoteItem
	for _, it := range byID {
		c := change{it: it}
		c.env, c.author, err = e.open(it)
		notWriter := errors.Is(err, e2e.ErrNotWriter)
		damaged := errors.Is(err, errDamaged)
		if err != nil && !notWriter && !damaged {
			return fmt.Errorf("item %s: %w: %w", it.ID, ErrServerData, err)
		}
		raw, _ := b64.DecodeString(it.Data) // decoded fine in open
		served = append(served, entryOf(it.ID, it.Version, it.KeyGen, raw))
		if notWriter || damaged {
			// Left by someone who was removed, or by someone this computer's log doesn't know yet, or a forgery.
			if v, ok := e.links().versionOf(it.ID); !ok || v < it.Version {
				e.held[it.ID] = true
				if damaged {
					e.damaged++
				}
				hold = append(hold, it)
			}
			continue
		}
		c.order = kindOrder(c.env.Kind)
		if c.env.Deleted {
			c.order = len(kinds) + 1 // deletions last
		}
		all = append(all, c)
	}
	err = e.State.together(func(tx execer) error {
		for _, r := range served {
			if err := putRemote(tx, v.ID, r); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, it := range hold {
		if err := e.links().setPending(it); err != nil {
			return err
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].order != all[j].order {
			return all[i].order < all[j].order
		}
		return all[i].it.Seq < all[j].it.Seq
	})
	for i, c := range all {
		var err error
		if e.isActivity(c.it, c.env) {
			e.same, e.added = true, 0 // no record here
			err = e.takeActivity(c.it, c.env, c.author)
		} else {
			err = e.apply(c.it, c.env)
		}
		e.progress(false, i+1, len(all))
		if err == nil && !c.env.Deleted && c.author != "" && !e.same {
			err = e.noteAuthor(c.it, c.author)
		}
		if err == nil && e.added != 0 && c.author != "" && c.author != e.Session.AccountID {
			if l, ok := e.Local.(interface {
				Arrived(kind string, id int64) error
			}); ok {
				err = l.Arrived(c.env.Kind, e.added)
			}
		}
		switch {
		case errors.Is(err, ErrSkip):
			// In a team, what is here of it can't be sent either: the newer version would refuse it on every sync.
			e.held[c.it.ID] = e.Vault.Team != nil
			err = e.links().setPending(c.it)
		case errors.Is(err, errDamaged):
			e.held[c.it.ID] = true
			e.damaged++
			err = e.links().setPending(c.it)
		case err == nil:
			err = e.links().dropPending(c.it.ID)
		}
		if err != nil {
			return fmt.Errorf("item %s: %w", c.it.ID, err)
		}
	}
	if next > cursor {
		if err := e.State.setCursor(v.ID, next); err != nil {
			return err
		}
	}
	if cursor == 0 {
		if err := e.State.setRemoteReady(v.ID); err != nil {
			return err
		}
	}
	e.cursor = next
	return e.checkHead(head, next)
}

// noteAuthor tells the local store who signed the version of an item it has now.
func (e *Engine) noteAuthor(it RemoteItem, author string) error {
	l, ok := e.Local.(interface {
		Author(kind string, id int64, account string) error
	})
	if !ok {
		return nil
	}
	m, known, err := e.links().byItem(it.ID)
	if err != nil || !known || m.Version != it.Version {
		return err
	}
	return l.Author(m.Kind, m.LocalID, author)
}

// kindOrder is the position of kind in kinds; unknown kinds (from a newer TuxShell) go after the known ones.
func kindOrder(kind string) int {
	for i, k := range kinds {
		if k == kind {
			return i
		}
	}
	return len(kinds)
}

// apply brings one remote change here. env is the opened item; env.Deleted for a (sealed) deletion. ErrSkip means
// it can't be stored here yet (kept pending).
func (e *Engine) apply(it RemoteItem, env envelope) error {
	e.same, e.added = false, 0
	m, known, err := e.links().byItem(it.ID)
	if err != nil {
		return err
	}
	if known && m.Version >= it.Version {
		return nil // our own write coming back, or already applied
	}
	var cur []byte
	var exists bool
	if known {
		recs, err := e.records(m.Kind)
		if err != nil {
			return err
		}
		cur, exists = recs[m.LocalID]
	}
	// cur nil: the record exists here but can't be compared yet (its host has no item); it counts as unchanged.
	editedHere := !e.Vault.ReadOnly && exists && cur != nil && hashOf(cur) != m.Hash

	if env.Deleted {
		if known && m.Kind != env.Kind && e.Vault.Team == nil { // in a team: a damaged item was cleaned up by someone who never had it
			return fmt.Errorf("%w: a deletion changed kind", ErrServerData)
		}
		if known && !e.ready(m.Kind) {
			return ErrSkip
		}
		if known && exists && !editedHere {
			if err := e.remove(m.Kind, m.LocalID); err != nil {
				return err
			}
		}
		// Edited here: forget the link, and the record is pushed as a new item.
		return e.links().remove(it.ID)
	}

	if known && m.Kind != env.Kind {
		if e.Vault.Team != nil {
			return fmt.Errorf("%w: it changed kind", errDamaged)
		}
		return errors.New("item changed kind")
	}
	if known && m.Version > 0 && hashOf(env.Data) == m.Hash && (!e.Vault.ReadOnly || (exists && cur != nil && hashOf(cur) == m.Hash)) {
		// Nothing new in it. What was changed or deleted here meanwhile stays, and is pushed on top.
		e.same = true
		m.Version = it.Version
		return e.links().put(m)
	}
	if !knownKind(env.Kind) || !e.ready(env.Kind) {
		return ErrSkip // from a newer TuxShell (kept for when this one is updated), or can't be stored right now
	}
	if singleton(env.Kind) {
		return e.applySingleton(it, env)
	}
	if !known {
		// A record here that is exactly the same and not linked yet (first sync on a computer that already has
		// these hosts, or after signing in again) gets linked instead of copied.
		if id, ok, err := e.unlinkedTwin(env.Kind, env.Data); err != nil {
			return err
		} else if ok {
			return e.links().put(mapping{ItemID: it.ID, Kind: env.Kind, LocalID: id, Version: it.Version, Hash: hashOf(env.Data), Data: e.base(env.Data)})
		}
	}
	localID := int64(0)
	if known && exists {
		localID = m.LocalID
	}
	rec, err := e.put(env.Kind, localID, env.Data)
	if err != nil { // ErrSkip: can't be stored here yet (its host isn't on this computer)
		return err
	}
	if !known {
		e.added = rec.LocalID
	}
	if editedHere {
		if _, err := e.put(env.Kind, 0, conflictCopy(cur)); err != nil && !errors.Is(err, ErrSkip) {
			return err
		}
	}
	return e.links().put(mapping{ItemID: it.ID, Kind: env.Kind, LocalID: rec.LocalID, Version: it.Version, Hash: hashOf(rec.Data), Data: e.base(rec.Data)})
}

// applySingleton stores the one record of a singleton kind (local id 1). The remote version wins; when two
// computers made the record before seeing each other's, the item seen last becomes the linked one.
func (e *Engine) applySingleton(it RemoteItem, env envelope) error {
	rec, err := e.put(env.Kind, 1, env.Data)
	if err != nil {
		return err
	}
	maps, err := e.links().all(env.Kind)
	if err != nil {
		return err
	}
	for _, m := range maps {
		if m.ItemID != it.ID {
			if err := e.links().remove(m.ItemID); err != nil {
				return err
			}
		}
	}
	return e.links().put(mapping{ItemID: it.ID, Kind: env.Kind, LocalID: rec.LocalID, Version: it.Version, Hash: hashOf(rec.Data), Data: e.base(rec.Data)})
}

// unlinkedTwin finds a local record with exactly this payload that no remote item is linked to.
func (e *Engine) unlinkedTwin(kind string, data []byte) (int64, bool, error) {
	recs, err := e.records(kind)
	if err != nil {
		return 0, false, err
	}
	want := hashOf(data)
	var candidates []int64
	for id, d := range recs {
		if hashOf(d) == want {
			candidates = append(candidates, id)
		}
	}
	if len(candidates) == 0 {
		return 0, false, nil
	}
	maps, err := e.links().all(kind)
	if err != nil {
		return 0, false, err
	}
	linked := make(map[int64]bool, len(maps))
	for _, m := range maps {
		linked[m.LocalID] = true
	}
	for _, id := range candidates {
		if !linked[id] {
			return id, true, nil
		}
	}
	return 0, false, nil
}

// base is what a link keeps of a record as synced: all of it in a team vault, nothing in the personal one.
func (e *Engine) base(data []byte) []byte {
	if e.Vault.Team == nil {
		return nil
	}
	return data
}

func knownKind(k string) bool {
	for _, x := range kinds {
		if x == k {
			return true
		}
	}
	return false
}

// conflictCopy renames a record's payload to "<name> (conflict)".
func conflictCopy(data []byte) []byte {
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return data
	}
	if name, ok := m["name"].(string); ok {
		m["name"] = name + " (conflict)"
	}
	out, err := json.Marshal(m)
	if err != nil {
		return data
	}
	return out
}

func (e *Engine) ref(itemID string, version uint64) e2e.ItemRef {
	v := e.Vault
	return e2e.ItemRef{VaultID: v.ID, ItemID: itemID, Version: version, KeyGen: v.KeyGen}
}

// open decrypts an item. In a team vault it also returns the account that signed it; errDamaged means it can't be read.
func (e *Engine) open(it RemoteItem) (envelope, string, error) {
	var env envelope
	raw, err := b64.DecodeString(it.Data)
	if err != nil {
		return env, "", err
	}
	v := e.Vault
	if v.Team != nil && it.KeyGen > v.KeyGen {
		return env, "", e2e.ErrLogBehind // the key was changed since the team was loaded
	}
	if it.KeyGen != v.KeyGen {
		return env, "", errors.New("item uses another key generation")
	}
	if v.Team == nil {
		plain, err := e2e.OpenItem(v.Key, e.ref(it.ID, it.Version), raw)
		if err != nil {
			return env, "", err
		}
		return env, "", json.Unmarshal(plain, &env)
	}
	plain, author, err := v.Team.OpenItem(v.Key, e.ref(it.ID, it.Version), raw)
	if err == nil {
		err = json.Unmarshal(plain, &env)
	}
	if err != nil && !errors.Is(err, e2e.ErrNotWriter) {
		err = fmt.Errorf("%w: %w", errDamaged, err)
	}
	return env, author, err
}

// pendingWrite is a sealed record (or tombstone) waiting to be sent, with the link to save once it's in.
type pendingWrite struct {
	m       mapping
	hash    string
	sealed  []byte
	deleted bool
	data    []byte         // see mapping.Data
	event   *activityEvent // what to note in the activity, if anything
	// For an activity item: its content, and the last queued event in it.
	activity []byte
	queued   int64
}

// send writes the records in batches (one by one on an older server) and saves each link as soon as its write is
// in. A write that loses a race gives version_conflict after the others in its batch are saved, so the next attempt
// pulls and sends only what's left.
func (e *Engine) send(ctx context.Context, writes []pendingWrite) error {
	v := e.Vault
	for len(writes) > 0 {
		if e.Client.noBatch {
			w := writes[0]
			ver, err := e.Client.putItem(ctx, v.ID, w.m.ItemID, w.m.Version, v.KeyGen, w.sealed, w.deleted)
			if err != nil {
				return err
			}
			if err := e.saved(sentWrite{w, ver}); err != nil {
				return err
			}
			writes = writes[1:]
			continue
		}
		n, size := 0, 0
		for n < len(writes) && n < batchItems && (n == 0 || size+len(writes[n].sealed)*4/3 <= batchBytes) {
			size += len(writes[n].sealed) * 4 / 3
			n++
		}
		batch := make([]itemWrite, n)
		for i, w := range writes[:n] {
			batch[i] = itemWrite{ID: w.m.ItemID, Expected: w.m.Version, Data: w.sealed, Deleted: w.deleted}
		}
		results, err := e.Client.putItems(ctx, v.ID, v.KeyGen, batch)
		if errors.Is(err, errNoBatch) {
			e.Client.noBatch = true
			continue
		}
		if err != nil {
			return err
		}
		var failed, unknown error
		var in []sentWrite
		for i, res := range results {
			switch res.Error {
			case "":
				in = append(in, sentWrite{writes[i], res.Version})
			case "vault_full":
				failed = &APIError{Status: 413, Code: res.Error}
			case "version_conflict":
				if failed == nil {
					failed = &APIError{Status: 409, Code: res.Error}
				}
			default:
				unknown = fmt.Errorf("%w: unknown write error %q", ErrServerData, res.Error)
			}
		}
		if err := errors.Join(e.saved(in...), unknown); err != nil {
			return err
		}
		if failed != nil {
			return failed
		}
		writes = writes[n:]
	}
	return nil
}

// sentWrite is a write the server took, with the version it has there.
type sentWrite struct {
	pendingWrite
	version uint64
}

// saved records writes that went in.
func (e *Engine) saved(in ...sentWrite) error {
	if len(in) == 0 {
		return nil
	}
	e.wrote = true
	records := 0
	for _, w := range in {
		if w.m.Kind != KindActivity {
			records++
		}
	}
	if records > 0 {
		e.Sent += records
		e.sent += records
		e.toSend = max(e.toSend, e.sent)
		e.progress(true, e.sent, e.toSend)
	}
	return e.State.together(func(tx execer) error {
		for _, w := range in {
			err := putRemote(tx, e.Vault.ID, entryOf(w.m.ItemID, w.version, e.Vault.KeyGen, w.sealed))
			if err == nil && w.deleted {
				err = removeLink(tx, e.Vault.ID, w.m.ItemID)
			} else if err == nil {
				w.m.Version, w.m.Hash, w.m.Data = w.version, w.hash, w.data
				err = putLink(tx, e.Vault.ID, w.m)
			}
			if err == nil && w.m.Kind == KindActivity {
				err = savedActivity(tx, e.Vault.ID, w.pendingWrite)
			}
			if err == nil && w.event != nil {
				err = queueActivity(tx, e.Vault.ID, *w.event)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (e *Engine) seal(kind, itemID string, version uint64, data []byte) ([]byte, error) {
	return e.sealEnvelope(itemID, version, envelope{Kind: kind, Data: data})
}

func (e *Engine) sealEnvelope(itemID string, version uint64, env envelope) ([]byte, error) {
	plain, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	if v := e.Vault; v.Team != nil {
		return e2e.SealTeamItem(v.Team.ID, e.Session.Identity, e.Session.AccountID, v.Key, e.ref(itemID, version), plain)
	}
	return e2e.SealItem(e.Vault.Key, e.ref(itemID, version), plain)
}

// RestoreMissing forgets the links of synced records that are gone here and starts the next pull from the beginning,
// so the next Sync brings them back instead of deleting them everywhere (the answer to a MassDeleteError).
func RestoreMissing(local Local, state *State, vaultID string) error {
	links := state.vault(vaultID)
	for _, kind := range kinds {
		if r, ok := local.(readier); ok && !r.Ready(kind) {
			continue
		}
		list, err := local.Records(kind, stateRefs{links})
		if err != nil {
			return err
		}
		present := make(map[int64]bool, len(list))
		for _, r := range list {
			present[r.LocalID] = true
		}
		if err := links.forgetMissing(kind, present); err != nil {
			return err
		}
	}
	return state.setCursor(vaultID, 0)
}

// unsent counts the records of the kinds that aren't on the service as they are here. It is for showing progress:
// records that can't be sent yet count too.
func (e *Engine) unsent(kinds []string) (int, error) {
	n := 0
	for _, kind := range kinds {
		if !e.ready(kind) {
			continue
		}
		recs, err := e.records(kind)
		if err != nil {
			return 0, err
		}
		maps, err := e.links().all(kind)
		if err != nil {
			return 0, err
		}
		linked := make(map[int64]string, len(maps))
		for _, m := range maps {
			linked[m.LocalID] = m.Hash
			if _, ok := recs[m.LocalID]; !ok {
				n++
			}
		}
		for id, data := range recs {
			if hash, ok := linked[id]; !ok || (data != nil && hash != hashOf(data)) {
				n++
			}
		}
	}
	return n, nil
}

func (e *Engine) push(ctx context.Context) error {
	e.sent, e.toSend = 0, 0
	for i, kind := range kinds {
		if !e.ready(kind) {
			continue
		}
		// Read again: the hosts just pushed may have made tunnels and layouts ready to send.
		delete(e.cache, kind)
		recs, err := e.records(kind)
		if err != nil {
			return err
		}
		maps, err := e.links().all(kind)
		if err != nil {
			return err
		}
		byLocal := make(map[int64]mapping, len(maps))
		for _, m := range maps {
			byLocal[m.LocalID] = m
		}
		gone := 0
		for _, m := range maps {
			if _, ok := recs[m.LocalID]; !ok {
				gone++
			}
		}
		if gone >= massDeleteMin && gone*2 > len(maps) && !e.AllowDeletes {
			return &MassDeleteError{Kind: kind, Count: gone, Total: len(maps)}
		}
		var writes []pendingWrite
		var learned []mapping // links from before the activity, which don't have the data yet
		for id, data := range recs {
			m, ok := byLocal[id]
			delete(byLocal, id)
			if data == nil {
				continue // not ready to send (its host has no item yet)
			}
			if ok && e.held[m.ItemID] {
				continue
			}
			h := hashOf(data)
			if ok && m.Hash == h {
				if m.Data == nil && e.Vault.Team != nil {
					m.Data = data
					learned = append(learned, m)
				}
				continue
			}
			if !ok {
				m = mapping{ItemID: newID(), Kind: kind, LocalID: id}
			}
			sealed, err := e.seal(kind, m.ItemID, m.Version+1, data)
			if err != nil {
				return err
			}
			writes = append(writes, pendingWrite{m: m, hash: h, sealed: sealed, data: e.base(data), event: e.event(m, data)})
		}
		// Linked records that are gone here were deleted here.
		for _, m := range byLocal {
			if e.held[m.ItemID] {
				continue
			}
			tomb, err := e.sealEnvelope(m.ItemID, m.Version+1, envelope{Kind: m.Kind, Deleted: true})
			if err != nil {
				return err
			}
			writes = append(writes, pendingWrite{m: m, sealed: tomb, deleted: true, event: e.event(m, nil)})
		}
		if len(learned) > 0 {
			err := e.State.together(func(tx execer) error {
				for _, m := range learned {
					if err := putLink(tx, e.Vault.ID, m); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		if len(writes) > 0 {
			later, err := e.unsent(kinds[i+1:])
			if err != nil {
				return err
			}
			e.toSend = e.sent + len(writes) + later
			e.progress(true, e.sent, e.toSend)
		}
		if err := e.send(ctx, writes); err != nil {
			return err
		}
	}
	return e.pushActivity(ctx)
}
