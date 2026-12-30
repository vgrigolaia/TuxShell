package cloudsync

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// The team routes of the fake server. The real one checks the log with its own copy of the rules; here e2e does.

type fakeTeam struct {
	team    *e2e.Team
	log     []e2e.SignedRecord
	left    map[string]uint64            // account → record that removed them
	keys    map[string]map[string]string // vault → account → wrapped
	invites map[string]*inviteReply
	offer   *teamOffer
}

func (f *fakeServer) accountByID(id string) (email string, a *fakeAccount) {
	for e, a := range f.accounts {
		if a.id == id {
			return e, a
		}
	}
	return "", nil
}

// emailsOf are the addresses of an account, its own first.
func (f *fakeServer) emailsOf(id string) []string {
	own, _ := f.accountByID(id)
	out := []string{own}
	for e, a := range f.emails {
		if a == id {
			out = append(out, e)
		}
	}
	return out
}

// emailIn is the address a member uses in a team.
func (f *fakeServer) emailIn(t *fakeTeam, id string) string {
	for _, e := range f.emailsOf(id) {
		if t.team.Members[id].HasEmail(e) {
			return e
		}
	}
	return ""
}

func (f *fakeServer) serveEmails(w http.ResponseWriter, r *http.Request, own string, str func(string) string) {
	me := f.accounts[own].id
	email := strings.ToLower(str("email"))
	switch strings.TrimPrefix(r.URL.Path, "/v1/account/emails") {
	case "":
		if r.Method == http.MethodGet {
			reply(w, 200, map[string]any{"emails": f.emailsOf(me)[1:], "adding": f.adding})
			return
		}
		if slices.Contains(f.emailsOf(me), email) {
			fail(w, 409, "already_added")
			return
		}
		f.adding, f.addCode = email, "204816"
	case "/verify":
		if f.adding == "" || str("code") != f.addCode {
			fail(w, 400, "bad_code")
			return
		}
		if f.emails == nil {
			f.emails = map[string]string{}
		}
		f.emails[f.adding], f.adding = me, ""
	case "/remove":
		for _, t := range f.teams {
			if _, in := t.team.Members[me]; in && f.emailIn(t, me) == email {
				fail(w, 409, "email_in_team")
				return
			}
		}
		delete(f.emails, email)
	}
	reply(w, 204, nil)
}

// teamAccess is what an account may do in a team vault.
func (f *fakeServer) teamAccess(account, vaultID string) e2e.Access {
	for _, t := range f.teams {
		if a := t.team.Access(account, vaultID); a != e2e.AccessNone {
			return a
		}
	}
	return e2e.AccessNone
}

func (f *fakeServer) serveTeams(w http.ResponseWriter, r *http.Request, me string, body map[string]json.RawMessage) {
	str := func(k string) (s string) { _ = json.Unmarshal(body[k], &s); return s }
	var rec e2e.SignedRecord
	_ = json.Unmarshal(body["record"], &rec)
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")[1:]
	switch {
	case parts[0] == "invites":
		raw, _ := b64.DecodeString(str("id"))
		for id, t := range f.teams {
			inv := t.invites[hexHash(string(raw))]
			if inv == nil {
				continue
			}
			var macs map[string]string
			_ = json.Unmarshal(body["macs"], &macs)
			if !slices.Contains(f.emailsOf(me), inv.Email) || macs[inv.Email] == "" {
				fail(w, 403, "other_email")
				return
			}
			_, a := f.accountByID(me)
			inv.Request = &struct {
				Account string `json:"account"`
				Email   string `json:"email"`
				EncKey  string `json:"encKey"`
				SigKey  string `json:"sigKey"`
				MAC     string `json:"mac"`
			}{me, inv.Email, a.pubEnc, a.pubSig, macs[inv.Email]}
			reply(w, 200, map[string]string{"teamId": id, "name": t.team.Name})
			return
		}
		fail(w, 404, "no_invite")
	case len(parts) == 1 && r.Method == http.MethodGet:
		teams, left, waiting := []any{}, []any{}, []any{}
		for id, t := range f.teams {
			if seq, ok := t.left[me]; ok {
				left = append(left, map[string]any{"id": id, "logLen": seq})
			}
			for _, inv := range t.invites {
				if inv.Request != nil && inv.Request.Account == me {
					waiting = append(waiting, map[string]any{"id": id, "name": t.team.Name, "expiresAt": inv.ExpiresAt})
				}
			}
			if _, ok := t.team.Members[me]; !ok || f.hideTeams || t.team.Deleted {
				continue
			}
			members, vaults := []any{}, []any{}
			for a := range t.team.Members {
				members = append(members, map[string]any{"account": a, "email": f.emailIn(t, a)})
			}
			for v, keys := range t.keys {
				if _, ok := t.team.Vaults[v]; !ok {
					continue
				}
				if k := keys[me]; k != "" {
					vaults = append(vaults, map[string]any{"id": v, "keyGen": t.team.Vaults[v].KeyGen, "wrapped": k})
				}
			}
			teams = append(teams, map[string]any{"id": id, "name": t.team.Name, "logLen": len(t.log) - f.oldLog, "members": members, "vaults": vaults, "offer": t.offer})
		}
		reply(w, 200, map[string]any{"teams": teams, "left": left, "waiting": waiting})
	case len(parts) == 1:
		var first e2e.TeamRecord
		_ = json.Unmarshal(rec.Body, &first)
		id := e2eTeamID(rec)
		t, err := e2e.ReplayTeam(id, []e2e.SignedRecord{rec})
		if err != nil || first.By != me || f.emailIn(&fakeTeam{team: t}, me) == "" {
			fail(w, 400, "bad_record")
			return
		}
		if f.teams == nil {
			f.teams = map[string]*fakeTeam{}
		}
		f.teams[id] = &fakeTeam{team: t, log: []e2e.SignedRecord{rec}, left: map[string]uint64{}, keys: map[string]map[string]string{}, invites: map[string]*inviteReply{}}
		reply(w, 201, map[string]string{"id": id})
	case f.teams[parts[1]] == nil:
		fail(w, 404, "no_team")
	case parts[2] == "log" && r.Method == http.MethodGet:
		t := f.teams[parts[1]]
		since, _ := strconv.Atoi(r.URL.Query().Get("since"))
		end := len(t.log)
		if _, in := t.team.Members[me]; !in || t.team.Deleted {
			end = int(t.left[me])
		}
		page := t.log[min(since, end):end]
		more := len(page) > 2
		if more {
			page = page[:2]
		}
		reply(w, 200, map[string]any{"records": page, "more": more})
	case parts[2] == "log":
		t := f.teams[parts[1]]
		next, err := t.team.Apply(rec)
		if err != nil {
			fail(w, 409, "log_moved")
			return
		}
		var tr e2e.TeamRecord
		_ = json.Unmarshal(rec.Body, &tr)
		if tr.By != me {
			fail(w, 403, "not_allowed")
			return
		}
		if tr.Type == e2e.TeamTransfer {
			if t.offer == nil || !t.offer.Accepted || t.offer.Account != tr.Account {
				fail(w, 409, "no_consent")
				return
			}
			t.offer = nil
		}
		var keys []wrappedKey
		_ = json.Unmarshal(body["keys"], &keys)
		for v := range next.Vaults {
			for a := range next.Members {
				need := next.Access(a, v) != e2e.AccessNone && t.team.Access(a, v) == e2e.AccessNone
				if need != slices.ContainsFunc(keys, func(k wrappedKey) bool { return k.Vault == v && k.Account == a }) {
					fail(w, 400, "missing_keys")
					return
				}
			}
			if f.vaults[v] == nil {
				f.vaults[v] = &fakeVault{items: map[string]*fakeItem{}}
			}
		}
		for _, k := range keys {
			if t.keys[k.Vault] == nil {
				t.keys[k.Vault] = map[string]string{}
			}
			t.keys[k.Vault][k.Account] = k.Wrapped
		}
		for a := range t.team.Members {
			for v := range t.keys {
				if next.Access(a, v) == e2e.AccessNone {
					delete(t.keys[v], a)
				}
			}
			if _, in := next.Members[a]; !in || next.Deleted {
				t.left[a] = next.Seq()
			}
		}
		if tr.Type == e2e.TeamAddMember {
			delete(t.left, tr.Account)
			for id, inv := range t.invites {
				if inv.Request != nil && inv.Request.Account == tr.Account {
					delete(t.invites, id)
				}
			}
		}
		t.team, t.log = next, append(t.log, rec)
		reply(w, 200, map[string]any{"seq": next.Seq()})
	case parts[2] == "offer" && r.Method == http.MethodDelete:
		f.teams[parts[1]].offer = nil
		reply(w, 204, nil)
	case parts[2] == "offer" && len(parts) == 4:
		t := f.teams[parts[1]]
		if t.offer == nil || t.offer.Account != me {
			fail(w, 404, "no_offer")
			return
		}
		t.offer = &teamOffer{Account: me, Accepted: true, ExpiresAt: t.offer.ExpiresAt}
		reply(w, 204, nil)
	case parts[2] == "offer":
		f.teams[parts[1]].offer = &teamOffer{Account: str("account"), ExpiresAt: time.Now().Unix() + 3600}
		reply(w, 201, nil)
	case parts[2] == "invites" && r.Method == http.MethodGet:
		list := []inviteReply{}
		for _, inv := range f.teams[parts[1]].invites {
			v := *inv
			if v.Inviter != me {
				v.Sealed = ""
			}
			list = append(list, v)
		}
		reply(w, 200, map[string]any{"invites": list})
	case parts[2] == "invites" && r.Method == http.MethodPost:
		f.teams[parts[1]].invites[str("id")] = &inviteReply{ID: str("id"), Inviter: me, Email: str("email"), Sealed: str("sealed"), ExpiresAt: time.Now().Unix() + 3600}
		f.blobs = append(f.blobs, str("sealed"))
		reply(w, 201, nil)
	case parts[2] == "invites" && r.Method == http.MethodDelete:
		delete(f.teams[parts[1]].invites, parts[3])
		reply(w, 204, nil)
	default:
		fail(w, 404, "not_found")
	}
}

// lostAnswer swallows what the server answers.
type lostAnswer struct {
	*httptest.ResponseRecorder
	real http.ResponseWriter
}

type fakeRotation struct {
	attempt string
	items   map[string]rotatedItem
}

func (f *fakeServer) keyGen(vaultID string) uint64 {
	for _, t := range f.teams {
		if v, ok := t.team.Vaults[vaultID]; ok {
			return v.KeyGen
		}
	}
	return 0
}

// serveRotate is a key change, with the rules of the real service.
func (f *fakeServer) serveRotate(w http.ResponseWriter, me, vaultID string, commit bool, body map[string]json.RawMessage) {
	var t *fakeTeam
	for _, x := range f.teams {
		if _, ok := x.team.Vaults[vaultID]; ok {
			t = x
		}
	}
	if t == nil || t.team.Members[me].Role == e2e.RoleMember {
		fail(w, 403, "not_allowed")
		return
	}
	var attempt string
	_ = json.Unmarshal(body["attempt"], &attempt)
	v, key := f.vaults[vaultID], vaultID+" "+me
	if !commit {
		var gen uint64
		var items []rotatedItem
		_ = json.Unmarshal(body["keyGen"], &gen)
		_ = json.Unmarshal(body["items"], &items)
		if gen != f.keyGen(vaultID)+1 {
			fail(w, 409, "stale_key_gen")
			return
		}
		if len(items) == 0 || len(items) > 200 {
			fail(w, 400, "bad_items")
			return
		}
		if f.rotations == nil {
			f.rotations = map[string]*fakeRotation{}
		}
		rot := f.rotations[key]
		if rot == nil || rot.attempt != attempt {
			rot = &fakeRotation{attempt: attempt, items: map[string]rotatedItem{}}
			f.rotations[key] = rot
		}
		stored := 0
		for _, it := range items {
			if cur := v.items[it.ID]; cur != nil && cur.version == it.Base && cur.deleted == it.Deleted && len(it.Data) <= len(cur.data)+256 {
				rot.items[it.ID] = it
				f.blobs = append(f.blobs, it.Data)
				stored++
			}
		}
		reply(w, 200, map[string]any{"stored": stored})
		return
	}
	var seq int64
	var rec e2e.SignedRecord
	var keys []wrappedKey
	var head string
	_ = json.Unmarshal(body["seq"], &seq)
	_ = json.Unmarshal(body["record"], &rec)
	_ = json.Unmarshal(body["keys"], &keys)
	_ = json.Unmarshal(body["head"], &head)
	next, err := t.team.Apply(rec)
	if err != nil {
		fail(w, 409, "log_moved")
		return
	}
	wrapped := map[string]string{}
	for _, k := range keys {
		wrapped[k.Account] = k.Wrapped
	}
	for a := range next.Members {
		if (next.Access(a, vaultID) != e2e.AccessNone) != (wrapped[a] != "") {
			fail(w, 400, "missing_keys")
			return
		}
	}
	rot := f.rotations[key]
	behind := seq != v.seq
	var ids []string
	for id, it := range v.items {
		ids = append(ids, id)
		if rot == nil || rot.attempt != attempt || rot.items[id].Base != it.version || rot.items[id].Deleted != it.deleted {
			behind = true
		}
	}
	if behind {
		reply(w, 409, map[string]any{"error": "rotate_behind", "items": []string{}, "seq": v.seq})
		return
	}
	slices.Sort(ids)
	for _, id := range ids {
		v.seq++
		v.items[id] = &fakeItem{version: v.items[id].version + 1, keyGen: next.Vaults[vaultID].KeyGen, data: rot.items[id].Data, deleted: v.items[id].deleted, seq: v.seq}
	}
	v.head = head
	delete(f.rotations, key)
	t.keys[vaultID] = wrapped
	t.team, t.log = next, append(t.log, rec)
	reply(w, 200, map[string]any{"logSeq": next.Seq(), "seq": v.seq})
}

func (f *fakeServer) rotating(hook func(step string) string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onRotate = hook
}
