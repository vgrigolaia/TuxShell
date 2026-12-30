package cloudsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// Loading the member's teams. The service says which teams there are, but nothing it says counts by itself:
//   - a team is used only if one of the member's joins fits it (e2e.JoinProof, synced through the personal vault);
//   - its members, vaults and rights come from the signed log, which only ever grows on this computer;
//   - a vault key must be the one the log names;
//   - hosts are removed from this computer only when a signed record says the member lost them.

// ErrTeamMissing means the service doesn't list a team anymore, without a signed record that says why.
var ErrTeamMissing = fmt.Errorf("%w: a team is missing without a signed record", ErrServerData)

// teamInfo is a team as this computer knows it after the last look at the service.
type teamInfo struct {
	team   *e2e.Team
	emails map[string]string // by account, as the service tells them
	keys   map[string]e2e.VaultKey
	names  map[string]string // of vaults
	errs   map[string]error  // vaults that can't be opened
	err    error             // the whole team can't be used
	name   string            // for a team that couldn't be read
	offer  *teamOffer
}

type waitingTeam struct {
	id, name string
	expires  int64
}

// teamsNow is everything loadTeams found.
type teamsNow struct {
	order   []string
	byID    map[string]*teamInfo
	waiting []waitingTeam
	// unconfirmed are teams the service lists that none of the member's joins fits.
	unconfirmed []string
}

// checkedLog returns a team's log up to at least record `least`, all of it checked. New records are stored.
func (s *Service) checkedLog(ctx context.Context, c *Client, teamID string, least uint64) (*e2e.Team, error) {
	t := s.logs[teamID]
	if t == nil {
		stored, err := s.state.teamLog(teamID)
		if err != nil {
			return nil, err
		}
		if len(stored) > 0 {
			if t, err = e2e.ReplayTeam(teamID, stored); err != nil {
				return nil, fmt.Errorf("the team log on this computer: %w", err)
			}
		}
	}
	seq := func() uint64 {
		if t == nil {
			return 0
		}
		return t.Seq()
	}
	if least < seq() {
		return nil, fmt.Errorf("%w: the team log ends at %d, this computer has seen %d", ErrRollback, least, seq())
	}
	for more := seq() < least; more; {
		after := seq()
		var records []e2e.SignedRecord
		var err error
		if records, more, err = c.teamLog(ctx, teamID, after); err != nil {
			return nil, err
		}
		if len(records) == 0 {
			break
		}
		rest := records
		if t == nil {
			if t, err = e2e.ReplayTeam(teamID, records[:1]); err != nil {
				return nil, teamLogError(err)
			}
			rest = records[1:]
		}
		for _, r := range rest {
			if t, err = t.Apply(r); err != nil {
				return nil, teamLogError(err)
			}
		}
		if err := s.state.addTeamLog(teamID, after, records); err != nil {
			return nil, err
		}
		s.keepLog(t)
	}
	if seq() < least {
		return nil, fmt.Errorf("%w: the team log is incomplete", ErrServerData)
	}
	s.keepLog(t)
	return t, nil
}

func teamLogError(err error) error {
	if errors.Is(err, e2e.ErrTeamNewer) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrServerData, err)
}

func (s *Service) keepLog(t *e2e.Team) {
	if s.logs == nil {
		s.logs = map[string]*e2e.Team{}
	}
	s.logs[t.ID] = t
}

// loadTeams asks the service for the member's teams, checks them and returns the vaults to sync. Trouble with one team
// is kept with it and doesn't stop the others. Call it with syncMu held.
func (s *Service) loadTeams(ctx context.Context, c *Client, sess *Session) ([]vaultSync, error) {
	reply, err := c.teams(ctx)
	if IsCode(err, "not_found") {
		return nil, nil // a service without teams
	}
	if err != nil {
		return nil, err
	}
	joins, err := s.teamStore.Joins()
	if err != nil {
		return nil, err
	}
	proofs := map[string][]e2e.JoinProof{}
	for _, j := range joins {
		var p e2e.JoinProof
		if json.Unmarshal([]byte(j.Proof), &p) == nil && p.Team == j.TeamID {
			proofs[j.TeamID] = append(proofs[j.TeamID], p)
		}
	}
	now := &teamsNow{byID: map[string]*teamInfo{}}
	waits := map[string]bool{}
	for _, w := range reply.Waiting {
		if len(proofs[w.ID]) > 0 {
			waits[w.ID] = true
			now.waiting = append(now.waiting, waitingTeam{id: w.ID, name: w.Name, expires: w.ExpiresAt})
		}
	}
	listed := map[string]bool{}
	var out []vaultSync
	for _, r := range reply.Teams {
		if listed[r.ID] {
			continue
		}
		listed[r.ID] = true
		if len(proofs[r.ID]) == 0 {
			now.unconfirmed = append(now.unconfirmed, r.Name)
			continue
		}
		info := &teamInfo{name: r.Name}
		now.order, now.byID[r.ID] = append(now.order, r.ID), info
		vaults, err := s.openTeam(ctx, c, sess, r, proofs[r.ID], info)
		if stopsAll(err) {
			return nil, err
		}
		info.err = err
		out = append(out, vaults...)
	}
	for _, l := range reply.Left {
		if listed[l.ID] {
			continue
		}
		listed[l.ID] = true
		if err := s.leftTeam(ctx, c, sess, l.ID, l.LogLen, waits[l.ID]); stopsAll(err) {
			return nil, err
		} else if err != nil {
			now.order, now.byID[l.ID] = append(now.order, l.ID), &teamInfo{err: err, name: s.knownName(l.ID)}
		}
	}
	known, err := s.state.logTeams()
	if err != nil {
		return nil, err
	}
	for _, id := range known {
		if !listed[id] {
			now.order, now.byID[id] = append(now.order, id), &teamInfo{err: ErrTeamMissing, name: s.knownName(id)}
		}
	}
	s.mu.Lock()
	s.now = now
	s.mu.Unlock()
	return out, nil
}

// knownName is a team's name from its log on this computer.
func (s *Service) knownName(teamID string) string {
	if t := s.logs[teamID]; t != nil {
		return t.Name
	}
	if vaults, err := s.teamStore.Vaults(); err == nil {
		for _, v := range vaults {
			if v.TeamID == teamID {
				return v.TeamName
			}
		}
	}
	return "Team"
}

// openTeam checks one team and opens its vaults.
func (s *Service) openTeam(ctx context.Context, c *Client, sess *Session, r teamReply, proofs []e2e.JoinProof, info *teamInfo) ([]vaultSync, error) {
	t, err := s.checkedLog(ctx, c, r.ID, r.LogLen)
	if err != nil {
		return nil, err
	}
	info.name = t.Name
	fits := false
	for _, p := range proofs {
		fits = fits || t.CheckProof(p, sess.Identity, sess.AccountID) == nil
	}
	if !fits {
		// Also when the service lists a team the log says this member is out of.
		return nil, fmt.Errorf("%w: the team isn't the one this account joined", ErrServerData)
	}
	info.team, info.offer = t, r.Offer
	info.emails = map[string]string{}
	for _, m := range r.Members {
		if x, ok := t.Members[m.Account]; ok && x.HasEmail(m.Email) {
			info.emails[m.Account] = m.Email
		}
	}
	if err := s.state.rememberPeople(t.ID, info.emails); err != nil {
		return nil, err
	}
	wrapped := map[string]string{}
	for _, v := range r.Vaults {
		if v.KeyGen == t.Vaults[v.ID].KeyGen {
			wrapped[v.ID] = v.Wrapped
		}
	}
	info.keys, info.names, info.errs = map[string]e2e.VaultKey{}, map[string]string{}, map[string]error{}
	var out []vaultSync
	mine := map[string]bool{}
	for id, tv := range t.Vaults {
		access := t.Access(sess.AccountID, id)
		if access == e2e.AccessNone {
			continue
		}
		mine[id] = true
		if id == sess.Personal.ID {
			info.errs[id] = fmt.Errorf("%w: a team vault has the personal vault's id", ErrServerData)
			continue
		}
		raw, err := b64.DecodeString(wrapped[id])
		if err != nil || len(raw) == 0 {
			info.errs[id] = fmt.Errorf("%w: the key of a team vault is missing", ErrServerData)
			continue
		}
		key, err := t.OpenVaultKey(sess.Identity, id, raw)
		if err != nil {
			info.errs[id] = fmt.Errorf("%w: the key of a team vault: %w", ErrServerData, err)
			continue
		}
		name, err := t.OpenVaultName(id, key)
		if err != nil {
			name = "Vault"
		}
		info.keys[id], info.names[id] = key, name
		readOnly := access != e2e.AccessWrite
		changed, err := s.teamStore.SaveVault(hosts.VaultInfo{ID: id, TeamID: t.ID, TeamName: t.Name, Name: name, ReadOnly: readOnly})
		if errors.Is(err, hosts.ErrOtherTeam) {
			// Only a service working with one of the teams can do this, to mix that team's hosts into the other's.
			delete(info.keys, id)
			info.errs[id] = fmt.Errorf("%w: a vault with this id is in another team", ErrServerData)
			continue
		}
		if err != nil {
			return nil, err
		}
		s.teamsChanged = s.teamsChanged || changed
		out = append(out, vaultSync{
			Vault: Vault{ID: id, Kind: vaultTeam, KeyGen: tv.KeyGen, Key: key, ReadOnly: readOnly, Team: t},
			Local: TeamLocal{Store: s.teamStore, VaultID: id},
		})
	}
	return out, s.keepVaults(t.ID, mine)
}

// keepVaults removes the vaults of a team that the member can't read anymore, as its checked log says.
func (s *Service) keepVaults(teamID string, keep map[string]bool) error {
	vaults, err := s.teamStore.Vaults()
	if err != nil {
		return err
	}
	for _, v := range vaults {
		if v.TeamID != teamID || keep[v.ID] {
			continue
		}
		if err := s.teamStore.DeleteVault(v.ID); err != nil {
			return err
		}
		if err := s.state.dropVault(v.ID); err != nil {
			return err
		}
		s.teamsChanged = true
	}
	return nil
}

// leftTeam handles a team the service says this account isn't in anymore. Only a signed record makes it so.
func (s *Service) leftTeam(ctx context.Context, c *Client, sess *Session, teamID string, last uint64, waiting bool) error {
	stored, err := s.state.teamLog(teamID)
	if err != nil {
		return err
	}
	if len(stored) == 0 {
		return nil // never used on this computer
	}
	t, err := s.checkedLog(ctx, c, teamID, last)
	if err != nil {
		return err
	}
	if _, in := t.Members[sess.AccountID]; in && !t.Deleted {
		return ErrTeamMissing
	}
	if err := s.keepVaults(teamID, nil); err != nil {
		return err
	}
	s.mu.Lock()
	s.gone = append(s.gone, t.Name)
	s.mu.Unlock()
	if waiting {
		return nil // asked to come back: the join is still needed, and the log goes on from here
	}
	joins, err := s.teamStore.Joins()
	if err != nil {
		return err
	}
	for _, j := range joins {
		if j.TeamID == teamID {
			if err := s.teamStore.DeleteJoin(j.ID); err != nil {
				return err
			}
		}
	}
	delete(s.logs, teamID)
	return s.state.dropTeamLog(teamID)
}

// forgetMissing takes a team off this computer that the service doesn't list anymore without saying why. The join stays:
// if the service lists the team again, it comes back.
func (s *Service) forgetMissing(teamID string) error {
	s.mu.Lock()
	missing := s.now != nil && s.now.byID[teamID] != nil && errors.Is(s.now.byID[teamID].err, ErrTeamMissing)
	s.mu.Unlock()
	if !missing {
		return errors.New("this team can't be removed from this computer: the sync service still has it")
	}
	if err := s.keepVaults(teamID, nil); err != nil {
		return err
	}
	delete(s.logs, teamID)
	return s.state.dropTeamLog(teamID)
}

// forgetTeams removes everything about teams from this computer, with syncMu held (signing out, or in as another
// account). The teams' data belongs to them, and on the service nothing changes.
func (s *Service) forgetTeams() error {
	s.mu.Lock()
	s.now, s.teamStatus, s.safetyCodes, s.gone = nil, nil, nil, nil
	s.keyTried = nil
	s.mu.Unlock()
	s.logs = nil
	if s.teamStore == nil {
		return nil
	}
	return s.teamStore.DeleteAll()
}
