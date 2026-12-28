package cloudsync

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// TeamLocal syncs one team vault with the team hosts file. Only hosts.SharedHost is ever sent: a member's own user,
// key file, password reference, profile and device sharing aren't in it, and are ignored when they come in.
type TeamLocal struct {
	Store   *hosts.TeamStore
	VaultID string
}

// Ready reports whether a team vault holds kind. Layouts and the group order are personal; records of other kinds
// wait, in case a newer TuxShell shares them.
func (l TeamLocal) Ready(kind string) bool {
	return kind == KindHost || kind == KindSnippet || kind == KindTunnel
}

// Records lists the vault's records of kind.
func (l TeamLocal) Records(kind string, refs Refs) ([]Record, error) {
	var out []Record
	add := func(id int64, data []byte, err error) error {
		if err == nil {
			out = append(out, Record{LocalID: id, Data: data})
		}
		return err
	}
	switch kind {
	case KindHost:
		list, err := l.Store.Shared(l.VaultID)
		if err != nil {
			return nil, err
		}
		for id, h := range list {
			d, err := json.Marshal(h)
			if err := add(id, d, err); err != nil {
				return nil, err
			}
		}
	case KindSnippet:
		list, err := l.Store.Snippets(l.VaultID)
		if err != nil {
			return nil, err
		}
		for _, s := range list {
			d, err := snippetPayload(s)
			if err := add(s.ID, d, err); err != nil {
				return nil, err
			}
		}
	case KindTunnel:
		list, err := l.Store.Tunnels(l.VaultID)
		if err != nil {
			return nil, err
		}
		for _, t := range list {
			d, err := tunnelPayload(t, refs)
			if err := add(t.ID, d, err); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// freeName calls save with name, then with " (2)", " (3)"… while the name is taken.
func freeName(name string, save func(name string) error) error {
	err := save(name)
	for n := 2; nameTaken(err) && n <= 100; n++ {
		err = save(fmt.Sprintf("%s (%d)", name, n))
	}
	return err
}

// Put saves a record. A host's own settings on this computer stay as they are; when the change moves the host
// somewhere else, they are held back until the member approves it (see hosts.TeamHost).
func (l TeamLocal) Put(kind string, id int64, data []byte, refs Refs) (Record, error) {
	switch kind {
	case KindHost:
		var h hosts.SharedHost
		if err := json.Unmarshal(data, &h); err != nil {
			return Record{}, invalid(err)
		}
		err := freeName(h.Name, func(name string) error {
			in := h
			in.Name = name
			newID, saved, err := l.Store.SaveShared(l.VaultID, id, in)
			if err == nil {
				id, h = newID, saved
			}
			return err
		})
		if err != nil {
			return Record{}, invalid(err)
		}
		d, err := json.Marshal(h)
		return Record{LocalID: id, Data: d}, err
	case KindSnippet:
		var s hosts.Snippet
		if err := json.Unmarshal(data, &s); err != nil {
			return Record{}, invalid(err)
		}
		s.ID = id
		err := freeName(s.Name, func(name string) error {
			in := s
			in.Name = name
			saved, err := l.Store.SaveSnippet(l.VaultID, in)
			if err == nil {
				s = saved
			}
			return err
		})
		if err != nil {
			return Record{}, invalid(err)
		}
		d, err := snippetPayload(s)
		return Record{LocalID: s.ID, Data: d}, err
	case KindTunnel:
		var st syncTunnel
		if err := json.Unmarshal(data, &st); err != nil {
			return Record{}, invalid(err)
		}
		hostID, ok := refs.LocalOf(KindHost, st.Host)
		if !ok {
			return Record{}, ErrSkip
		}
		t, err := l.Store.SaveTunnel(l.VaultID, hosts.Tunnel{ID: id, Name: st.Name, HostID: hostID, Kind: st.Kind, BindPort: st.BindPort,
			TargetHost: st.TargetHost, TargetPort: st.TargetPort})
		if err != nil {
			return Record{}, invalid(err)
		}
		d, err := tunnelPayload(t, refs)
		return Record{LocalID: t.ID, Data: d}, err
	}
	return Record{}, ErrSkip
}

// Author records who signed the change just put.
func (l TeamLocal) Author(kind string, id int64, account string) error {
	if kind != KindHost {
		return nil
	}
	return l.Store.SetAuthor(l.VaultID, id, account)
}

// Arrived notes a record that a teammate added, so the member can be told.
func (l TeamLocal) Arrived(kind string, id int64) error {
	if kind != KindHost {
		return nil
	}
	return l.Store.MarkNew(l.VaultID, id)
}

// Remove deletes a record. Already gone is fine.
func (l TeamLocal) Remove(kind string, id int64) error {
	var err error
	switch kind {
	case KindHost:
		err = l.Store.Delete(l.VaultID, id)
	case KindSnippet:
		err = l.Store.DeleteSnippet(l.VaultID, id)
	case KindTunnel:
		err = l.Store.DeleteTunnel(l.VaultID, id)
	}
	if errors.Is(err, hosts.ErrNotFound) {
		return nil
	}
	return err
}
