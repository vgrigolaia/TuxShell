package cloudsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/applock"
	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

const inviteFor = 7 * 24 * time.Hour

// TeamService is bound to the frontend: the teams on the Sync & Teams page.
type TeamService struct{ s *Service }

// NewTeamService makes it for a service with UseTeams.
func NewTeamService(s *Service) *TeamService { return &TeamService{s: s} }

// TeamMemberView is a member as shown.
type TeamMemberView struct {
	Account string `json:"account"`
	Email   string `json:"email"` // "" if the service's address doesn't fit the signed one
	Role    string `json:"role"`
	Me      bool   `json:"me"`
	// Access by vault id: 1 read, 2 write. Owner and admins may write everywhere.
	Access map[string]int `json:"access"`
}

// TeamVaultView is a vault of a team as shown. Admins see all, members those they can read.
type TeamVaultView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Access      int    `json:"access"`
	NeedsNewKey bool   `json:"needsNewKey"` // someone lost access since the key was made
	LastSync    int64  `json:"lastSync"`
	LastError   string `json:"lastError"`
	DeleteKind  string `json:"deleteKind"` // see Status.DeleteKind
	DeleteCount int    `json:"deleteCount"`
}

// TeamView is a team as shown.
type TeamView struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Role    string           `json:"role"`    // of this account
	Error   string           `json:"error"`   // the team can't be used now; the rest is empty then
	Missing bool             `json:"missing"` // the service doesn't list it anymore; it can be taken off this computer
	Members []TeamMemberView `json:"members"`
	Vaults  []TeamVaultView  `json:"vaults"`
}

// WaitingTeam is a team this account asked to join.
type WaitingTeam struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	SafetyCode string `json:"safetyCode"` // only until TuxShell closes; the invite code isn't kept
	Expires    int64  `json:"expires"`    // unix seconds
}

// TeamsView is everything on the page.
type TeamsView struct {
	Ready   bool          `json:"ready"` // the service was asked since the start
	Error   string        `json:"error"`
	Teams   []TeamView    `json:"teams"`
	Waiting []WaitingTeam `json:"waiting"`
	// Unconfirmed are names of teams the service lists, but that this account didn't join as far as its computers know.
	Unconfirmed []string `json:"unconfirmed"`
	// Gone are names of teams that were deleted or that this account was taken out of, until DismissGone.
	Gone []string `json:"gone"`
}

// List returns the teams as the last sync found them.
func (x *TeamService) List() TeamsView {
	s := x.s
	s.mu.Lock()
	defer s.mu.Unlock()
	out := TeamsView{Error: s.teamsErr, Teams: []TeamView{}, Waiting: []WaitingTeam{}, Unconfirmed: []string{}, Gone: []string{}}
	if s.now == nil || s.session == nil || applock.Locked() {
		return out
	}
	out.Ready = true
	out.Gone = append(out.Gone, s.gone...)
	out.Unconfirmed = append(out.Unconfirmed, s.now.unconfirmed...)
	for _, w := range s.now.waiting {
		out.Waiting = append(out.Waiting, WaitingTeam{ID: w.id, Name: w.name, SafetyCode: s.safetyCodes[w.id], Expires: w.expires})
	}
	for _, id := range s.now.order {
		out.Teams = append(out.Teams, s.teamView(id, s.now.byID[id], s.session.AccountID))
	}
	return out
}

func isAdmin(r e2e.Role) bool { return r == e2e.RoleOwner || r == e2e.RoleAdmin }

func (s *Service) teamView(id string, in *teamInfo, me string) TeamView {
	v := TeamView{ID: id, Name: in.name, Members: []TeamMemberView{}, Vaults: []TeamVaultView{}, Error: friendly(in.err),
		Missing: errors.Is(in.err, ErrTeamMissing)}
	if in.err != nil || in.team == nil {
		return v
	}
	t := in.team
	v.Name, v.Role = t.Name, string(t.Members[me].Role)
	for a, m := range t.Members {
		mv := TeamMemberView{Account: a, Email: in.emails[a], Role: string(m.Role), Me: a == me, Access: map[string]int{}}
		for vid := range t.Vaults {
			if acc := t.Access(a, vid); acc != e2e.AccessNone && t.Access(me, vid) != e2e.AccessNone {
				mv.Access[vid] = int(acc)
			}
		}
		v.Members = append(v.Members, mv)
	}
	rank := map[string]int{string(e2e.RoleOwner): 0, string(e2e.RoleAdmin): 1, string(e2e.RoleMember): 2}
	sort.Slice(v.Members, func(i, j int) bool {
		a, b := v.Members[i], v.Members[j]
		if rank[a.Role] != rank[b.Role] {
			return rank[a.Role] < rank[b.Role]
		}
		if a.Email != b.Email {
			return a.Email < b.Email
		}
		return a.Account < b.Account
	})
	for vid, tv := range t.Vaults {
		acc := t.Access(me, vid)
		if acc == e2e.AccessNone {
			continue
		}
		st := s.teamStatus[vid]
		vv := TeamVaultView{ID: vid, Name: in.names[vid], Access: int(acc), NeedsNewKey: tv.Stale, LastSync: st.LastSync,
			LastError: st.LastError, DeleteKind: st.DeleteKind, DeleteCount: st.DeleteCount}
		if err := in.errs[vid]; err != nil {
			vv.Name, vv.LastError = "Vault", friendly(err)
		}
		v.Vaults = append(v.Vaults, vv)
	}
	sort.Slice(v.Vaults, func(i, j int) bool {
		a, b := v.Vaults[i], v.Vaults[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return v
}

// change is what one team action wants: a signed record, the team after it, and the keys of vaults it makes.
type change struct {
	record e2e.SignedRecord
	next   *e2e.Team
	newKey map[string]e2e.VaultKey
}

// info returns a team that can be used, with syncMu held.
func (s *Service) info(teamID string) (*teamInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now == nil {
		return nil, errors.New("sync first: the team isn't loaded yet")
	}
	in := s.now.byID[teamID]
	if in == nil {
		return nil, errors.New("this team isn't available anymore")
	}
	if in.err != nil {
		return nil, in.err
	}
	return in, nil
}

// apply makes, sends and stores one change of a team. If somebody else's record came first, that one is taken in and
// make runs again on the team as it is then. Everyone who gets to read a vault through the change gets its key.
func (s *Service) apply(ctx context.Context, c *Client, sess *Session, teamID string, make func(t *e2e.Team, in *teamInfo) (change, error)) error {
	for try := 0; ; try++ {
		in, err := s.info(teamID)
		if err != nil {
			return err
		}
		ch, err := make(in.team, in)
		if err != nil {
			return err
		}
		keys, err := gainedKeys(in.team, ch, in.keys)
		if err != nil {
			return err
		}
		err = c.appendLog(ctx, teamID, ch.record, keys)
		if (IsCode(err, "log_moved") || IsCode(err, "changed_meanwhile") || IsCode(err, "missing_keys") || IsCode(err, "bad_keys")) && try < 3 {
			if _, err := s.loadTeams(ctx, c, sess); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if err := s.state.addTeamLog(teamID, in.team.Seq(), []e2e.SignedRecord{ch.record}); err != nil {
			return err
		}
		s.keepLog(ch.next)
		_, err = s.loadTeams(ctx, c, sess)
		return err
	}
}

// gainedKeys wraps the vault keys for everyone who can read a vault after the change and couldn't before.
func gainedKeys(before *e2e.Team, ch change, have map[string]e2e.VaultKey) ([]wrappedKey, error) {
	var out []wrappedKey
	for vid := range ch.next.Vaults {
		for a := range ch.next.Members {
			if ch.next.Access(a, vid) == e2e.AccessNone || before.Access(a, vid) != e2e.AccessNone {
				continue
			}
			key, ok := ch.newKey[vid]
			if !ok {
				key, ok = have[vid]
			}
			if !ok {
				return nil, errors.New("this computer doesn't have the key of one of the team's vaults")
			}
			w, err := ch.next.WrapFor(a, vid, key)
			if err != nil {
				return nil, err
			}
			out = append(out, wrappedKey{Vault: vid, Account: a, Wrapped: b64.EncodeToString(w)})
		}
	}
	return out, nil
}

// act runs one action of the page: guarded by the app lock, not during a sync, followed by a sync.
func (x *TeamService) act(ctx context.Context, f func(c *Client, sess *Session) error) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	if x.s.teamStore == nil {
		return errors.New("teams aren't available")
	}
	if err := x.s.withSession(ctx, f); err != nil {
		return err
	}
	x.s.background(ctx)
	return nil
}

func (x *TeamService) record(ctx context.Context, teamID string, r func(t *e2e.Team) (e2e.TeamRecord, error)) error {
	return x.act(ctx, func(c *Client, sess *Session) error {
		return x.s.apply(ctx, c, sess, teamID, func(t *e2e.Team, _ *teamInfo) (change, error) {
			rec, err := r(t)
			if err != nil {
				return change{}, err
			}
			signed, next, err := t.Sign(sess.Identity, sess.AccountID, time.Now().Unix(), rec)
			return change{record: signed, next: next}, err
		})
	})
}

func teamName(name, what string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("type a name for the " + what)
	}
	return name, nil
}

// Create makes a team owned by this account, with a first vault.
func (x *TeamService) Create(ctx context.Context, name, vault, email string) error {
	name, err := teamName(name, "team")
	if err != nil {
		return err
	}
	if vault, err = teamName(vault, "vault"); err != nil {
		return err
	}
	s := x.s
	return x.act(ctx, func(c *Client, sess *Session) error {
		if email == "" {
			email = sess.Email
		}
		rec, t, err := e2e.NewTeam(sess.Identity, sess.AccountID, email, name, time.Now().Unix())
		if err != nil {
			return err
		}
		proof, err := json.Marshal(e2e.FounderProof(sess.Identity, t.ID))
		if err != nil {
			return err
		}
		// Before the service knows the team: without the proof none of this account's computers would accept it.
		join, err := s.teamStore.SaveJoin(0, t.ID, string(proof))
		if err != nil {
			return err
		}
		if err := c.createTeam(ctx, rec); err != nil {
			var a *APIError
			if errors.As(err, &a) { // refused. After a lost connection it may exist, so the proof stays then
				_ = s.teamStore.DeleteJoin(join)
			}
			return err
		}
		if err := s.state.addTeamLog(t.ID, 0, []e2e.SignedRecord{rec}); err != nil {
			return err
		}
		s.keepLog(t)
		if _, err := s.loadTeams(ctx, c, sess); err != nil {
			return err
		}
		return s.createVault(ctx, c, sess, t.ID, vault)
	})
}

func (s *Service) createVault(ctx context.Context, c *Client, sess *Session, teamID, name string) error {
	return s.apply(ctx, c, sess, teamID, func(t *e2e.Team, _ *teamInfo) (change, error) {
		id := newID()
		k, err := t.CreateVault(sess.Identity, sess.AccountID, time.Now().Unix(), id, name)
		return change{record: k.Record, next: k.Team, newKey: map[string]e2e.VaultKey{id: k.Key}}, err
	})
}

// Rename renames a team.
func (x *TeamService) Rename(ctx context.Context, teamID, name string) error {
	name, err := teamName(name, "team")
	if err != nil {
		return err
	}
	return x.record(ctx, teamID, func(*e2e.Team) (e2e.TeamRecord, error) {
		return e2e.TeamRecord{Type: e2e.TeamRename, Name: name}, nil
	})
}

// CreateVault adds a vault. Owner and admins can use it at once; members get access with SetAccess.
func (x *TeamService) CreateVault(ctx context.Context, teamID, name string) error {
	name, err := teamName(name, "vault")
	if err != nil {
		return err
	}
	return x.act(ctx, func(c *Client, sess *Session) error { return x.s.createVault(ctx, c, sess, teamID, name) })
}

// RenameVault renames a vault. Its name is encrypted for the service.
func (x *TeamService) RenameVault(ctx context.Context, teamID, vaultID, name string) error {
	name, err := teamName(name, "vault")
	if err != nil {
		return err
	}
	return x.act(ctx, func(c *Client, sess *Session) error {
		return x.s.apply(ctx, c, sess, teamID, func(t *e2e.Team, in *teamInfo) (change, error) {
			r, next, err := t.RenameVault(sess.Identity, sess.AccountID, time.Now().Unix(), vaultID, in.keys[vaultID], name)
			return change{record: r, next: next}, err
		})
	})
}

// DeleteVault deletes a vault with everything in it, for the whole team.
func (x *TeamService) DeleteVault(ctx context.Context, teamID, vaultID string) error {
	return x.record(ctx, teamID, func(*e2e.Team) (e2e.TeamRecord, error) {
		return e2e.TeamRecord{Type: e2e.TeamDeleteVault, Vault: vaultID}, nil
	})
}

// accessList turns the page's choice into a record's list, without vaults that are gone.
func accessList(t *e2e.Team, access map[string]int, none bool) []e2e.VaultAccess {
	var out []e2e.VaultAccess
	for id, a := range access {
		if _, ok := t.Vaults[id]; ok && (a != 0 || none) {
			out = append(out, e2e.VaultAccess{Vault: id, Access: e2e.Access(a)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Vault < out[j].Vault })
	return out
}

// SetRole makes a member an admin or an admin a member, then with this access by vault.
func (x *TeamService) SetRole(ctx context.Context, teamID, account, role string, access map[string]int) error {
	return x.cut(ctx, teamID, func(t *e2e.Team) (e2e.TeamRecord, error) {
		r := e2e.TeamRecord{Type: e2e.TeamSetRole, Account: account, Role: e2e.Role(role)}
		if r.Role == e2e.RoleMember {
			r.Access = accessList(t, access, false)
		}
		return r, nil
	})
}

// SetAccess changes what a member may do in vaults: 0 nothing, 1 read, 2 write. Vaults left out stay as they are.
func (x *TeamService) SetAccess(ctx context.Context, teamID, account string, access map[string]int) error {
	return x.cut(ctx, teamID, func(t *e2e.Team) (e2e.TeamRecord, error) {
		return e2e.TeamRecord{Type: e2e.TeamSetAccess, Account: account, Access: accessList(t, access, true)}, nil
	})
}

// cut is record for a change that may take access away: afterwards the vaults it concerns get a new key. The change
// counts at once; if the new key fails, the vault says so and the next syncs try again.
func (x *TeamService) cut(ctx context.Context, teamID string, r func(t *e2e.Team) (e2e.TeamRecord, error)) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	// Take in what they wrote until now, while they may still write. Later it can't be told from a forgery.
	_ = x.s.run(ctx)
	return x.act(ctx, func(c *Client, sess *Session) error {
		err := x.s.apply(ctx, c, sess, teamID, func(t *e2e.Team, _ *teamInfo) (change, error) {
			rec, err := r(t)
			if err != nil {
				return change{}, err
			}
			signed, next, err := t.Sign(sess.Identity, sess.AccountID, time.Now().Unix(), rec)
			return change{record: signed, next: next}, err
		})
		if err == nil {
			x.s.changeTeamKeys(ctx, c, sess, teamID)
		}
		return err
	})
}

var errNotInTeam = errors.New("this person isn't in the team anymore")

// Remove takes someone out of the team. The service stops serving them at once; their app removes the team's hosts at
// its next sync. What they already saw they may have kept.
func (x *TeamService) Remove(ctx context.Context, teamID, account string) error {
	return x.cut(ctx, teamID, func(t *e2e.Team) (e2e.TeamRecord, error) {
		if _, ok := t.Members[account]; !ok {
			return e2e.TeamRecord{}, errNotInTeam
		}
		return e2e.TeamRecord{Type: e2e.TeamRemove, Account: account}, nil
	})
}

// Leave takes this account out of a team, and the team's hosts off its computers. The owner can't leave.
func (x *TeamService) Leave(ctx context.Context, teamID string) error {
	return x.end(ctx, teamID, e2e.TeamRecord{Type: e2e.TeamLeave})
}

// end is record for a change after which this account isn't in the team. The user knows, so it isn't told as news.
func (x *TeamService) end(ctx context.Context, teamID string, r e2e.TeamRecord) error {
	x.s.mu.Lock()
	n := len(x.s.gone)
	x.s.mu.Unlock()
	err := x.record(ctx, teamID, func(*e2e.Team) (e2e.TeamRecord, error) { return r, nil })
	if err == nil {
		x.s.mu.Lock()
		x.s.gone = x.s.gone[:min(n, len(x.s.gone))]
		x.s.mu.Unlock()
	}
	return err
}

// DismissGone clears TeamsView.Gone.
func (x *TeamService) DismissGone() {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()
	x.s.gone = nil
}

// Transfer makes an admin the owner. The owner until now stays as an admin.
func (x *TeamService) Transfer(ctx context.Context, teamID, account string) error {
	return x.record(ctx, teamID, func(t *e2e.Team) (e2e.TeamRecord, error) {
		if t.Members[account].Role != e2e.RoleAdmin {
			return e2e.TeamRecord{}, errors.New("make this person an admin first")
		}
		return e2e.TeamRecord{Type: e2e.TeamTransfer, Account: account}, nil
	})
}

// DeleteTeam deletes the team with its vaults, for everyone.
func (x *TeamService) DeleteTeam(ctx context.Context, teamID string) error {
	return x.end(ctx, teamID, e2e.TeamRecord{Type: e2e.TeamDelete})
}

// ChangeKey gives a vault a new key after someone lost access. If it returns a number, nothing was changed yet: so many
// records were last changed by people without access now, and this computer hadn't seen them while they still had it.
// Then the admin decides: left is "keep", or "drop" to go back to what this computer knows.
func (x *TeamService) ChangeKey(ctx context.Context, teamID, vaultID, left string) (int, error) {
	if left != leftAsk && left != leftKeep && left != leftDrop {
		return 0, errors.New("unknown choice")
	}
	n := 0
	err := x.act(ctx, func(c *Client, sess *Session) error {
		err := x.s.changeKey(ctx, c, sess, teamID, vaultID, left)
		var u *unseenError
		if errors.As(err, &u) {
			n = u.count
			return nil
		}
		return err
	})
	return n, err
}

// Forget takes a team off this computer that the service doesn't list anymore (TeamView.Missing).
func (x *TeamService) Forget(ctx context.Context, teamID string) error {
	return x.act(ctx, func(*Client, *Session) error { return x.s.forgetMissing(teamID) })
}

// TeamInvite is an open invite as admins see it.
type TeamInvite struct {
	ID        string         `json:"id"`
	Email     string         `json:"email"`
	InvitedBy string         `json:"invitedBy"` // email
	Mine      bool           `json:"mine"`      // only its inviter can approve
	Role      string         `json:"role"`      // only for mine
	Access    map[string]int `json:"access"`
	Expires   int64          `json:"expires"` // unix seconds
	// Asked: the person used the code and waits for the approval. SafetyCode is what both can compare.
	Asked      bool   `json:"asked"`
	SafetyCode string `json:"safetyCode"`
	Problem    string `json:"problem"` // why it can't be approved
}

// Invite makes an invite and returns its code, to be sent to the person over a channel the admin trusts. The service
// never gets the code, and it isn't shown again.
func (x *TeamService) Invite(ctx context.Context, teamID, email, role string, access map[string]int) (string, error) {
	email = normEmail(email)
	if at := strings.LastIndex(email, "@"); at < 1 || at == len(email)-1 || strings.ContainsAny(email, " \t\n") {
		return "", errors.New("enter a valid email address")
	}
	var code string
	err := x.act(ctx, func(c *Client, sess *Session) error {
		in, err := x.s.info(teamID)
		if err != nil {
			return err
		}
		for _, m := range in.team.Members {
			if m.HasEmail(email) {
				return errors.New("this person is already in the team")
			}
		}
		var list []e2e.VaultAccess
		if e2e.Role(role) == e2e.RoleMember {
			list = accessList(in.team, access, false)
		}
		inv, err := in.team.NewInvite(sess.Identity, sess.AccountID, email, e2e.Role(role), list, time.Now().Add(inviteFor).Unix())
		if err != nil {
			return err
		}
		sealed, err := e2e.SealInvite(sess.Identity, inv)
		if err != nil {
			return err
		}
		if err := c.createInvite(ctx, teamID, inviteID(inv.Code), email, sealed, inv.Expires); err != nil {
			return err
		}
		code = inv.Code.String()
		return nil
	})
	return code, err
}

// inviteID is how the service names an invite: a hash of the id made from the code, so it can't join with it.
func inviteID(c e2e.InviteCode) string {
	h := sha256.Sum256(c.ID())
	return hex.EncodeToString(h[:])
}

// openInvite opens one of this admin's own invites and the request to join in it, if there is one.
func openInvite(sess *Session, teamID string, r inviteReply) (inv e2e.Invite, req *e2e.JoinRequest, err error) {
	sealed, err := b64.DecodeString(r.Sealed)
	if err != nil {
		return inv, nil, e2e.ErrInvite
	}
	if inv, err = e2e.OpenInvite(sess.Identity, teamID, sealed); err != nil || inviteID(inv.Code) != r.ID {
		return inv, nil, e2e.ErrInvite
	}
	if r.Request == nil {
		return inv, nil, nil
	}
	req = &e2e.JoinRequest{Account: r.Request.Account, Email: r.Request.Email}
	for _, f := range []struct {
		to   *[]byte
		from string
	}{{&req.EncKey, r.Request.EncKey}, {&req.SigKey, r.Request.SigKey}, {&req.MAC, r.Request.MAC}} {
		if *f.to, err = b64.DecodeString(f.from); err != nil {
			return inv, nil, e2e.ErrInvite
		}
	}
	return inv, req, inv.Check(*req, time.Now().Unix())
}

// Invites lists a team's open invites, for admins.
func (x *TeamService) Invites(ctx context.Context, teamID string) ([]TeamInvite, error) {
	if err := applock.Guard(); err != nil {
		return nil, err
	}
	out := []TeamInvite{}
	err := x.s.withSession(ctx, func(c *Client, sess *Session) error {
		out = out[:0]
		in, err := x.s.info(teamID)
		if err != nil {
			return err
		}
		if !isAdmin(in.team.Members[sess.AccountID].Role) {
			return nil
		}
		list, err := c.invites(ctx, teamID)
		if err != nil {
			return err
		}
		for _, r := range list {
			v := TeamInvite{ID: r.ID, Email: r.Email, InvitedBy: in.emails[r.Inviter], Mine: r.Inviter == sess.AccountID,
				Expires: r.ExpiresAt, Asked: r.Request != nil, Access: map[string]int{}}
			if v.Mine {
				inv, req, err := openInvite(sess, teamID, r)
				v.Problem = friendly(err)
				if inv.Email != "" { // what the admin signed, not what the service says
					v.Email, v.Role, v.Expires = inv.Email, string(inv.Role), inv.Expires
					for _, a := range inv.Access {
						v.Access[a.Vault] = int(a.Access)
					}
				}
				if err == nil && req != nil {
					v.SafetyCode = inv.Code.SafetyCode(*req)
				}
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

// Approve signs the person into the team. safetyCode is the one the admin was shown: if the request changed since,
// nothing is signed.
func (x *TeamService) Approve(ctx context.Context, teamID, id, safetyCode string) error {
	return x.act(ctx, func(c *Client, sess *Session) error {
		list, err := c.invites(ctx, teamID)
		if err != nil {
			return err
		}
		for _, r := range list {
			if r.ID != id {
				continue
			}
			inv, req, err := openInvite(sess, teamID, r)
			if err != nil {
				return err
			}
			if req == nil || inv.Code.SafetyCode(*req) != safetyCode {
				return errors.New("the request to join changed; look at it again before approving")
			}
			return x.s.apply(ctx, c, sess, teamID, func(t *e2e.Team, _ *teamInfo) (change, error) {
				use := inv
				use.Access = nil
				for _, a := range inv.Access { // a vault may have been deleted since
					if _, ok := t.Vaults[a.Vault]; ok {
						use.Access = append(use.Access, a)
					}
				}
				rec, next, err := t.Approve(sess.Identity, sess.AccountID, time.Now().Unix(), use, *req)
				return change{record: rec, next: next}, err
			})
		}
		return &APIError{Status: 404, Code: "no_invite"}
	})
}

// CancelInvite deletes an open invite.
func (x *TeamService) CancelInvite(ctx context.Context, teamID, id string) error {
	return x.act(ctx, func(c *Client, _ *Session) error { return c.deleteInvite(ctx, teamID, id) })
}

// Join asks to join a team with the code an admin sent.
func (x *TeamService) Join(ctx context.Context, code string) (WaitingTeam, error) {
	ic, err := e2e.ParseInviteCode(code)
	if err != nil {
		return WaitingTeam{}, err
	}
	s := x.s
	var out WaitingTeam
	err = x.act(ctx, func(c *Client, sess *Session) error {
		proof, err := json.Marshal(ic.Proof())
		if err != nil {
			return err
		}
		more, err := c.emails(ctx)
		if err != nil {
			return err
		}
		had, err := s.teamStore.Joins()
		if err != nil {
			return err
		}
		id, err := s.teamStore.SaveJoin(0, ic.TeamID(), string(proof))
		if err != nil {
			return err
		}
		// The code doesn't tell which address it is for. The safety code is the same for all of them.
		var reqs []e2e.JoinRequest
		for _, email := range append([]string{sess.Email}, more.Emails...) {
			reqs = append(reqs, ic.Join(sess.Identity, sess.AccountID, email))
		}
		name, err := c.joinTeam(ctx, ic, reqs)
		if err != nil {
			var a *APIError
			known := false
			for _, j := range had {
				known = known || j.ID == id
			}
			if errors.As(err, &a) && !known {
				_ = s.teamStore.DeleteJoin(id)
			}
			return err
		}
		out = WaitingTeam{ID: ic.TeamID(), Name: name, SafetyCode: ic.SafetyCode(reqs[0])}
		s.mu.Lock()
		if s.safetyCodes == nil {
			s.safetyCodes = map[string]string{}
		}
		s.safetyCodes[out.ID] = out.SafetyCode
		s.mu.Unlock()
		return nil
	})
	return out, err
}

// ConfirmDeletions and RestoreDeleted answer a stopped sync of a team vault, like the Service's for the personal one.
func (x *TeamService) ConfirmDeletions(ctx context.Context, vaultID string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	if vaultID == "" {
		return errors.New("no vault")
	}
	x.s.allowDeletions(vaultID)
	return x.s.SyncNow(ctx)
}

// RestoreDeleted brings the records back from the team's copy.
func (x *TeamService) RestoreDeleted(ctx context.Context, vaultID string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	if vaultID == "" {
		return errors.New("no vault")
	}
	if err := x.s.restoreDeleted(ctx, vaultID); err != nil {
		return errors.New(friendly(err))
	}
	return x.s.SyncNow(ctx)
}
