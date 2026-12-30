package cloudsync

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// vaultSync is a vault with the place its records live on this computer.
type vaultSync struct {
	Vault Vault
	Local Local
}

// vaultStatus is how the last sync of a team vault went. The personal vault's is in Status.
type vaultStatus struct {
	LastSync    int64 // unix milliseconds, 0 = not yet
	LastError   string
	DeleteKind  string // see Status.DeleteKind
	DeleteCount int
}

// teamVaults lists the team vaults to sync. An id that is already in the list is left out: two vaults with one id would
// share their links, and a team's items would reach the personal hosts.
func (s *Service) teamVaults(ctx context.Context, c *Client, sess *Session) ([]vaultSync, error) {
	if s.teams == nil {
		return nil, nil
	}
	list, err := s.teams(ctx, c, sess)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{sess.Personal.ID: true}
	out := list[:0:0]
	for _, v := range list {
		if v.Vault.ID == "" || v.Vault.Kind == vaultPersonal || seen[v.Vault.ID] {
			continue
		}
		seen[v.Vault.ID] = true
		out = append(out, v)
	}
	return out, nil
}

// stopsAll reports whether err is about the account or the connection, so trying the other vaults is no use.
// Everything else is one vault's trouble and doesn't stop the others.
func stopsAll(err error) bool {
	var n net.Error
	return errors.Is(err, ErrWrongLogin) || errors.Is(err, context.Canceled) || errors.As(err, &n) ||
		IsCode(err, "no_session") || IsCode(err, "email_unverified") || IsCode(err, "too_many_requests") ||
		(err != nil && strings.Contains(err.Error(), "connection refused"))
}

// syncResult is what one round over every vault did.
type syncResult struct {
	applied  int
	sent     int
	personal bool             // the personal vault synced
	err      error            // of the personal vault, or one that stopped the round
	teamsErr error            // the list of teams couldn't be read
	teams    map[string]error // by vault id: the team vaults that were tried
}

// round is one syncAll: the client and session may be renewed once on the way.
type round struct {
	s       *Service
	c       *Client
	sess    *Session
	renewed bool
	fatal   bool // signing in again failed
	res     syncResult
}

// do runs f. When the token expired it signs in again with the saved keys, once per round, and runs f again.
func (r *round) do(ctx context.Context, f func() error) error {
	err := f()
	if !IsCode(err, "no_session") || r.renewed {
		return err
	}
	r.renewed = true
	c, sess, err := r.s.ensure(ctx, true)
	if err != nil {
		r.fatal = true
		return err
	}
	r.c, r.sess = c, sess
	return f()
}

func (r *round) vault(ctx context.Context, v vaultSync) error {
	s, key := r.s, deletesKey(v.Vault)
	s.mu.Lock()
	allow := s.allowDeletes[key]
	s.mu.Unlock()
	return r.do(ctx, func() error {
		if v.Vault.Kind == vaultPersonal {
			v.Vault = r.sess.Personal
		}
		e := &Engine{Client: r.c, Session: r.sess, Vault: v.Vault, State: s.state, Local: v.Local, AllowDeletes: allow, Progress: s.progress}
		err := e.Sync(ctx)
		r.res.applied += e.Applied
		r.res.sent += e.Sent
		if wentThrough(err) && allow {
			s.mu.Lock()
			delete(s.allowDeletes, key) // a confirmation is for the deletions it was asked about
			s.mu.Unlock()
		}
		return err
	})
}

// syncAll syncs every vault, one after the other. The personal vault comes first: it says which teams are the member's.
func (s *Service) syncAll(ctx context.Context) syncResult {
	c, sess, err := s.ensure(ctx, false)
	if err != nil {
		return syncResult{err: err}
	}
	r := &round{s: s, c: c, sess: sess, res: syncResult{teams: map[string]error{}}}
	err = r.vault(ctx, vaultSync{Vault: sess.Personal, Local: s.local})
	r.res.err, r.res.personal = err, err == nil
	if r.fatal || stopsAll(err) {
		return r.res
	}
	r.teams(ctx)
	return r.res
}

func (r *round) teams(ctx context.Context) {
	var list []vaultSync
	load := func() error {
		return r.do(ctx, func() (err error) {
			list, err = r.s.teamVaults(ctx, r.c, r.sess)
			return err
		})
	}
	// stop notes an error that makes trying on useless.
	stop := func(err error) bool {
		if r.fatal || stopsAll(err) {
			r.res.err = err
			return true
		}
		return false
	}
	if err := load(); err != nil {
		if !stop(err) {
			r.res.teamsErr = err
		}
		return
	}
	reloaded := false
	for i := 0; i < len(list); i++ {
		v := list[i]
		if _, done := r.res.teams[v.Vault.ID]; done {
			continue
		}
		err := r.vault(ctx, v)
		if !reloaded && (errors.Is(err, e2e.ErrLogBehind) || IsCode(err, "no_vault") || IsCode(err, "read_only") || IsCode(err, "stale_key_gen")) {
			// The team changed since the list was read: read it again, once, and go on with what it says now.
			reloaded = true
			if err := load(); err != nil {
				if !stop(err) {
					r.res.teamsErr = err
				}
				return
			}
			i = -1
			continue
		}
		if stop(err) {
			return
		}
		r.res.teams[v.Vault.ID] = err
	}
	r.s.finishOffers(ctx, r.c, r.sess)
	if !r.s.changeStaleKeys(ctx, r.c, r.sess, r.res.teams) {
		return
	}
	// Take in the vaults as they are now.
	if err := load(); err != nil {
		stop(err)
		return
	}
	for _, v := range list {
		if err, done := r.res.teams[v.Vault.ID]; done && wentThrough(err) {
			if err = r.vault(ctx, v); stop(err) {
				return
			}
			r.res.teams[v.Vault.ID] = err
		}
	}
}

// deletesKey is a vault's key in Service.allowDeletes: "" for the personal vault, whose id isn't known before
// signing in.
func deletesKey(v Vault) string {
	if v.Kind == vaultPersonal {
		return ""
	}
	return v.ID
}

// noteTeams keeps how the team vaults did. Vaults that weren't tried keep what they had.
func (s *Service) noteTeams(teams map[string]error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, err := range teams {
		st := vaultStatus{LastSync: s.teamStatus[id].LastSync, LastError: friendly(err)}
		var md *MassDeleteError
		if errors.As(err, &md) {
			st.DeleteKind, st.DeleteCount = md.Kind, md.Count
		}
		if wentThrough(err) {
			st.LastSync = time.Now().UnixMilli()
		}
		if s.teamStatus == nil {
			s.teamStatus = map[string]vaultStatus{}
		}
		s.teamStatus[id] = st
	}
}

// allowDeletions lets the next sync of a vault ("" = personal) delete what the user confirmed.
func (s *Service) allowDeletions(vaultID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.allowDeletes == nil {
		s.allowDeletes = map[string]bool{}
	}
	s.allowDeletes[vaultID] = true
}

// restoreDeleted brings back what went missing here in a vault ("" = personal) from its synced copy.
func (s *Service) restoreDeleted(ctx context.Context, vaultID string) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	c, sess, err := s.ensure(ctx, false)
	if err != nil {
		return err
	}
	if vaultID == "" {
		return RestoreMissing(s.local, s.state, sess.Personal.ID)
	}
	list, err := s.teamVaults(ctx, c, sess)
	if err != nil {
		return err
	}
	for _, v := range list {
		if v.Vault.ID == vaultID {
			return RestoreMissing(v.Local, s.state, v.Vault.ID)
		}
	}
	return errors.New("the vault isn't available anymore")
}
