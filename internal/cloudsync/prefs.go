package cloudsync

import (
	"encoding/json"
	"errors"

	"github.com/vgrigolaia/tuxshell/internal/settings"
)

// keysPayload is the synced form of the user's own shortcuts.
type keysPayload struct {
	Keys map[string]string `json:"keys"`
}

// prefRecords lists the preferences of kind. The look and the shortcuts are records once they differ from the
// defaults: a new computer then takes the synced ones instead of sending its untouched defaults.
func prefRecords(kind string, p settings.SyncedPrefs, refs Refs) ([]Record, error) {
	var out []Record
	add := func(id int64, v any) error {
		d, err := json.Marshal(v)
		out = append(out, Record{LocalID: id, Data: d})
		return err
	}
	_, linked := refs.ItemOf(kind, 1)
	switch kind {
	case KindTheme:
		for _, t := range p.CustomThemes {
			if err := add(settings.SyncID(t.ID), t); err != nil {
				return nil, err
			}
		}
	case KindProfile:
		for _, x := range p.Profiles {
			if err := add(settings.SyncID(x.ID), x); err != nil {
				return nil, err
			}
		}
	case KindLook:
		mine, err := json.Marshal(p.Look)
		if err != nil {
			return nil, err
		}
		untouched, err := json.Marshal(settings.DefaultLook())
		if err != nil {
			return nil, err
		}
		if linked || string(mine) != string(untouched) {
			out = append(out, Record{LocalID: 1, Data: mine})
		}
	case KindKeys, KindKeysMac:
		if linked || len(p.Keybindings) > 0 {
			if err := add(1, keysPayload{Keys: p.Keybindings}); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// putPref stores one synced preference.
func putPref(s *settings.Service, kind string, id int64, data []byte) (Record, error) {
	var stored any
	var err error
	switch kind {
	case KindTheme:
		var t settings.CustomTheme
		if err := json.Unmarshal(data, &t); err != nil {
			return Record{}, invalid(err)
		}
		t, err = settings.PutTheme(s, id, t)
		stored, id = t, settings.SyncID(t.ID)
	case KindProfile:
		var p settings.NamedProfile
		if err := json.Unmarshal(data, &p); err != nil {
			return Record{}, invalid(err)
		}
		p, err = settings.PutProfile(s, id, p)
		stored, id = p, settings.SyncID(p.ID)
	case KindLook:
		l := settings.DefaultLook() // for what the record leaves out
		if err := json.Unmarshal(data, &l); err != nil {
			return Record{}, invalid(err)
		}
		stored, err = settings.PutLook(s, l)
		id = 1
	default:
		var k keysPayload
		if err := json.Unmarshal(data, &k); err != nil {
			return Record{}, invalid(err)
		}
		k.Keys, err = settings.PutKeybindings(s, k.Keys)
		stored, id = k, 1
	}
	if errors.Is(err, settings.ErrNotStored) {
		return Record{}, ErrSkip
	}
	if err != nil {
		return Record{}, err
	}
	d, err := json.Marshal(stored)
	return Record{LocalID: id, Data: d}, err
}

// removePref deletes one synced preference; the look and the shortcuts go back to the defaults.
func removePref(s *settings.Service, kind string, id int64) error {
	switch kind {
	case KindTheme:
		return settings.RemoveTheme(s, id)
	case KindProfile:
		return settings.RemoveProfile(s, id)
	case KindLook:
		_, err := settings.PutLook(s, settings.DefaultLook())
		return err
	}
	_, err := settings.PutKeybindings(s, nil)
	return err
}
