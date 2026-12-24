package cloudsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/hosts"
)

// Kinds of records that sync. Tunnels, layouts and settings come later.
const (
	KindHost    = "host"
	KindSnippet = "snippet"
)

var kinds = []string{KindHost, KindSnippet}

// Record is one local record in its synced form: JSON without local-only fields.
type Record struct {
	LocalID int64
	Data    []byte
}

// Local is where synced records live on this computer.
type Local interface {
	Records(kind string) ([]Record, error)
	// Put saves data as record id (0 = new) and returns the id and the data as stored (it may be normalized, or
	// renamed when the name is taken).
	Put(kind string, id int64, data []byte) (Record, error)
	Remove(kind string, id int64) error
}

// HostsLocal syncs the hosts store.
type HostsLocal struct{ Store *hosts.Store }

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

// Records lists every host or snippet.
func (l HostsLocal) Records(kind string) ([]Record, error) {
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
	default:
		return nil, fmt.Errorf("unknown kind %q", kind)
	}
	return out, nil
}

// nameTaken reports a unique-name clash from the store.
func nameTaken(err error) bool {
	var v *hosts.ValidationError
	return errors.As(err, &v) && v.Field == "name" && strings.Contains(v.Message, "already exists")
}

// Put saves a host or snippet. When the name is taken by another record, " (2)", " (3)"… is added.
func (l HostsLocal) Put(kind string, id int64, data []byte) (Record, error) {
	switch kind {
	case KindHost:
		var h hosts.Host
		if err := json.Unmarshal(data, &h); err != nil {
			return Record{}, err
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
				return Record{}, err
			}
			d, err := hostPayload(saved)
			return Record{LocalID: saved.ID, Data: d}, err
		}
	case KindSnippet:
		var s hosts.Snippet
		if err := json.Unmarshal(data, &s); err != nil {
			return Record{}, err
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
				return Record{}, err
			}
			d, err := snippetPayload(saved)
			return Record{LocalID: saved.ID, Data: d}, err
		}
	}
	return Record{}, fmt.Errorf("unknown kind %q", kind)
}

// Remove deletes a host or snippet. Already gone is fine.
func (l HostsLocal) Remove(kind string, id int64) error {
	var err error
	switch kind {
	case KindHost:
		err = l.Store.Delete(id)
	case KindSnippet:
		err = l.Store.DeleteSnippet(id)
	default:
		return fmt.Errorf("unknown kind %q", kind)
	}
	if errors.Is(err, hosts.ErrNotFound) {
		return nil
	}
	return err
}
