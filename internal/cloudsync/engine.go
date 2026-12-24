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

// Engine syncs the local records with the personal vault.
//
// Rules: a remote change replaces a record that wasn't edited here since the last sync. When both sides changed it,
// the remote version is kept under the name and the local one is saved as a "(conflict)" copy, so nothing is lost.
// A record deleted on one side and edited on the other is kept.
type Engine struct {
	Client  *Client
	Session *Session
	State   *State
	Local   Local

	// Applied counts the records the last Sync changed here (so the UI knows to reload).
	Applied int

	cache map[string]map[int64][]byte // kind → local id → payload, filled per Sync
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

// Sync pulls remote changes, then pushes local ones. A push that races with another computer pulls again.
func (e *Engine) Sync(ctx context.Context) error {
	e.Applied = 0
	if err := e.State.pinVault(e.Session.AccountID, e.Session.Personal.ID, e.Session.Personal.KeyGen); err != nil {
		return err
	}
	for range maxAttempts {
		e.cache = map[string]map[int64][]byte{}
		if err := e.pull(ctx); err != nil {
			return fmt.Errorf("pull: %w", err)
		}
		err := e.push(ctx)
		if IsCode(err, "version_conflict") {
			continue
		}
		if err != nil {
			return fmt.Errorf("push: %w", err)
		}
		return nil
	}
	return errors.New("sync: other computers keep changing the same records; try again")
}

func hashOf(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// stateRefs looks host links up in the sync state.
type stateRefs struct{ s *State }

func (r stateRefs) ItemOf(kind string, localID int64) (string, bool) {
	return r.s.itemOf(kind, localID)
}
func (r stateRefs) LocalOf(kind, itemID string) (int64, bool) { return r.s.localOf(kind, itemID) }

func (e *Engine) refs() Refs { return stateRefs{e.State} }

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
// that point to them), whatever order the server wrote them in.
func (e *Engine) pull(ctx context.Context) error {
	v := e.Session.Personal
	cursor, err := e.State.cursor(v.ID)
	if err != nil {
		return err
	}
	type change struct {
		it    RemoteItem
		env   envelope
		order int
	}
	var all []change
	next := cursor
	for {
		page, err := e.Client.changes(ctx, v.ID, next)
		if err != nil {
			return err
		}
		for _, it := range page.Items {
			c := change{it: it}
			if c.env, err = e.open(it); err != nil {
				return fmt.Errorf("item %s: %w: %w", it.ID, ErrServerData, err)
			}
			c.order = kindOrder(c.env.Kind)
			if c.env.Deleted {
				c.order = len(kinds) + 1 // deletions last
			}
			all = append(all, c)
		}
		if page.Cursor > next {
			next = page.Cursor
		}
		if !page.More {
			break
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].order < all[j].order })
	for _, c := range all {
		if err := e.apply(c.it, c.env); err != nil {
			return fmt.Errorf("item %s: %w", c.it.ID, err)
		}
	}
	if next > cursor {
		return e.State.setCursor(v.ID, next)
	}
	return nil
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

// apply brings one remote change here. env is the opened item; env.Deleted for a (sealed) deletion.
func (e *Engine) apply(it RemoteItem, env envelope) error {
	m, known, err := e.State.byItem(it.ID)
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
	editedHere := exists && cur != nil && hashOf(cur) != m.Hash

	if env.Deleted {
		if known && m.Kind != env.Kind {
			return fmt.Errorf("%w: a deletion changed kind", ErrServerData)
		}
		if known && exists && !editedHere {
			if err := e.remove(m.Kind, m.LocalID); err != nil {
				return err
			}
		}
		// Edited here: forget the link, and the record is pushed as a new item.
		return e.State.remove(it.ID)
	}

	if known && m.Kind != env.Kind {
		return errors.New("item changed kind")
	}
	if !knownKind(env.Kind) {
		return nil // from a newer TuxShell; leave it for that version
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
			return e.State.put(mapping{ItemID: it.ID, Kind: env.Kind, LocalID: id, Version: it.Version, Hash: hashOf(env.Data)})
		}
	}
	localID := int64(0)
	if known && exists {
		localID = m.LocalID
	}
	rec, err := e.put(env.Kind, localID, env.Data)
	if errors.Is(err, ErrSkip) {
		return nil // can't be stored here (its host isn't on this computer); left out
	}
	if err != nil {
		return err
	}
	if editedHere {
		if _, err := e.put(env.Kind, 0, conflictCopy(cur)); err != nil && !errors.Is(err, ErrSkip) {
			return err
		}
	}
	return e.State.put(mapping{ItemID: it.ID, Kind: env.Kind, LocalID: rec.LocalID, Version: it.Version, Hash: hashOf(rec.Data)})
}

// applySingleton stores the one record of a singleton kind (local id 1). The remote version wins; when two
// computers made the record before seeing each other's, the item seen last becomes the linked one.
func (e *Engine) applySingleton(it RemoteItem, env envelope) error {
	rec, err := e.put(env.Kind, 1, env.Data)
	if errors.Is(err, ErrSkip) {
		return nil
	}
	if err != nil {
		return err
	}
	maps, err := e.State.all(env.Kind)
	if err != nil {
		return err
	}
	for _, m := range maps {
		if m.ItemID != it.ID {
			if err := e.State.remove(m.ItemID); err != nil {
				return err
			}
		}
	}
	return e.State.put(mapping{ItemID: it.ID, Kind: env.Kind, LocalID: rec.LocalID, Version: it.Version, Hash: hashOf(rec.Data)})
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
	maps, err := e.State.all(kind)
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
	v := e.Session.Personal
	return e2e.ItemRef{VaultID: v.ID, ItemID: itemID, Version: version, KeyGen: v.KeyGen}
}

func (e *Engine) open(it RemoteItem) (envelope, error) {
	var env envelope
	raw, err := b64.DecodeString(it.Data)
	if err != nil {
		return env, err
	}
	v := e.Session.Personal
	if it.KeyGen != v.KeyGen {
		return env, errors.New("item uses another key generation")
	}
	plain, err := e2e.OpenItem(v.Key, e2e.ItemRef{VaultID: v.ID, ItemID: it.ID, Version: it.Version, KeyGen: it.KeyGen}, raw)
	if err != nil {
		return env, err
	}
	err = json.Unmarshal(plain, &env)
	return env, err
}

func (e *Engine) seal(kind, itemID string, version uint64, data []byte) ([]byte, error) {
	return e.sealEnvelope(itemID, version, envelope{Kind: kind, Data: data})
}

func (e *Engine) sealEnvelope(itemID string, version uint64, env envelope) ([]byte, error) {
	plain, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	return e2e.SealItem(e.Session.Personal.Key, e.ref(itemID, version), plain)
}

func (e *Engine) push(ctx context.Context) error {
	v := e.Session.Personal
	for _, kind := range kinds {
		// Read again: the hosts just pushed may have made tunnels and layouts ready to send.
		delete(e.cache, kind)
		recs, err := e.records(kind)
		if err != nil {
			return err
		}
		maps, err := e.State.all(kind)
		if err != nil {
			return err
		}
		byLocal := make(map[int64]mapping, len(maps))
		for _, m := range maps {
			byLocal[m.LocalID] = m
		}
		for id, data := range recs {
			m, ok := byLocal[id]
			delete(byLocal, id)
			if data == nil {
				continue // not ready to send (its host has no item yet)
			}
			h := hashOf(data)
			if ok && m.Hash == h {
				continue
			}
			if !ok {
				m = mapping{ItemID: newID(), Kind: kind, LocalID: id}
			}
			sealed, err := e.seal(kind, m.ItemID, m.Version+1, data)
			if err != nil {
				return err
			}
			ver, err := e.Client.putItem(ctx, v.ID, m.ItemID, m.Version, v.KeyGen, sealed, false)
			if err != nil {
				return err
			}
			m.Version, m.Hash = ver, h
			if err := e.State.put(m); err != nil {
				return err
			}
		}
		// Linked records that are gone here were deleted here.
		for _, m := range byLocal {
			tomb, err := e.sealEnvelope(m.ItemID, m.Version+1, envelope{Kind: m.Kind, Deleted: true})
			if err != nil {
				return err
			}
			if _, err := e.Client.putItem(ctx, v.ID, m.ItemID, m.Version, v.KeyGen, tomb, true); err != nil {
				return err
			}
			if err := e.State.remove(m.ItemID); err != nil {
				return err
			}
		}
	}
	return nil
}
