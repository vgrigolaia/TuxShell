package cloudsync

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/applock"
	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// The activity of a team vault: who added, changed or deleted a shared host, snippet or tunnel. (Joining, roles and
// vaults are in the signed team log.) Each computer of each writer keeps its own items in the vault, sealed and signed
// like the hosts, so the service sees nothing new, and two computers never write the same one. It says which fields
// changed, not their values. It never says who connects where.
//
// It informs, it doesn't prove: whoever may write to the vault can also delete these items.

// KindActivity is the kind of these items. It isn't in kinds: there are no local records behind it.
const KindActivity = "activity"

const (
	activityFor      = 90 * 24 * time.Hour
	activityEvents   = 200       // per item; then a new one is started
	activityBytes    = 40 * 1024 // per item; the service takes 64 KiB with signature and encryption
	activityReadMost = 1000      // events read from an item, whatever is in it
	activityNames    = 20        // more records than this at once are one event with a count
)

// What an event says was done.
const (
	activityAdd    = "add"
	activityChange = "change"
	activityDelete = "delete"
)

type activityEvent struct {
	At     int64    `json:"t"` // unix seconds, by the clock of the computer it was done on
	Do     string   `json:"a"`
	Kind   string   `json:"k"`
	Name   string   `json:"n,omitempty"`
	Old    string   `json:"o,omitempty"` // the name before a change, if it was another
	Fields []string `json:"f,omitempty"` // what a change changed
	Count  int      `json:"c,omitempty"` // of records, when it is about many
}

// activityItem is the content of an item.
type activityItem struct {
	// By is the account that did it. It also signs the item, until an admin seals it again with a new vault key.
	By     string          `json:"by"`
	Events []activityEvent `json:"events"`
}

func (a activityItem) newest() int64 {
	var t int64
	for _, x := range a.Events {
		t = max(t, x.At)
	}
	return t
}

func shortName(s string) string {
	if r := []rune(s); len(r) > 100 {
		return string(r[:99]) + "…"
	}
	return s
}

// eventOf describes the change of a record from before (nil: not known) to after (nil: deleted).
func eventOf(kind string, before, after []byte, isNew bool, at time.Time) *activityEvent {
	var was, now map[string]json.RawMessage
	_ = json.Unmarshal(before, &was)
	_ = json.Unmarshal(after, &now)
	name := func(m map[string]json.RawMessage) (s string) {
		_ = json.Unmarshal(m["name"], &s)
		return shortName(s)
	}
	ev := &activityEvent{At: at.Unix(), Kind: kind}
	switch {
	case after == nil:
		ev.Do, ev.Name = activityDelete, name(was)
	case isNew:
		ev.Do, ev.Name = activityAdd, name(now)
	default:
		ev.Do, ev.Name = activityChange, name(now)
		if was == nil {
			break
		}
		if n := name(was); n != ev.Name {
			ev.Old = n
		}
		for k, v := range now {
			if string(was[k]) != string(v) {
				ev.Fields = append(ev.Fields, k)
			}
		}
		slices.Sort(ev.Fields)
	}
	return ev
}

// event is what the activity says about a change made here to the record behind m; after is nil when it was deleted.
func (e *Engine) event(m mapping, after []byte) *activityEvent {
	if e.Vault.Team == nil {
		return nil
	}
	before := m.Data
	if hashOf(before) != m.Hash {
		before = nil // written by a TuxShell that didn't keep it
	}
	return eventOf(m.Kind, before, after, m.Version == 0, time.Now())
}

// fewer makes one event of many of the same sort, such as the first upload of a big group.
func fewer(list []activityEvent) []activityEvent {
	type sort struct{ do, kind string }
	n := map[sort]int{}
	for _, x := range list {
		n[sort{x.Do, x.Kind}]++
	}
	var out []activityEvent
	at := map[sort]int{}
	for _, x := range list {
		s := sort{x.Do, x.Kind}
		if n[s] <= activityNames {
			out = append(out, x)
		} else if i, ok := at[s]; ok {
			out[i].At = max(out[i].At, x.At)
		} else {
			at[s] = len(out)
			out = append(out, activityEvent{At: x.At, Do: x.Do, Kind: x.Kind, Count: n[s]})
		}
	}
	return out
}

// storedActivity is an item as this computer has it.
type storedActivity struct {
	itemID string
	mine   bool // made on this computer
	activityItem
}

func (s vaultState) activity() ([]storedActivity, error) {
	rows, err := s.db.Query(`SELECT item_id, mine, data FROM activity WHERE vault_id = ? ORDER BY item_id`, s.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storedActivity
	for rows.Next() {
		var a storedActivity
		var data []byte
		if err := rows.Scan(&a.itemID, &a.mine, &data); err != nil {
			return nil, err
		}
		if json.Unmarshal(data, &a.activityItem) == nil {
			out = append(out, a)
		}
	}
	return out, rows.Err()
}

// activityData is the content of an item as this computer has it, nil if it has none.
func (s vaultState) activityData(itemID string) []byte {
	var data []byte
	_ = s.db.QueryRow(`SELECT data FROM activity WHERE vault_id = ? AND item_id = ?`, s.id, itemID).Scan(&data)
	return data
}

func putActivity(db execer, vaultID, itemID string, mine bool, data []byte) error {
	_, err := db.Exec(`INSERT INTO activity (vault_id, item_id, mine, data) VALUES (?, ?, ?, ?)
		ON CONFLICT (vault_id, item_id) DO UPDATE SET data = excluded.data`, vaultID, itemID, mine, data)
	return err
}

func removeActivity(db execer, vaultID, itemID string) error {
	_, err := db.Exec(`DELETE FROM activity WHERE vault_id = ? AND item_id = ?`, vaultID, itemID)
	return err
}

func queueActivity(db execer, vaultID string, ev activityEvent) error {
	data, err := json.Marshal(ev)
	if err == nil {
		_, err = db.Exec(`INSERT INTO activity_queue (vault_id, event) VALUES (?, ?)`, vaultID, data)
	}
	return err
}

// queuedActivity returns the events not sent yet and the last one's number.
func (s vaultState) queuedActivity() (out []activityEvent, last int64, err error) {
	rows, err := s.db.Query(`SELECT id, event FROM activity_queue WHERE vault_id = ? ORDER BY id`, s.id)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var ev activityEvent
		var data []byte
		if err := rows.Scan(&last, &data); err != nil {
			return nil, 0, err
		}
		if json.Unmarshal(data, &ev) == nil {
			out = append(out, ev)
		}
	}
	return out, last, rows.Err()
}

// nextActivityID is a free local id for a link of KindActivity.
func (s vaultState) nextActivityID() (id int64, err error) {
	err = s.db.QueryRow(`SELECT COALESCE(MAX(local_id), 0) + 1 FROM links WHERE vault_id = ? AND kind = ?`, s.id, KindActivity).Scan(&id)
	return id, err
}

// isActivity reports whether a change is about an activity item: a new version of one, or the deletion of one had here.
func (e *Engine) isActivity(it RemoteItem, env envelope) bool {
	if e.Vault.Team == nil {
		return false
	}
	if env.Kind == KindActivity {
		return true
	}
	m, known, err := e.links().byItem(it.ID)
	return err == nil && known && env.Deleted && m.Kind == KindActivity
}

// takeActivity stores an activity item from the vault.
func (e *Engine) takeActivity(it RemoteItem, env envelope, author string) error {
	m, known, err := e.links().byItem(it.ID)
	if err != nil {
		return err
	}
	if known && m.Kind != KindActivity {
		return fmt.Errorf("%w: it changed kind", errDamaged)
	}
	if known && m.Version >= it.Version {
		return nil
	}
	v := e.Vault.ID
	if env.Deleted {
		return e.State.together(func(tx execer) error {
			if err := removeActivity(tx, v, it.ID); err != nil {
				return err
			}
			return removeLink(tx, v, it.ID)
		})
	}
	var a activityItem
	if err := json.Unmarshal(env.Data, &a); err != nil {
		return fmt.Errorf("%w: %w", errDamaged, err)
	}
	if len(a.Events) > activityReadMost {
		a.Events = a.Events[len(a.Events)-activityReadMost:]
	}
	// Nobody writes about somebody else, except an admin who changed the vault key and sealed everything again. An item
	// that breaks this is kept, so its version is known, but shows nothing.
	if role := e.Vault.Team.Members[author].Role; a.By != author && !isAdmin(role) {
		a = activityItem{By: author}
	}
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if !known {
		m = mapping{ItemID: it.ID, Kind: KindActivity}
		if m.LocalID, err = e.links().nextActivityID(); err != nil {
			return err
		}
	}
	m.Version, m.Hash = it.Version, hashOf(env.Data)
	return e.State.together(func(tx execer) error {
		if err := putActivity(tx, v, it.ID, false, data); err != nil {
			return err
		}
		return putLink(tx, v, m)
	})
}

// pushActivity sends what this computer did since the last time, and deletes activity that is too old.
func (e *Engine) pushActivity(ctx context.Context) error {
	if e.Vault.Team == nil {
		return nil
	}
	now := time.Now()
	oldest := now.Add(-activityFor).Unix()
	events, last, err := e.links().queuedActivity()
	if err != nil {
		return err
	}
	have, err := e.links().activity()
	if err != nil {
		return err
	}
	var writes []pendingWrite
	used := ""
	if len(events) > 0 {
		w, err := e.activityWrite(fewer(events), last, have, oldest)
		if err != nil {
			return err
		}
		used = w.m.ItemID
		writes = append(writes, w)
	}
	me := e.Session.AccountID
	admin := isAdmin(e.Vault.Team.Members[me].Role)
	for _, a := range have {
		_, in := e.Vault.Team.Members[a.By]
		if a.itemID == used || a.newest() >= oldest || e.held[a.itemID] || (a.By != me && (in || !admin)) {
			continue
		}
		m, known, err := e.links().byItem(a.itemID)
		if err != nil {
			return err
		}
		if !known {
			continue
		}
		tomb, err := e.sealEnvelope(m.ItemID, m.Version+1, envelope{Kind: KindActivity, Deleted: true})
		if err != nil {
			return err
		}
		writes = append(writes, pendingWrite{m: m, sealed: tomb, deleted: true})
	}
	err = e.send(ctx, writes)
	if IsCode(err, "vault_full") {
		return nil // the hosts matter more; the events wait here
	}
	return err
}

// activityWrite puts events into this computer's newest item with room for them, or into a new one.
func (e *Engine) activityWrite(events []activityEvent, last int64, have []storedActivity, oldest int64) (pendingWrite, error) {
	fit := func(old []activityEvent) (activityItem, []byte, error) {
		a := activityItem{By: e.Session.AccountID}
		for _, x := range old {
			if x.At >= oldest {
				a.Events = append(a.Events, x)
			}
		}
		a.Events = append(a.Events, events...)
		data, err := json.Marshal(a)
		return a, data, err
	}
	slices.SortFunc(have, func(a, b storedActivity) int { return cmp.Compare(b.newest(), a.newest()) })
	for _, h := range have {
		if !h.mine || h.By != e.Session.AccountID || e.held[h.itemID] {
			continue
		}
		m, known, err := e.links().byItem(h.itemID)
		if err != nil {
			return pendingWrite{}, err
		}
		a, data, err := fit(h.Events)
		if err != nil {
			return pendingWrite{}, err
		}
		if !known || len(a.Events) > activityEvents || len(data) > activityBytes {
			break
		}
		return e.sealActivity(m, data, last)
	}
	a, data, err := fit(nil)
	for err == nil && len(data) > activityBytes {
		a.Events = a.Events[1:]
		data, err = json.Marshal(a)
	}
	if err != nil {
		return pendingWrite{}, err
	}
	m := mapping{ItemID: newID(), Kind: KindActivity}
	if m.LocalID, err = e.links().nextActivityID(); err != nil {
		return pendingWrite{}, err
	}
	return e.sealActivity(m, data, last)
}

func (e *Engine) sealActivity(m mapping, data []byte, last int64) (pendingWrite, error) {
	sealed, err := e.seal(KindActivity, m.ItemID, m.Version+1, data)
	return pendingWrite{m: m, hash: hashOf(data), sealed: sealed, activity: data, queued: last}, err
}

// savedActivity stores what a write of an activity item put into the vault, along with its link.
func savedActivity(tx execer, vaultID string, w pendingWrite) error {
	if w.deleted {
		return removeActivity(tx, vaultID, w.m.ItemID)
	}
	if err := putActivity(tx, vaultID, w.m.ItemID, true, w.activity); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM activity_queue WHERE vault_id = ? AND id <= ?`, vaultID, w.queued)
	return err
}

// rememberPeople keeps the addresses of a team's members, so the activity can name those who left.
func (s *State) rememberPeople(teamID string, emails map[string]string) error {
	known, err := s.people(teamID)
	if err != nil {
		return err
	}
	for account, email := range emails {
		if known[account] == email {
			continue
		}
		if _, err := s.db.Exec(`INSERT INTO people (team_id, account, email) VALUES (?, ?, ?)
			ON CONFLICT (team_id, account) DO UPDATE SET email = excluded.email`, teamID, account, email); err != nil {
			return err
		}
	}
	return nil
}

func (s *State) people(teamID string) (map[string]string, error) {
	rows, err := s.db.Query(`SELECT account, email FROM people WHERE team_id = ?`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var a, m string
		if err := rows.Scan(&a, &m); err != nil {
			return nil, err
		}
		out[a] = m
	}
	return out, rows.Err()
}

// ActivityView is one line of a team's activity.
type ActivityView struct {
	At   int64  `json:"at"`  // unix seconds
	Who  string `json:"who"` // address, "" if this computer doesn't know it
	Me   bool   `json:"me"`
	Do   string `json:"do"`   // add, change, delete; or the type of a team log record
	Kind string `json:"kind"` // host, snippet or tunnel; "" for team log records
	Name string `json:"name"` // of the record or the team
	Old  string `json:"old"`
	// Fields are the names of the fields a change changed.
	Fields []string `json:"fields"`
	Count  int      `json:"count"`
	Vault  string   `json:"vault"`  // name of the vault, "" if there is none or it's gone
	Member string   `json:"member"` // whom a team log record is about
	Role   string   `json:"role"`
}

// activityShown is how many lines the page gets.
const activityShown = 500

// Activity returns what happened in a team, newest first: its signed log, and the changes in the vaults this account
// can read.
func (x *TeamService) Activity(teamID string) ([]ActivityView, error) {
	if err := applock.Guard(); err != nil {
		return nil, err
	}
	s := x.s
	s.mu.Lock()
	var in *teamInfo
	if s.now != nil {
		in = s.now.byID[teamID]
	}
	me := ""
	if s.session != nil {
		me = s.session.AccountID
	}
	s.mu.Unlock()
	if in == nil || in.team == nil || me == "" {
		return []ActivityView{}, nil
	}
	people, err := s.state.people(teamID)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	out := []ActivityView{}
	line := func(at int64, by string) ActivityView {
		return ActivityView{At: min(at, now), Who: people[by], Me: by == me, Fields: []string{}}
	}
	records, err := s.state.teamLog(teamID)
	if err != nil {
		return nil, err
	}
	admin := isAdmin(in.team.Members[me].Role)
	for _, raw := range records {
		var r e2e.TeamRecord // checked before it was stored
		if json.Unmarshal(raw.Body, &r) != nil {
			continue
		}
		if r.Vault != "" && !admin && in.team.Access(me, r.Vault) == e2e.AccessNone {
			continue
		}
		v := line(r.At, r.By)
		v.Do, v.Name, v.Vault, v.Member, v.Role = r.Type, r.Name, in.names[r.Vault], people[r.Account], string(r.Role)
		out = append(out, v)
	}
	oldest := time.Now().Add(-activityFor).Unix()
	for id, name := range in.names {
		items, err := s.state.vault(id).activity()
		if err != nil {
			return nil, err
		}
		for _, a := range items {
			for _, ev := range a.Events {
				if ev.At < oldest {
					continue
				}
				v := line(ev.At, a.By)
				v.Do, v.Kind, v.Name, v.Old, v.Count, v.Vault = ev.Do, ev.Kind, ev.Name, ev.Old, ev.Count, name
				v.Fields = append(v.Fields, ev.Fields...)
				out = append(out, v)
			}
		}
	}
	slices.Reverse(out) // of the same second, the later one first
	slices.SortStableFunc(out, func(a, b ActivityView) int { return cmp.Compare(b.At, a.At) })
	return out[:min(len(out), activityShown)], nil
}
