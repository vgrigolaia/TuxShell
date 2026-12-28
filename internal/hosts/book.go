package hosts

import (
	"errors"
	"fmt"
	"strings"
)

// Book finds hosts by id wherever they are kept: the member's own hosts, or a team vault. Everything that connects
// starts here, so the rules for team hosts hold for all of it.
type Book struct {
	Store *Store
	Teams *TeamStore // nil without teams
}

// TargetChangedError stops a connection to a team host whose target isn't the one the member's own settings were made
// for. TeamHostService.Approve allows it.
type TargetChangedError struct {
	HostID int64  `json:"hostId"`
	Name   string `json:"name"`
	Before string `json:"before"`
	Target string `json:"target"`
	// ChangedBy is the account that last changed the host. The change can also be in a jump host.
	ChangedBy string `json:"changedBy"`
}

func (e *TargetChangedError) Error() string {
	return fmt.Sprintf("somebody in the team changed where %q connects: it was %s and is now %s. Check it before you connect", e.Name, e.Before, e.Target)
}

// Lookup returns a host, and for a team host the target it connects to ("" for the member's own hosts). A changed team
// host comes without the member's password, reference and key file.
func (b Book) Lookup(id int64) (Host, string, error) {
	if !IsTeamID(id) {
		h, err := b.Store.Get(id)
		return h, "", err
	}
	h, err := b.team(id)
	return h.Host, h.Target, err
}

func (b Book) team(id int64) (TeamHost, error) {
	if b.Teams == nil {
		return TeamHost{}, ErrNotFound
	}
	return b.Teams.Get(id)
}

// Get returns a host.
func (b Book) Get(id int64) (Host, error) {
	h, _, err := b.Lookup(id)
	return h, err
}

// List returns the member's own hosts, then those of the team vaults.
func (b Book) List() ([]Host, error) {
	list, err := b.Store.List()
	if err != nil || b.Teams == nil {
		return list, err
	}
	team, err := b.Teams.List("")
	if err != nil {
		return nil, err
	}
	for _, h := range team {
		list = append(list, h.Host)
	}
	return list, nil
}

// Connect returns a host to connect to, with its jump hosts looked up, and its target as in Lookup. A team host that
// changed is refused with a TargetChangedError until the member approves it.
func (b Book) Connect(id int64) (Host, string, error) {
	if !IsTeamID(id) {
		h, err := b.Store.Get(id)
		if err != nil {
			return h, "", err
		}
		h.ProxyJump = b.ResolveJump(h)
		return h, "", nil
	}
	h, err := b.team(id)
	if err != nil {
		return h.Host, "", err
	}
	if h.Changed {
		return Host{}, "", &TargetChangedError{HostID: id, Name: h.Name, Before: h.Before, Target: h.Target, ChangedBy: h.ChangedBy}
	}
	if h.ProxyJump != "" {
		h.ProxyJump = h.jump(b.byName())
	}
	return h.Host, h.Target, nil
}

// ResolveJump looks up the jump hosts of h, which may not be saved yet. Hosts of a team vault look there first.
func (b Book) ResolveJump(h Host) string {
	if h.ProxyJump == "" {
		return ""
	}
	if IsTeamID(h.ID) {
		if t, err := b.team(h.ID); err == nil {
			t.Name, t.ProxyJump = h.Name, h.ProxyJump
			return t.jump(b.byName())
		}
	}
	return ResolveJump(h.Name, h.ProxyJump, b.byName())
}

// ResolveJumpIn is ResolveJump for a host that isn't saved in that vault yet ("": the member's own hosts).
func (b Book) ResolveJumpIn(vaultID string, h Host) (string, error) {
	if vaultID == "" || b.Teams == nil {
		return b.ResolveJump(h), nil
	}
	list, err := b.Teams.List(vaultID)
	if err != nil {
		return "", err
	}
	t := TeamHost{Host: h, vault: map[string]Host{}}
	for _, v := range list {
		v.User = v.SharedUser // as when connecting: the member's own name counts only for the host itself
		t.vault[strings.ToLower(v.Name)] = v.Host
	}
	return t.jump(b.byName()), nil
}

// byName has the member's own hosts; empty if they can't be read (names are then left for ssh_config).
func (b Book) byName() map[string]Host {
	if b.Store == nil {
		return nil
	}
	list, err := b.Store.List()
	if err != nil {
		return nil
	}
	m := make(map[string]Host, len(list))
	for _, h := range list {
		m[strings.ToLower(h.Name)] = h
	}
	return m
}

// SetPasswordSaved records whether the keyring has a password for a host. For a team host, target is the one the
// password is for; it fails with ErrTargetChanged if that isn't the approved one any more.
func (b Book) SetPasswordSaved(id int64, saved bool, target string) error {
	if !IsTeamID(id) {
		return b.Store.SetPasswordSaved(id, saved)
	}
	if b.Teams == nil {
		return ErrNotFound
	}
	return b.Teams.SetPasswordSaved(id, saved, target)
}

// SetRDPCert records the certificate trusted for a remote desktop at target.
func (b Book) SetRDPCert(id int64, fingerprint, target string) error {
	if !IsTeamID(id) {
		return b.Store.SetRDPCert(id, fingerprint)
	}
	if b.Teams == nil {
		return ErrNotFound
	}
	return b.Teams.SetRDPCert(id, fingerprint, target)
}

// SavedPasswords returns the hosts the keyring has a password for, also those of changed team hosts.
func (b Book) SavedPasswords() ([]int64, error) {
	list, err := b.Store.List()
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, h := range list {
		if h.PasswordSaved {
			ids = append(ids, h.ID)
		}
	}
	if b.Teams == nil {
		return ids, nil
	}
	team, err := b.Teams.savedPasswords()
	return append(ids, team...), err
}

// ListTunnels returns all tunnels. Those through team hosts belong to the host's vault.
func (b Book) ListTunnels() ([]Tunnel, error) {
	list, err := b.Store.ListTunnels()
	if err != nil || b.Teams == nil {
		return list, err
	}
	team, err := b.Teams.Tunnels("")
	return append(list, team...), err
}

// GetTunnel returns one tunnel.
func (b Book) GetTunnel(id int64) (Tunnel, error) {
	if !IsTeamID(id) {
		return b.Store.GetTunnel(id)
	}
	t, _, err := b.teamTunnel(id)
	return t, err
}

func (b Book) teamTunnel(id int64) (Tunnel, string, error) {
	if b.Teams == nil {
		return Tunnel{}, "", ErrNotFound
	}
	list, err := b.Teams.Tunnels("")
	if err != nil {
		return Tunnel{}, "", err
	}
	for _, t := range list {
		if t.ID == id {
			h, err := b.Teams.Get(t.HostID)
			return t, h.VaultID, err
		}
	}
	return Tunnel{}, "", ErrNotFound
}

// SaveTunnel saves a tunnel where its host is: one through a team host is shared with the vault. An existing tunnel
// can't move to another place, because that would share it or take it from the team without saying so.
func (b Book) SaveTunnel(t Tunnel) (Tunnel, error) {
	if t.ID != 0 && t.HostID != 0 && IsTeamID(t.ID) != IsTeamID(t.HostID) {
		return t, &ValidationError{Field: "hostId", Message: "Choose a host from the same vault, or make a new tunnel"}
	}
	if !IsTeamID(t.HostID) {
		return b.Store.SaveTunnel(t)
	}
	h, err := b.team(t.HostID)
	if errors.Is(err, ErrNotFound) {
		return t, &ValidationError{Field: "hostId", Message: "That host no longer exists"}
	}
	if err != nil {
		return t, err
	}
	if t.ID != 0 {
		if _, vault, err := b.teamTunnel(t.ID); err != nil {
			return t, err
		} else if vault != h.VaultID {
			return t, &ValidationError{Field: "hostId", Message: "Choose a host from the same vault, or make a new tunnel"}
		}
	}
	if err := b.Teams.writable(h.VaultID); err != nil {
		return t, err
	}
	return b.Teams.SaveTunnel(h.VaultID, t)
}

// DeleteTunnel removes a tunnel, for the whole team if it is in a vault.
func (b Book) DeleteTunnel(id int64) error {
	if !IsTeamID(id) {
		return b.Store.DeleteTunnel(id)
	}
	_, vault, err := b.teamTunnel(id)
	if err != nil {
		return err
	}
	if err := b.Teams.writable(vault); err != nil {
		return err
	}
	return b.Teams.DeleteTunnel(vault, id)
}
