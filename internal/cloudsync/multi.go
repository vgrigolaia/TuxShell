package cloudsync

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"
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

// vaults lists what to sync: the personal vault first, then the team vaults. An id that is already in the list is
// left out: two vaults with one id would share their links, and a team's items would reach the personal hosts.
func (s *Service) vaults(sess *Session) []vaultSync {
	list := []vaultSync{{Vault: sess.Personal, Local: s.local}}
	if s.teams == nil {
		return list
	}
	seen := map[string]bool{sess.Personal.ID: true}
	for _, v := range s.teams(sess) {
		if v.Vault.ID == "" || v.Vault.Kind == vaultPersonal || seen[v.Vault.ID] {
			continue
		}
		seen[v.Vault.ID] = true
		list = append(list, v)
	}
	return list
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
	personal bool             // the personal vault synced
	err      error            // of the personal vault, or one that stopped the round
	teams    map[string]error // by vault id: the team vaults that were tried
}

// syncAll syncs every vault, one after the other. When the token expires it signs in again with the saved keys, once.
func (s *Service) syncAll(ctx context.Context) syncResult {
	res := syncResult{teams: map[string]error{}}
	c, sess, err := s.ensure(ctx, false)
	if err != nil {
		res.err = err
		return res
	}
	renewed := false
	done := map[string]bool{}
	for {
		again := false
		for i, v := range s.vaults(sess) {
			if done[v.Vault.ID] {
				continue
			}
			s.mu.Lock()
			allow := s.allowDeletes[deletesKey(v.Vault)]
			s.mu.Unlock()
			e := &Engine{Client: c, Session: sess, Vault: v.Vault, State: s.state, Local: v.Local, AllowDeletes: allow}
			err := e.Sync(ctx)
			res.applied += e.Applied
			if IsCode(err, "no_session") && !renewed {
				renewed = true
				if c, sess, err = s.ensure(ctx, true); err != nil {
					res.err = err
					return res
				}
				again = true
				break // the new session has its own list of vaults
			}
			if err == nil && allow {
				s.mu.Lock()
				delete(s.allowDeletes, deletesKey(v.Vault)) // a confirmation is for the deletions it was asked about
				s.mu.Unlock()
			}
			if stopsAll(err) {
				res.err = err
				return res
			}
			done[v.Vault.ID] = true
			if i == 0 {
				res.err, res.personal = err, err == nil
			} else {
				res.teams[v.Vault.ID] = err
			}
		}
		if !again {
			return res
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
		if err == nil {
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
	_, sess, err := s.ensure(ctx, false)
	if err != nil {
		return err
	}
	for _, v := range s.vaults(sess) {
		if deletesKey(v.Vault) == vaultID {
			return RestoreMissing(v.Local, s.state, v.Vault.ID)
		}
	}
	return errors.New("the vault isn't available anymore")
}
