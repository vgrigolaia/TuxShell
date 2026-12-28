package cloudsync

import (
	"encoding/json"
	"net/http"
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
}

func (f *fakeServer) accountByID(id string) (email string, a *fakeAccount) {
	for e, a := range f.accounts {
		if a.id == id {
			return e, a
		}
	}
	return "", nil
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
	email, _ := f.accountByID(me)
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")[1:]
	switch {
	case parts[0] == "invites":
		raw, _ := b64.DecodeString(str("id"))
		for id, t := range f.teams {
			inv := t.invites[hexHash(string(raw))]
			if inv == nil {
				continue
			}
			if inv.Email != email {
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
			}{me, email, a.pubEnc, a.pubSig, str("mac")}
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
			if _, ok := t.team.Members[me]; !ok || f.hideTeams {
				continue
			}
			members, vaults := []any{}, []any{}
			for a := range t.team.Members {
				e, _ := f.accountByID(a)
				members = append(members, map[string]any{"account": a, "email": e})
			}
			for v, keys := range t.keys {
				if k := keys[me]; k != "" {
					vaults = append(vaults, map[string]any{"id": v, "keyGen": t.team.Vaults[v].KeyGen, "wrapped": k})
				}
			}
			teams = append(teams, map[string]any{"id": id, "name": t.team.Name, "logLen": len(t.log) - f.oldLog, "members": members, "vaults": vaults})
		}
		reply(w, 200, map[string]any{"teams": teams, "left": left, "waiting": waiting})
	case len(parts) == 1:
		var first e2e.TeamRecord
		_ = json.Unmarshal(rec.Body, &first)
		id := e2eTeamID(rec)
		t, err := e2e.ReplayTeam(id, []e2e.SignedRecord{rec})
		if err != nil || first.By != me {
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
		if _, in := t.team.Members[me]; !in {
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
			if _, in := next.Members[a]; !in {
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
