package hosts

import (
	"errors"
	"fmt"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/applock"
)

// SharePlan is what the member is shown before their own hosts are copied or moved to a vault.
type SharePlan struct {
	Hosts []ShareHost `json:"hosts"`
	// Jumps are the member's own jump hosts these hosts go through and the vault doesn't have.
	Jumps []ShareHost `json:"jumps"`
	// Tunnels go through these hosts. They follow a move and are then shared too.
	Tunnels []string `json:"tunnels"`
	// NeededBy are own hosts that connect through one of these and would stop working after a move.
	NeededBy []string `json:"neededBy"`
}

// ShareHost is one host in a SharePlan.
type ShareHost struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Target string `json:"target"` // the address the team will see
	User   string `json:"user"`
	// Keeps lists what is set for this host and stays on this computer.
	Keeps []string `json:"keeps"`
	// Problem says why it can't be shared.
	Problem string `json:"problem"`
	// OtherJump names a jump host that is another computer in the vault than in the member's own hosts.
	OtherJump string `json:"otherJump"`
}

// ShareOptions are the member's choices.
type ShareOptions struct {
	Move  bool `json:"move"`  // the own hosts are deleted afterwards
	Jumps bool `json:"jumps"` // the jump hosts in the plan are copied too
	Users bool `json:"users"` // the login name becomes the team's default; otherwise only this computer has it
}

// SharedCopy says which team host was made from which own host.
type SharedCopy struct {
	From int64 `json:"from"`
	ID   int64 `json:"id"`
}

// SharePlan tells what sharing these own hosts with a vault would do. It changes nothing.
func (s *TeamHostService) SharePlan(vaultID string, ids []int64) (SharePlan, error) {
	if err := s.store.writable(vaultID); err != nil {
		return SharePlan{}, err
	}
	p, err := s.plan(vaultID, ids)
	return p.SharePlan, err
}

type sharePlan struct {
	SharePlan
	own     map[int64]Host
	byName  map[string]Host
	tunnels []Tunnel
}

func (s *TeamHostService) plan(vaultID string, ids []int64) (sharePlan, error) {
	p := sharePlan{SharePlan: SharePlan{Hosts: []ShareHost{}, Jumps: []ShareHost{}, Tunnels: []string{}, NeededBy: []string{}},
		own: map[int64]Host{}, byName: map[string]Host{}}
	list, err := s.book.Store.List()
	if err != nil {
		return p, err
	}
	for _, h := range list {
		p.own[h.ID] = h
		p.byName[strings.ToLower(h.Name)] = h
	}
	there, err := s.store.List(vaultID)
	if err != nil {
		return p, err
	}
	vault := map[string]Host{}
	for _, h := range there {
		h.User = h.SharedUser
		vault[strings.ToLower(h.Name)] = h.Host
	}

	chosen, jumps := map[int64]bool{}, map[int64]bool{}
	for _, id := range ids {
		h, ok := p.own[id]
		if !ok {
			return p, ErrNotFound
		}
		if !chosen[id] {
			chosen[id] = true
			p.Hosts = append(p.Hosts, shareHost(h, vault))
		}
	}
	// Jump hosts of jump hosts count as well.
	var follow func(h Host, item *ShareHost)
	follow = func(h Host, item *ShareHost) {
		for _, name := range hops(h.ProxyJump) {
			j, ok := p.byName[name]
			if !ok || !j.OverSSH() || j.ID == h.ID {
				continue
			}
			if v, ok := vault[name]; ok {
				if !strings.EqualFold(Address(v), Address(j)) && item.OtherJump == "" {
					item.OtherJump = v.Name
				}
				continue
			}
			if chosen[j.ID] || jumps[j.ID] {
				continue
			}
			jumps[j.ID] = true
			next := shareHost(j, vault)
			follow(j, &next)
			p.Jumps = append(p.Jumps, next)
		}
	}
	for i := range p.Hosts {
		follow(p.own[p.Hosts[i].ID], &p.Hosts[i])
	}

	for _, h := range list {
		if chosen[h.ID] {
			continue
		}
		for _, name := range hops(h.ProxyJump) {
			if j, ok := p.byName[name]; ok && chosen[j.ID] {
				p.NeededBy = append(p.NeededBy, h.Name)
				break
			}
		}
	}
	all, err := s.book.Store.ListTunnels()
	if err != nil {
		return p, err
	}
	for _, t := range all {
		if chosen[t.HostID] {
			p.tunnels = append(p.tunnels, t)
			name := t.Name
			if name == "" {
				name = fmt.Sprintf("port %d", t.BindPort)
			}
			p.Tunnels = append(p.Tunnels, name)
		}
	}
	return p, nil
}

// hops are the names in a ProxyJump, in lower case.
func hops(jump string) []string {
	var out []string
	for _, h := range strings.Split(jump, ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			out = append(out, h)
		}
	}
	return out
}

func shareHost(h Host, vault map[string]Host) ShareHost {
	out := ShareHost{ID: h.ID, Name: h.Name, Target: Address(Host{Hostname: h.Hostname, Port: h.Port}), User: h.User, Keeps: []string{}}
	keep := func(set bool, what string) {
		if set {
			out.Keeps = append(out.Keeps, what)
		}
	}
	keep(h.PasswordSaved, "saved password")
	keep(h.PasswordRef != "", "password manager reference")
	keep(h.IdentityFile != "", "key file")
	keep(h.Profile != "", "terminal profile")
	if h.Protocol == ProtocolRDP {
		r := h.RDP
		keep(len(r.Folders) > 0 || r.HomeFolder, "shared folders")
		keep(r.Printers || r.SmartCards || len(r.USB) > 0 || r.Microphone, "shared devices")
		keep(r.Gateway.User != "", "gateway login name")
	}
	if _, taken := vault[strings.ToLower(h.Name)]; taken {
		out.Problem = "The vault already has a host with this name"
	} else if _, err := Share(h).clean(); err != nil {
		out.Problem = err.Error()
		if h.Hostname == "" && h.Protocol != ProtocolSerial {
			out.Problem = "It only has a name from ~/.ssh/config. Fill in its Host field first"
		}
	}
	return out
}

// Share copies own hosts into a vault, or moves them. What isn't shared stays on this computer as the member's own
// settings for the new team host, with the saved password. Either all hosts are shared or none.
func (s *TeamHostService) Share(vaultID string, ids []int64, o ShareOptions) ([]SharedCopy, error) {
	if err := applock.Guard(); err != nil {
		return nil, err
	}
	if err := s.store.writable(vaultID); err != nil {
		return nil, err
	}
	p, err := s.plan(vaultID, ids)
	if err != nil {
		return nil, err
	}
	if o.Move && len(p.NeededBy) > 0 {
		return nil, fmt.Errorf("%s would stop working, because it connects through a host you're moving; copy it instead", p.NeededBy[0])
	}
	todo := p.Hosts
	if o.Jumps {
		todo = append(append([]ShareHost{}, p.Jumps...), todo...)
	}
	waiting := map[int64]bool{}
	for _, h := range todo {
		if h.Problem != "" {
			return nil, fmt.Errorf("%s: %s", h.Name, h.Problem)
		}
		waiting[h.ID] = true
	}

	made := map[int64]int64{} // team host by own host
	undo := func(err error) ([]SharedCopy, error) {
		for _, id := range made {
			err = errors.Join(err, s.store.Delete(vaultID, id))
		}
		return nil, err
	}
	// A jump host goes first: it is part of the target the own settings are saved for.
	var add func(h Host) error
	add = func(h Host) error {
		waiting[h.ID] = false
		for _, name := range hops(h.ProxyJump) {
			if j, ok := p.byName[name]; ok && waiting[j.ID] {
				if err := add(j); err != nil {
					return err
				}
			}
		}
		shared := Share(h)
		own := Own{IdentityFile: h.IdentityFile, PasswordRef: h.PasswordRef, Profile: h.Profile, RDP: h.RDP}
		if !o.Users {
			shared.User, own.User = "", h.User
		}
		t, err := s.store.SaveHost(vaultID, 0, shared, own, "")
		if err != nil {
			return fmt.Errorf("%s: %w", h.Name, err)
		}
		made[h.ID] = t.ID
		if h.RDPCert != "" {
			if err := s.store.SetRDPCert(t.ID, h.RDPCert, t.Target); err != nil {
				return err
			}
		}
		if h.PasswordSaved && s.copyPassword != nil {
			if err := s.copyPassword(h.ID, t.ID, t.Target); err != nil {
				return fmt.Errorf("%s: the saved password couldn't be kept: %w", h.Name, err)
			}
		}
		return nil
	}
	for _, h := range todo {
		if waiting[h.ID] {
			if err := add(p.own[h.ID]); err != nil {
				return undo(err)
			}
		}
	}
	if o.Move {
		for _, t := range p.tunnels {
			t.ID, t.HostID = 0, made[t.HostID]
			if _, err := s.store.SaveTunnel(vaultID, t); err != nil {
				return undo(err)
			}
		}
		gone := make([]int64, 0, len(p.Hosts))
		for _, h := range p.Hosts {
			gone = append(gone, h.ID)
		}
		if _, err := s.book.Store.DeleteMany(gone); err != nil {
			return undo(err)
		}
	}
	out := make([]SharedCopy, 0, len(p.Hosts))
	for _, h := range p.Hosts {
		out = append(out, SharedCopy{From: h.ID, ID: made[h.ID]})
	}
	return out, nil
}
