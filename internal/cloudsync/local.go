package cloudsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/settings"
)

// Kinds of records that sync, in the order they are applied: tunnels and layouts point to hosts, so hosts come
// first, and imported themes before the look that uses one. Shortcuts are kept apart for Linux and macOS, whose
// keys differ. The rest of the settings (window, sidebar, app lock, saving passwords…) stays on each computer.
const (
	KindHost       = "host"
	KindSnippet    = "snippet"
	KindTunnel     = "tunnel"
	KindLayout     = "layout"
	KindGroupOrder = "groupOrder"
	KindTheme      = "theme"
	KindProfile    = "profile"
	KindLook       = "look"
	KindKeys       = "shortcuts"
	KindKeysMac    = "shortcutsMac"
	// KindTeam tells the member's other computers how to recognize a team (e2e.JoinProof). Only in the personal vault.
	KindTeam = "team"
)

var kinds = []string{KindHost, KindSnippet, KindTunnel, KindLayout, KindGroupOrder, KindTheme, KindProfile, KindLook, KindKeys, KindKeysMac, KindTeam}

// singleton kinds have one record (local id 1): the newest change wins, without a conflict copy.
func singleton(kind string) bool {
	return kind == KindGroupOrder || kind == KindLook || kind == KindKeys || kind == KindKeysMac
}

// isPref reports whether the user can keep kind on this computer (settings.SyncPreferences).
func isPref(kind string) bool {
	switch kind {
	case KindTheme, KindProfile, KindLook, KindKeys, KindKeysMac:
		return true
	}
	return false
}

// Record is one local record in its synced form: JSON without local-only fields. Data nil means the record exists
// but can't be sent yet (its host isn't synced yet); it is neither pushed nor treated as deleted.
type Record struct {
	LocalID int64
	Data    []byte
}

// Refs turns local ids of other records into sync item ids and back. Local ids differ between computers, so a
// tunnel or layout names its host by the host's item id.
type Refs interface {
	ItemOf(kind string, localID int64) (string, bool)
	LocalOf(kind, itemID string) (int64, bool)
}

// ErrSkip means a remote record can't be stored on this computer (a tunnel whose host isn't here). It is left out.
var ErrSkip = errors.New("cloudsync: record can't be stored here")

// Local is where synced records live on this computer.
type Local interface {
	Records(kind string, refs Refs) ([]Record, error)
	// Put saves data as record id (0 = new) and returns the id and the data as stored (it may be normalized, or
	// renamed when the name is taken).
	Put(kind string, id int64, data []byte, refs Refs) (Record, error)
	Remove(kind string, id int64) error
}

// AppLocal syncs the hosts store (hosts, snippets, tunnels) and, when Settings is set, the saved layouts, the
// host group order and the preferences in settings.SyncedPrefs; with Teams, also which teams the member is in.
type AppLocal struct {
	Store    *hosts.Store
	Settings *settings.Service
	Teams    *hosts.TeamStore
	// OS replaces runtime.GOOS in tests.
	OS string
}

// keysKind is the kind this computer's shortcuts sync as.
func (l AppLocal) keysKind() string {
	if l.OS == "darwin" || l.OS == "" && runtime.GOOS == "darwin" {
		return KindKeysMac
	}
	return KindKeys
}

// hostPayload drops what belongs to this computer only: the local id, whether a password is in this keyring, and
// the remote desktop certificate this computer trusted.
func hostPayload(h hosts.Host) ([]byte, error) {
	h.ID, h.PasswordSaved, h.RDPCert = 0, false, ""
	return json.Marshal(h)
}

func snippetPayload(s hosts.Snippet) ([]byte, error) {
	s.ID = 0
	return json.Marshal(s)
}

// Records lists every record of kind.
func (l AppLocal) Records(kind string, refs Refs) ([]Record, error) {
	var out []Record
	switch kind {
	case KindHost:
		list, err := l.Store.List()
		if err != nil {
			return nil, err
		}
		for _, h := range list {
			d, err := hostPayload(h)
			if err != nil {
				return nil, err
			}
			out = append(out, Record{LocalID: h.ID, Data: d})
		}
	case KindSnippet:
		list, err := l.Store.ListSnippets()
		if err != nil {
			return nil, err
		}
		for _, s := range list {
			d, err := snippetPayload(s)
			if err != nil {
				return nil, err
			}
			out = append(out, Record{LocalID: s.ID, Data: d})
		}
	case KindTunnel:
		list, err := l.Store.ListTunnels()
		if err != nil {
			return nil, err
		}
		for _, t := range list {
			d, err := tunnelPayload(t, refs)
			if err != nil {
				return nil, err
			}
			out = append(out, Record{LocalID: t.ID, Data: d})
		}
	case KindLayout:
		if l.Settings == nil {
			return nil, nil
		}
		layouts, _ := settings.Synced(l.Settings)
		for _, x := range layouts {
			d, err := layoutPayload(x, refs)
			if err != nil {
				return nil, err
			}
			out = append(out, Record{LocalID: x.ID, Data: d})
		}
	case KindGroupOrder:
		if l.Settings == nil {
			return nil, nil
		}
		if _, order := settings.Synced(l.Settings); len(order) > 0 {
			d, err := json.Marshal(groupOrderPayload{Groups: order})
			if err != nil {
				return nil, err
			}
			out = append(out, Record{LocalID: 1, Data: d})
		}
	case KindTheme, KindProfile, KindLook, KindKeys, KindKeysMac:
		if !l.Ready(kind) {
			return nil, nil
		}
		return prefRecords(kind, settings.Prefs(l.Settings), refs)
	case KindTeam:
		if l.Teams == nil {
			return nil, nil
		}
		list, err := l.Teams.Joins()
		if err != nil {
			return nil, err
		}
		for _, j := range list {
			out = append(out, Record{LocalID: j.ID, Data: []byte(j.Proof)})
		}
	default:
		return nil, fmt.Errorf("unknown kind %q", kind)
	}
	return out, nil
}

// Ready reports whether kind can sync now. What is in the settings waits while their file couldn't be read, the
// preferences while the user keeps them on this computer, and the other system's shortcuts always.
func (l AppLocal) Ready(kind string) bool {
	if isPref(kind) {
		return l.Settings != nil && settings.SyncReady(l.Settings) && settings.SyncsPrefs(l.Settings) &&
			(kind != KindKeys && kind != KindKeysMac || kind == l.keysKind())
	}
	if kind == KindLayout || kind == KindGroupOrder {
		return l.Settings != nil && settings.SyncReady(l.Settings)
	}
	return kind != KindTeam || l.Teams != nil
}

// invalid turns a record this TuxShell refuses (made by a newer or broken client) into ErrSkip, so it waits in the
// pending list instead of stopping sync.
func invalid(err error) error {
	var v *hosts.ValidationError
	var t *json.UnmarshalTypeError
	var x *json.SyntaxError
	if errors.As(err, &v) || errors.As(err, &t) || errors.As(err, &x) {
		return fmt.Errorf("%w: %w", ErrSkip, err)
	}
	return err
}

// nameTaken reports a unique-name clash from the store.
func nameTaken(err error) bool {
	var v *hosts.ValidationError
	return errors.As(err, &v) && v.Field == "name" && strings.Contains(v.Message, "already exists")
}

// Put saves a record. When the name of a host, snippet or layout is taken by another one, " (2)", " (3)"… is added.
func (l AppLocal) Put(kind string, id int64, data []byte, refs Refs) (Record, error) {
	switch kind {
	case KindHost:
		var h hosts.Host
		if err := json.Unmarshal(data, &h); err != nil {
			return Record{}, invalid(err)
		}
		h.ID = id
		base := h.Name
		for n := 2; ; n++ {
			saved, err := l.Store.Save(h)
			if nameTaken(err) && n < 100 {
				h.Name = fmt.Sprintf("%s (%d)", base, n)
				continue
			}
			if err != nil {
				return Record{}, invalid(err)
			}
			d, err := hostPayload(saved)
			return Record{LocalID: saved.ID, Data: d}, err
		}
	case KindSnippet:
		var s hosts.Snippet
		if err := json.Unmarshal(data, &s); err != nil {
			return Record{}, invalid(err)
		}
		s.ID = id
		base := s.Name
		for n := 2; ; n++ {
			saved, err := l.Store.SaveSnippet(s)
			if nameTaken(err) && n < 100 {
				s.Name = fmt.Sprintf("%s (%d)", base, n)
				continue
			}
			if err != nil {
				return Record{}, invalid(err)
			}
			d, err := snippetPayload(saved)
			return Record{LocalID: saved.ID, Data: d}, err
		}
	case KindTunnel:
		return l.putTunnel(id, data, refs)
	case KindLayout:
		return l.putLayout(id, data, refs)
	case KindGroupOrder:
		if l.Settings == nil {
			return Record{}, ErrSkip
		}
		var g groupOrderPayload
		if err := json.Unmarshal(data, &g); err != nil {
			return Record{}, invalid(err)
		}
		_, order, err := settings.UpdateSynced(l.Settings, func(ls []settings.Layout, _ []string) ([]settings.Layout, []string) {
			return ls, g.Groups
		})
		if err != nil {
			return Record{}, err
		}
		d, err := json.Marshal(groupOrderPayload{Groups: order})
		return Record{LocalID: 1, Data: d}, err
	case KindTheme, KindProfile, KindLook, KindKeys, KindKeysMac:
		if !l.Ready(kind) {
			return Record{}, ErrSkip
		}
		return putPref(l.Settings, kind, id, data)
	case KindTeam:
		if l.Teams == nil {
			return Record{}, ErrSkip
		}
		var p e2e.JoinProof
		if err := json.Unmarshal(data, &p); err != nil {
			return Record{}, invalid(err)
		}
		if p.Team == "" {
			return Record{}, ErrSkip
		}
		id, err := l.Teams.SaveJoin(id, p.Team, string(data))
		return Record{LocalID: id, Data: data}, err
	}
	return Record{}, fmt.Errorf("unknown kind %q", kind)
}

// Remove deletes a record. Already gone is fine.
func (l AppLocal) Remove(kind string, id int64) error {
	var err error
	switch kind {
	case KindHost:
		err = l.Store.Delete(id)
	case KindSnippet:
		err = l.Store.DeleteSnippet(id)
	case KindTunnel:
		err = l.Store.DeleteTunnel(id)
	case KindLayout, KindGroupOrder:
		if l.Settings == nil {
			return nil
		}
		_, _, err = settings.UpdateSynced(l.Settings, func(ls []settings.Layout, order []string) ([]settings.Layout, []string) {
			if kind == KindGroupOrder {
				return ls, nil
			}
			out := ls[:0]
			for _, x := range ls {
				if x.ID != id {
					out = append(out, x)
				}
			}
			return out, order
		})
	case KindTheme, KindProfile, KindLook, KindKeys, KindKeysMac:
		if !l.Ready(kind) {
			return nil
		}
		return removePref(l.Settings, kind, id)
	case KindTeam:
		if l.Teams == nil {
			return nil
		}
		err = l.Teams.DeleteJoin(id)
	default:
		return fmt.Errorf("unknown kind %q", kind)
	}
	if errors.Is(err, hosts.ErrNotFound) {
		return nil
	}
	return err
}

// syncTunnel is a tunnel as it syncs: the host is its item id.
type syncTunnel struct {
	Name       string `json:"name"`
	Host       string `json:"host"`
	Kind       string `json:"kind"`
	BindPort   int    `json:"bindPort"`
	TargetHost string `json:"targetHost"`
	TargetPort int    `json:"targetPort"`
}

// tunnelPayload returns nil (not ready) when the tunnel's host has no item yet.
func tunnelPayload(t hosts.Tunnel, refs Refs) ([]byte, error) {
	host, ok := refs.ItemOf(KindHost, t.HostID)
	if !ok {
		return nil, nil
	}
	return json.Marshal(syncTunnel{Name: t.Name, Host: host, Kind: t.Kind, BindPort: t.BindPort, TargetHost: t.TargetHost, TargetPort: t.TargetPort})
}

func (l AppLocal) putTunnel(id int64, data []byte, refs Refs) (Record, error) {
	var st syncTunnel
	if err := json.Unmarshal(data, &st); err != nil {
		return Record{}, invalid(err)
	}
	hostID, ok := refs.LocalOf(KindHost, st.Host)
	if !ok {
		return Record{}, ErrSkip
	}
	saved, err := l.Store.SaveTunnel(hosts.Tunnel{ID: id, Name: st.Name, HostID: hostID, Kind: st.Kind, BindPort: st.BindPort,
		TargetHost: st.TargetHost, TargetPort: st.TargetPort})
	if err != nil {
		return Record{}, invalid(err)
	}
	d, err := tunnelPayload(saved, refs)
	return Record{LocalID: saved.ID, Data: d}, err
}

// syncLayout is a saved layout as it syncs: no local id, no "open at startup" (that belongs to each computer), and
// hosts named by their item id ("" for a host that was deleted or isn't synced).
type syncLayout struct {
	Name string    `json:"name"`
	Tabs []syncTab `json:"tabs"`
}

type syncTab struct {
	Name        string               `json:"name"`
	Orientation string               `json:"orientation"`
	Sizes       []float64            `json:"sizes"`
	Panes       []syncPane           `json:"panes"`
	Tree        *settings.LayoutNode `json:"tree,omitempty"`
}

type syncPane struct {
	Kind   string `json:"kind"`
	Host   string `json:"host,omitempty"`
	User   string `json:"user,omitempty"`
	Target string `json:"target,omitempty"`
	Title  string `json:"title,omitempty"`
}

func layoutPayload(l settings.Layout, refs Refs) ([]byte, error) {
	out := syncLayout{Name: l.Name, Tabs: make([]syncTab, 0, len(l.Tabs))}
	for _, t := range l.Tabs {
		st := syncTab{Name: t.Name, Orientation: t.Orientation, Sizes: t.Sizes, Tree: t.Tree, Panes: make([]syncPane, 0, len(t.Panes))}
		for _, p := range t.Panes {
			sp := syncPane{Kind: p.Kind, User: p.User, Target: p.Target, Title: p.Title}
			if p.HostID > 0 {
				sp.Host, _ = refs.ItemOf(KindHost, p.HostID)
			}
			st.Panes = append(st.Panes, sp)
		}
		out.Tabs = append(out.Tabs, st)
	}
	return json.Marshal(out)
}

func (l AppLocal) putLayout(id int64, data []byte, refs Refs) (Record, error) {
	if l.Settings == nil {
		return Record{}, ErrSkip
	}
	var sl syncLayout
	if err := json.Unmarshal(data, &sl); err != nil {
		return Record{}, invalid(err)
	}
	in := settings.Layout{ID: id, Name: strings.TrimSpace(sl.Name), Tabs: make([]settings.LayoutTab, 0, len(sl.Tabs))}
	for _, t := range sl.Tabs {
		lt := settings.LayoutTab{Name: t.Name, Orientation: t.Orientation, Sizes: t.Sizes, Tree: t.Tree, Panes: make([]settings.LayoutPane, 0, len(t.Panes))}
		for _, p := range t.Panes {
			lp := settings.LayoutPane{Kind: p.Kind, User: p.User, Target: p.Target, Title: p.Title}
			if p.Host != "" {
				lp.HostID, _ = refs.LocalOf(KindHost, p.Host)
			}
			lt.Panes = append(lt.Panes, lp)
		}
		in.Tabs = append(in.Tabs, lt)
	}
	found := id == 0
	layouts, _, err := settings.UpdateSynced(l.Settings, func(ls []settings.Layout, order []string) ([]settings.Layout, []string) {
		taken := func(name string) bool {
			for _, x := range ls {
				if x.ID != id && strings.EqualFold(x.Name, name) {
					return true
				}
			}
			return false
		}
		base := in.Name
		for n := 2; taken(in.Name) && n < 100; n++ {
			in.Name = fmt.Sprintf("%s (%d)", base, n)
		}
		for i := range ls {
			if id != 0 && ls[i].ID == id {
				in.Startup = ls[i].Startup // this computer's choice
				ls[i] = in
				found = true
				return ls, order
			}
		}
		if found {
			ls = append(ls, in)
		}
		return ls, order
	})
	if err != nil {
		return Record{}, err
	}
	if !found {
		return Record{}, hosts.ErrNotFound // deleted here meanwhile: the engine adds it again
	}
	for _, x := range layouts {
		if strings.EqualFold(x.Name, in.Name) {
			d, err := layoutPayload(x, refs)
			return Record{LocalID: x.ID, Data: d}, err
		}
	}
	return Record{}, ErrSkip // nothing usable in it
}

type groupOrderPayload struct {
	Groups []string `json:"groups"`
}
