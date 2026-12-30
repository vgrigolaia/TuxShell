package cloudsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// Changing the key of a team vault after someone lost access to it (docs/teams-plan.md 3.3 in the server's repository).
// This computer seals every item again with the new key, signed by the admin, and uploads the copies beside the old
// ones. The commit swaps items, keys, head and log record in at once. Until then the old copy is the one that counts,
// so stopping anywhere is harmless and any admin's computer can start over.

// What to do with items last changed by someone who may not write anymore, in a version this computer never took in,
// and with damaged ones (these can't be kept).
// Their signature shows who wrote them, but not that it was before they lost access: with the service's help they
// could still be adding things.
const (
	leftAsk  = ""     // stop with an unseenError
	leftKeep = "keep" // sign them as they are
	leftDrop = "drop" // go back to what this computer has
)

// unseenError stops a key change until the admin decides.
type unseenError struct{ count int }

func (e *unseenError) Error() string {
	return fmt.Sprintf("%d records were last changed by someone who lost access", e.count)
}

const (
	rotateTries      = 12
	rotateBatchItems = 200
	keyRetry         = time.Hour // between tries that nobody asked for
)

// rotateWait is the pause when the service says there were too many requests.
var rotateWait = 15 * time.Second

// rotation is one key change under way. It lives only in memory.
type rotation struct {
	s       *Service
	c       *Client
	sess    *Session
	vaultID string
	left    string

	gen     uint64 // the generation being replaced
	attempt string
	next    e2e.VaultKey
	cursor  int64
	seq     int64 // the vault's seq as far as known; writes that lost a race make it larger than cursor
	entries map[string]e2e.HeadEntry
}

func (r *rotation) reset(gen uint64) (err error) {
	r.gen, r.attempt, r.cursor, r.seq, r.entries = gen, newID(), 0, 0, map[string]e2e.HeadEntry{}
	r.next, err = e2e.NewVaultKey()
	return err
}

// changeKey gives a stale vault a new key, with syncMu held. It does nothing if the vault doesn't need one (anymore).
func (s *Service) changeKey(ctx context.Context, c *Client, sess *Session, teamID, vaultID, left string) error {
	r := &rotation{s: s, c: c, sess: sess, vaultID: vaultID, left: left}
	var last error
	for range rotateTries {
		in, err := s.info(teamID)
		if err != nil {
			return err
		}
		v, ok := in.team.Vaults[vaultID]
		if !ok || !v.Stale {
			return nil // or another admin did it
		}
		if !isAdmin(in.team.Members[sess.AccountID].Role) {
			return &APIError{Status: 403, Code: "not_allowed"}
		}
		old, ok := in.keys[vaultID]
		if !ok {
			return in.errs[vaultID]
		}
		if v.KeyGen != r.gen {
			if err := r.reset(v.KeyGen); err != nil {
				return err
			}
		}
		last = r.try(ctx, in.team, old)
		var a *APIError
		switch {
		case last == nil:
			_, err := s.loadTeams(ctx, c, sess)
			return err
		case IsCode(last, "rotate_behind"):
			_ = errors.As(last, &a)
			r.seq = max(r.seq, a.Seq)
		case IsCode(last, "version_conflict"): // somebody wrote what was being dropped
		case IsCode(last, "log_moved"), IsCode(last, "changed_meanwhile"), IsCode(last, "missing_keys"), IsCode(last, "bad_keys"),
			IsCode(last, "stale_key_gen"), IsCode(last, "no_vault"), errors.Is(last, e2e.ErrLogBehind):
			if _, err := s.loadTeams(ctx, c, sess); err != nil {
				return err
			}
		default:
			return last
		}
	}
	return last
}

// try brings the copies up to date and commits them.
func (r *rotation) try(ctx context.Context, t *e2e.Team, old e2e.VaultKey) error {
	items, err := r.pull(ctx)
	if err != nil {
		return err
	}
	e := &Engine{Client: r.c, Session: r.sess, State: r.s.state, Local: TeamLocal{Store: r.s.teamStore, VaultID: r.vaultID},
		Vault: Vault{ID: r.vaultID, Kind: vaultTeam, KeyGen: r.gen, Key: old, Team: t}, cache: map[string]map[int64][]byte{}}
	var copies []rotatedItem
	var drop []pendingWrite
	unseen := 0
	for _, it := range items {
		plain, ask, err := r.open(e, it)
		if err != nil {
			return fmt.Errorf("item %s: %w", it.ID, err)
		}
		if ask {
			// Nobody is asked about activity: what this computer has of it stays.
			activity := kindOf(plain) == KindActivity
			if !activity {
				unseen++
			}
			if r.left != leftKeep || plain == nil || activity {
				w, err := revert(e, it, plain)
				if err != nil {
					return err
				}
				drop = append(drop, w)
				continue
			}
		}
		ref := e2e.ItemRef{VaultID: r.vaultID, ItemID: it.ID, Version: it.Version + 1, KeyGen: r.gen + 1}
		sealed, err := e2e.SealTeamItem(t.ID, r.sess.Identity, r.sess.AccountID, r.next, ref, plain)
		if err != nil {
			return err
		}
		r.entries[it.ID] = entryOf(it.ID, ref.Version, ref.KeyGen, sealed)
		copies = append(copies, rotatedItem{ID: it.ID, Base: it.Version, Data: b64.EncodeToString(sealed), Deleted: it.Deleted})
	}
	if unseen > 0 && r.left == leftAsk {
		return &unseenError{unseen}
	}
	if err := r.upload(ctx, copies); err != nil {
		r.cursor = 0 // it isn't known which copies arrived: next time all of them again
		return err
	}
	if len(drop) > 0 {
		// Ordinary writes with the old key; the next try takes them in like any other.
		if err := r.patiently(ctx, func() error { return e.send(ctx, drop) }); err != nil {
			r.cursor = 0
			return err
		}
		return &APIError{Status: 409, Code: "rotate_behind"}
	}
	return r.commit(ctx, t, old)
}

// pull returns the items that changed since the last try, each in its newest version.
func (r *rotation) pull(ctx context.Context) ([]RemoteItem, error) {
	byID := map[string]RemoteItem{}
	at := r.cursor
	for pages := 0; ; pages++ {
		if pages == maxPages || len(byID) > maxItems {
			return nil, fmt.Errorf("%w: too many changes", ErrServerData)
		}
		page, err := r.c.changes(ctx, r.vaultID, at)
		if err != nil {
			return nil, err
		}
		for _, it := range page.Items {
			if was, ok := byID[it.ID]; !ok || it.Version >= was.Version {
				byID[it.ID] = it
			}
		}
		if page.More && page.Cursor <= at {
			return nil, fmt.Errorf("%w: the change list doesn't move on", ErrServerData)
		}
		at = max(at, page.Cursor)
		if !page.More {
			break
		}
	}
	// An older copy than this computer has seen must not become the new one.
	seen, err := r.s.state.headSeq(r.vaultID)
	if err != nil {
		return nil, err
	}
	if uint64(at) < seen {
		return nil, fmt.Errorf("%w: changes stop at %d, the signed head said %d", ErrRollback, at, seen)
	}
	out := make([]RemoteItem, 0, len(byID))
	for _, it := range byID {
		if m, ok, err := r.s.state.vault(r.vaultID).byItem(it.ID); err != nil {
			return nil, err
		} else if ok && it.Version < m.Version {
			return nil, fmt.Errorf("%w: item %s is older than here", ErrRollback, it.ID)
		}
		out = append(out, it)
	}
	r.cursor, r.seq = at, max(r.seq, at)
	return out, nil
}

// open returns the content of an item. ask is true for one the admin has to decide about; plain is nil then if it's
// damaged, or nobody who ever could write to the vault signed it.
func (r *rotation) open(e *Engine, it RemoteItem) (plain []byte, ask bool, err error) {
	v := e.Vault
	if it.KeyGen > v.KeyGen {
		return nil, false, e2e.ErrLogBehind
	}
	raw, err := b64.DecodeString(it.Data)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %w", ErrServerData, err)
	}
	ref := e2e.ItemRef{VaultID: v.ID, ItemID: it.ID, Version: it.Version, KeyGen: it.KeyGen}
	left := false
	plain, _, err = v.Team.OpenItem(v.Key, ref, raw)
	if errors.Is(err, e2e.ErrNotWriter) {
		left = true
		plain, _, err = v.Team.OpenLeftItem(v.Key, ref, raw)
	}
	var env envelope
	if err != nil || json.Unmarshal(plain, &env) != nil {
		return nil, true, nil
	}
	m, known, err := e.links().byItem(it.ID)
	if err != nil {
		return nil, false, err
	}
	if known && !env.Deleted && m.Kind != env.Kind {
		return nil, true, nil
	}
	if !left {
		return plain, false, nil
	}
	if env.Deleted {
		return plain, known, nil // of something this computer doesn't have: nothing to lose
	}
	taken := known && m.Version == it.Version && m.Hash == hashOf(env.Data)
	return plain, !taken, nil
}

// kindOf is the kind of an opened item, "" if it can't be read.
func kindOf(plain []byte) string {
	var env envelope
	if json.Unmarshal(plain, &env) != nil {
		return ""
	}
	return env.Kind
}

// revert is the write that replaces an item with what this computer has: its own record, or nothing.
func revert(e *Engine, it RemoteItem, plain []byte) (pendingWrite, error) {
	m, known, err := e.links().byItem(it.ID)
	if err != nil {
		return pendingWrite{}, err
	}
	if data := e.links().activityData(it.ID); known && m.Kind == KindActivity && data != nil {
		m.Version = it.Version
		sealed, err := e.seal(m.Kind, it.ID, it.Version+1, data)
		return pendingWrite{m: m, hash: hashOf(data), sealed: sealed, activity: data}, err
	}
	if known {
		recs, err := e.records(m.Kind)
		if err != nil {
			return pendingWrite{}, err
		}
		if data := recs[m.LocalID]; data != nil {
			m.Version = it.Version
			sealed, err := e.seal(m.Kind, it.ID, it.Version+1, data)
			return pendingWrite{m: m, hash: hashOf(data), sealed: sealed, data: e.base(data)}, err
		}
	} else {
		m.Kind = KindHost
		var env envelope
		if json.Unmarshal(plain, &env) == nil && env.Kind != "" {
			m.Kind = env.Kind
		}
	}
	m.Version = it.Version
	sealed, err := e.sealEnvelope(it.ID, it.Version+1, envelope{Kind: m.Kind, Deleted: true})
	return pendingWrite{m: m, sealed: sealed, deleted: true}, err
}

// patiently runs f again after a pause when the service says there were too many requests.
func (r *rotation) patiently(ctx context.Context, f func() error) error {
	for wait := 0; ; wait++ {
		err := f()
		if !IsCode(err, "too_many_requests") || wait == 5 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(rotateWait):
		}
	}
}

func (r *rotation) upload(ctx context.Context, items []rotatedItem) error {
	for len(items) > 0 {
		n, size := 0, 0
		for n < len(items) && n < rotateBatchItems && (n == 0 || size+len(items[n].Data) <= batchBytes) {
			size += len(items[n].Data)
			n++
		}
		if err := r.patiently(ctx, func() error { return r.c.uploadRotation(ctx, r.vaultID, r.attempt, r.gen+1, items[:n]) }); err != nil {
			return err
		}
		items = items[n:]
	}
	return nil
}

func (r *rotation) commit(ctx context.Context, t *e2e.Team, old e2e.VaultKey) error {
	kv, err := t.RotateVaultKey(r.sess.Identity, r.sess.AccountID, time.Now().Unix(), r.vaultID, old, r.next)
	if err != nil {
		return err
	}
	entries := make([]e2e.HeadEntry, 0, len(r.entries))
	for _, x := range r.entries {
		entries = append(entries, x)
	}
	after := r.seq + int64(len(entries))
	th, sig, err := kv.Team.SignHead(r.sess.Identity, e2e.VaultHead{VaultID: r.vaultID, SignerID: r.sess.AccountID, Seq: uint64(after), Digest: e2e.HeadDigest(entries)})
	if err != nil {
		return err
	}
	head, err := encodeTeamHead(th, sig)
	if err != nil {
		return err
	}
	keys := make([]wrappedKey, 0, len(kv.Wrapped))
	for a, w := range kv.Wrapped {
		keys = append(keys, wrappedKey{Vault: r.vaultID, Account: a, Wrapped: b64.EncodeToString(w)})
	}
	var got int64
	err = r.patiently(ctx, func() (err error) {
		got, err = r.c.commitRotation(ctx, r.vaultID, r.attempt, r.seq, kv.Record, keys, head)
		return err
	})
	if err != nil {
		return err
	}
	if got != after {
		return fmt.Errorf("%w: the key change ends at %d, not %d", ErrServerData, got, after)
	}
	if err := r.s.state.addTeamLog(t.ID, t.Seq(), []e2e.SignedRecord{kv.Record}); err != nil {
		return err
	}
	r.s.keepLog(kv.Team)
	return nil
}

// staleVaults lists a team's vaults that need a new key, if this account may give them one.
func (s *Service) staleVaults(sess *Session, teamID string) []string {
	in, err := s.info(teamID)
	if err != nil || !isAdmin(in.team.Members[sess.AccountID].Role) {
		return nil
	}
	var out []string
	for id, v := range in.team.Vaults {
		if _, ok := in.keys[id]; ok && v.Stale {
			out = append(out, id)
		}
	}
	return out
}

func (s *Service) noteKeyTry(vaultID string) {
	if s.keyTried == nil {
		s.keyTried = map[string]time.Time{}
	}
	s.keyTried[vaultID] = time.Now()
}

// changeTeamKeys gives new keys to a team's vaults right after a change that took access away. A failure isn't
// reported: the change itself went in, and the page shows which vaults still need a key.
func (s *Service) changeTeamKeys(ctx context.Context, c *Client, sess *Session, teamID string) {
	for _, id := range s.staleVaults(sess, teamID) {
		s.noteKeyTry(id)
		_ = s.changeKey(ctx, c, sess, teamID, id, leftAsk)
	}
}

// changeStaleKeys does the same for every team during a sync: after someone left by themselves, or when a computer
// stopped halfway. Only vaults that just synced, and each at most once an hour. It reports whether anything was done.
func (s *Service) changeStaleKeys(ctx context.Context, c *Client, sess *Session, synced map[string]error) bool {
	s.mu.Lock()
	var ids []string
	if s.now != nil && s.teamStore != nil {
		ids = append(ids, s.now.order...)
	}
	s.mu.Unlock()
	did := false
	for _, team := range ids {
		for _, id := range s.staleVaults(sess, team) {
			if err, ok := synced[id]; !ok || !wentThrough(err) || time.Since(s.keyTried[id]) < keyRetry {
				continue
			}
			s.noteKeyTry(id)
			did = s.changeKey(ctx, c, sess, team, id, leftAsk) == nil || did
		}
	}
	return did
}
