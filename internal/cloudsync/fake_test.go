package cloudsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// fakeServer follows the sync API rules of the real service (tuxshell-sync) closely enough for client tests:
// hashed auth keys, opaque blobs, If-Match versions, seq cursors and pages. It pages after 2 items to exercise
// "more".
type fakeServer struct {
	mu       sync.Mutex
	accounts map[string]*fakeAccount // by email
	sessions map[string]string       // token → email
	vaults   map[string]*fakeVault
	blobs    []string // every blob received, to check nothing readable arrives
	// beforePut, when set, runs once (unlocked) before the next item write: another computer writing in between.
	beforePut func()
	conflicts int
	tokens    int
	// requireVerify makes new accounts start unverified, with the code in fakeAccount.code (otherwise they are
	// verified at once, as most tests don't care).
	requireVerify bool
	codesSent     int
	shared        map[string]bool // vaults every account may use, besides its own
	// lieVersion makes item writes answer a version other than the one written.
	lieVersion bool
	// stuckCursor makes the change list say "more" without moving the cursor.
	stuckCursor bool
	// failLogins makes that many logins fail with 503.
	failLogins int
	// noBatch makes the server answer 404 to batch writes, like a server from before they existed.
	noBatch bool
	puts    int // single item writes
	batches int // batch writes

	// Added addresses (address → account), the one being added with its code; noEmails: a server without them.
	emails          map[string]string
	adding, addCode string
	noEmails        bool

	teams map[string]*fakeTeam // see fake_teams_test.go
	// hideTeams leaves out the teams an account is in; oldLog cuts that many records off their logs.
	hideTeams bool
	oldLog    int
	// onRotate, when set, runs (unlocked) before every request of a key change; an answer stops the request with
	// that error code. "lost" carries it out and loses the answer.
	onRotate  func(step string) string
	rotations map[string]*fakeRotation // by vault and account
}

type fakeAccount struct {
	id, authHash, pubEnc, pubSig, priv, vaultID, wrapped, sig string
	kdf                                                       json.RawMessage
	verified                                                  bool
	code, resetCode                                           string
}

type fakeItem struct {
	version, keyGen uint64
	data            string
	deleted         bool
	seq             int64
}

type fakeVault struct {
	seq   int64
	items map[string]*fakeItem
	head  string
	heads int // heads stored
}

func newFake(t *testing.T) (*fakeServer, *httptest.Server) {
	f := &fakeServer{accounts: map[string]*fakeAccount{}, sessions: map[string]string{}, vaults: map[string]*fakeVault{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func hexHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func fail(w http.ResponseWriter, status int, code string) {
	reply(w, status, map[string]string{"error": code})
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	if hook := f.beforePut; hook != nil && (r.Method == http.MethodPut || (r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/items"))) {
		f.beforePut = nil
		f.mu.Unlock()
		hook()
		f.mu.Lock()
	}
	if hook := f.onRotate; hook != nil && strings.Contains(r.URL.Path, "/rotate") {
		step := "upload"
		if strings.HasSuffix(r.URL.Path, "/commit") {
			step = "commit"
		}
		f.mu.Unlock()
		code := hook(step)
		f.mu.Lock()
		if code == "lost" {
			w = lostAnswer{httptest.NewRecorder(), w}
			defer fail(w.(lostAnswer).real, 500, "lost")
		} else if code != "" {
			defer f.mu.Unlock()
			fail(w, 409, code)
			return
		}
	}
	defer f.mu.Unlock()
	var body map[string]json.RawMessage
	_ = json.NewDecoder(r.Body).Decode(&body)
	str := func(k string) string {
		var s string
		_ = json.Unmarshal(body[k], &s)
		return s
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/prelogin":
		if a, ok := f.accounts[str("email")]; ok {
			reply(w, 200, map[string]any{"kdf": a.kdf})
			return
		}
		reply(w, 200, map[string]any{"kdf": map[string]any{"alg": "argon2id", "v": 1, "m": 65536, "t": 3, "p": 4}})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/signup":
		if _, ok := f.accounts[str("email")]; ok {
			fail(w, 409, "email_taken")
			return
		}
		a := &fakeAccount{id: "account" + strconv.Itoa(len(f.accounts)), authHash: hexHash(str("authKey")), kdf: body["kdf"],
			pubEnc: str("pubEnc"), pubSig: str("pubSig"), priv: str("privateKeys"), vaultID: str("vaultId"), wrapped: str("personalVaultKey"), sig: str("personalVaultKeySig")}
		f.accounts[str("email")] = a
		f.vaults[a.vaultID] = &fakeVault{items: map[string]*fakeItem{}}
		f.blobs = append(f.blobs, a.priv, a.wrapped)
		a.verified = !f.requireVerify
		if !a.verified {
			f.codesSent++
			a.code = fmt.Sprintf("%06d", 100000+f.codesSent)
		}
		reply(w, 201, map[string]any{"accountId": a.id, "vaultId": a.vaultID, "emailSent": true})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/login" && f.failLogins > 0:
		f.failLogins--
		fail(w, 503, "unavailable")
	case r.Method == http.MethodPost && r.URL.Path == "/v1/login":
		a, ok := f.accounts[str("email")]
		if !ok || a.authHash != hexHash(str("authKey")) {
			fail(w, 401, "bad_login")
			return
		}
		f.tokens++
		token := strings.Repeat("t", 40) + strconv.Itoa(f.tokens+100)
		f.sessions[token] = str("email")
		reply(w, 200, map[string]any{"token": token, "expiresAt": 1, "accountId": a.id, "pubEnc": a.pubEnc, "pubSig": a.pubSig,
			"privateKeys": a.priv, "emailVerified": a.verified, "vaults": []map[string]any{{"id": a.vaultID, "kind": "personal", "keyGen": 1, "wrapped": a.wrapped, "sig": a.sig}}})
	case r.Method == http.MethodPost && (r.URL.Path == "/v1/account/password" || r.URL.Path == "/v1/account/password/reset"):
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		email, ok := f.sessions[token]
		if !ok {
			fail(w, 401, "no_session")
			return
		}
		a := f.accounts[email]
		if a.authHash != hexHash(str("authKey")) {
			fail(w, 401, "bad_login")
			return
		}
		if strings.HasSuffix(r.URL.Path, "/reset") {
			if a.resetCode == "" || str("code") != a.resetCode {
				fail(w, 400, "bad_code")
				return
			}
			a.resetCode = ""
		}
		a.authHash, a.kdf, a.priv = hexHash(str("newAuthKey")), body["kdf"], str("privateKeys")
		f.blobs = append(f.blobs, a.priv)
		for t, e := range f.sessions {
			if e == email && t != token {
				delete(f.sessions, t)
			}
		}
		reply(w, 204, nil)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/account/password/code":
		email, ok := f.sessions[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if !ok {
			fail(w, 401, "no_session")
			return
		}
		f.codesSent++
		f.accounts[email].resetCode = fmt.Sprintf("%06d", 100000+f.codesSent)
		reply(w, 204, nil)
	case r.Method == http.MethodPost && (r.URL.Path == "/v1/account/verify" || r.URL.Path == "/v1/account/verify/resend"):
		email, ok := f.sessions[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if !ok {
			fail(w, 401, "no_session")
			return
		}
		a := f.accounts[email]
		switch {
		case a.verified:
		case strings.HasSuffix(r.URL.Path, "/resend"):
			f.codesSent++
			a.code = fmt.Sprintf("%06d", 100000+f.codesSent)
		case str("code") != a.code:
			fail(w, 400, "bad_code")
			return
		default:
			a.verified, a.code = true, ""
		}
		reply(w, 204, nil)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/account/delete":
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		email, ok := f.sessions[token]
		if !ok {
			fail(w, 401, "no_session")
			return
		}
		a := f.accounts[email]
		if a.authHash != hexHash(str("authKey")) {
			fail(w, 401, "bad_login")
			return
		}
		delete(f.accounts, email)
		delete(f.vaults, a.vaultID)
		for t, e := range f.sessions {
			if e == email {
				delete(f.sessions, t)
			}
		}
		reply(w, 204, nil)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/logout":
		delete(f.sessions, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		reply(w, 204, nil)
	case strings.HasPrefix(r.URL.Path, "/v1/account/emails") && !f.noEmails:
		email, ok := f.sessions[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if !ok {
			fail(w, 401, "no_session")
			return
		}
		f.serveEmails(w, r, email, str)
	case strings.HasPrefix(r.URL.Path, "/v1/teams") || strings.HasPrefix(r.URL.Path, "/v1/invites"):
		email, ok := f.sessions[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if !ok {
			fail(w, 401, "no_session")
			return
		}
		f.serveTeams(w, r, f.accounts[email].id, body)
	case strings.HasPrefix(r.URL.Path, "/v1/vaults/"):
		email, ok := f.sessions[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if !ok {
			fail(w, 401, "no_session")
			return
		}
		if !f.accounts[email].verified {
			fail(w, 403, "email_unverified")
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/vaults/"), "/")
		v, ok := f.vaults[parts[0]]
		access := f.teamAccess(f.accounts[email].id, parts[0])
		if !ok || (f.accounts[email].vaultID != parts[0] && !f.shared[parts[0]] && access == e2e.AccessNone) {
			fail(w, 404, "no_vault")
			return
		}
		if access == e2e.AccessRead && r.Method != http.MethodGet {
			fail(w, 403, "read_only")
			return
		}
		if r.Method == http.MethodGet && len(parts) == 2 && parts[1] == "changes" {
			since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
			var ids []string
			for id, it := range v.items {
				if it.seq > since {
					ids = append(ids, id)
				}
			}
			sort.Slice(ids, func(i, j int) bool { return v.items[ids[i]].seq < v.items[ids[j]].seq })
			more := len(ids) > 2
			if more {
				ids = ids[:2]
			}
			out := []map[string]any{}
			cursor := since
			for _, id := range ids {
				it := v.items[id]
				m := map[string]any{"id": id, "version": it.version, "seq": it.seq, "data": it.data, "keyGen": it.keyGen, "deleted": it.deleted}
				out = append(out, m)
				cursor = it.seq
			}
			if f.stuckCursor {
				cursor, more = since, true
			}
			reply(w, 200, map[string]any{"items": out, "cursor": cursor, "more": more, "head": v.head})
			return
		}
		if r.Method == http.MethodPost && parts[1] == "rotate" {
			f.serveRotate(w, f.accounts[email].id, parts[0], len(parts) == 3, body)
			return
		}
		if access != e2e.AccessNone && (r.Method == http.MethodPost || parts[1] == "items") {
			var gen uint64
			_ = json.Unmarshal(body["keyGen"], &gen)
			if gen != f.keyGen(parts[0]) {
				fail(w, 409, "stale_key_gen")
				return
			}
		}
		if r.Method == http.MethodPut && len(parts) == 3 && parts[1] == "items" {
			expected, err := strconv.ParseUint(r.Header.Get("If-Match"), 10, 64)
			if err != nil {
				fail(w, 428, "if_match_required")
				return
			}
			if str("data") == "" { // a deletion is a sealed tombstone too
				fail(w, 400, "missing_data")
				return
			}
			var keyGen uint64
			_ = json.Unmarshal(body["keyGen"], &keyGen)
			f.puts++
			ver, code := f.write(v, parts[2], expected, keyGen, str("data"), string(body["deleted"]) == "true")
			if code != "" {
				fail(w, 409, code)
				return
			}
			reply(w, 200, map[string]any{"id": parts[2], "version": ver})
			return
		}
		if r.Method == http.MethodPut && len(parts) == 2 && parts[1] == "head" {
			var seq int64
			_ = json.Unmarshal(body["seq"], &seq)
			if str("head") == "" {
				fail(w, 400, "missing_head")
				return
			}
			if seq != v.seq {
				fail(w, 409, "head_stale")
				return
			}
			v.head = str("head")
			v.heads++
			w.WriteHeader(204)
			return
		}
		if r.Method == http.MethodPost && len(parts) == 2 && parts[1] == "items" && !f.noBatch {
			var keyGen uint64
			_ = json.Unmarshal(body["keyGen"], &keyGen)
			var items []struct {
				ID       string `json:"id"`
				Expected uint64 `json:"expected"`
				Data     string `json:"data"`
				Deleted  bool   `json:"deleted"`
			}
			_ = json.Unmarshal(body["items"], &items)
			if len(items) == 0 || len(items) > 40 {
				fail(w, 400, "bad_items")
				return
			}
			f.batches++
			results := []map[string]any{}
			for _, it := range items {
				if it.Data == "" {
					fail(w, 400, "missing_data")
					return
				}
				ver, code := f.write(v, it.ID, it.Expected, keyGen, it.Data, it.Deleted)
				if code != "" {
					results = append(results, map[string]any{"id": it.ID, "error": code})
				} else {
					results = append(results, map[string]any{"id": it.ID, "version": ver})
				}
			}
			reply(w, 200, map[string]any{"results": results})
			return
		}
		fail(w, 404, "not_found")
	default:
		fail(w, 404, "not_found")
	}
}

// write stores one item like the real server and returns the version to report, or an error code.
func (f *fakeServer) write(v *fakeVault, id string, expected, keyGen uint64, data string, deleted bool) (uint64, string) {
	it, exists := v.items[id]
	if (expected == 0 && exists) || (expected > 0 && (!exists || it.version != expected)) {
		f.conflicts++
		return 0, "version_conflict"
	}
	v.seq++
	n := &fakeItem{version: expected + 1, keyGen: keyGen, data: data, deleted: deleted, seq: v.seq}
	v.items[id] = n
	f.blobs = append(f.blobs, n.data)
	if f.lieVersion {
		return n.version + 1000, ""
	}
	return n.version, ""
}
