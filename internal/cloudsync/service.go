package cloudsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/vgrigolaia/tuxshell/internal/applock"
	"github.com/vgrigolaia/tuxshell/internal/e2e"
	"github.com/vgrigolaia/tuxshell/internal/hosts"
	"github.com/vgrigolaia/tuxshell/internal/secrets"
)

// Events sent to the frontend.
const (
	EventStatus  = "sync:status"  // data: Status
	EventChanged = "sync:changed" // hosts or snippets changed here; reload them
	// EventProgress comes a few times a second while records go up or down. data: Progress
	EventProgress = "sync:progress"
)

const (
	keyringService = "TuxShell"
	syncEvery      = 3 * time.Minute
	afterEdit      = 3 * time.Second
	focusEvery     = time.Minute // the shortest time from one sync to the next because the window got the focus
	progressEvery  = 100 * time.Millisecond
	minPassword    = 10
)

// Status is what the frontend shows. It never holds a key, token or the Secret Key.
type Status struct {
	SignedIn  bool   `json:"signedIn"`
	Email     string `json:"email"`
	Server    string `json:"server"`
	Syncing   bool   `json:"syncing"`
	LastSync  int64  `json:"lastSync"` // unix milliseconds, 0 = not yet
	LastError string `json:"lastError"`
	// Sent and Received count the records the last sync wrote to the service and changed here, in every vault.
	Sent     int `json:"sent"`
	Received int `json:"received"`
	// KitPending is true after sign-up until the Emergency Kit was saved.
	KitPending bool `json:"kitPending"`
	// NeedsPassword is true when the saved sign-in stopped working (the password was changed on another computer):
	// sync waits until the user types the new password (SignInAgain).
	NeedsPassword bool `json:"needsPassword"`
	// NeedsVerify is true until the code from the verification email was typed (VerifyEmail); the service keeps
	// the vault closed until then. CodeNotSent: the service couldn't send that email (offer Send again).
	NeedsVerify bool `json:"needsVerify"`
	CodeNotSent bool `json:"codeNotSent"`
	// DeleteKind and DeleteCount: sync stopped before deleting DeleteCount records of DeleteKind on every computer
	// (more than half of them went missing here). The user picks ConfirmDeletions or RestoreDeleted.
	DeleteKind  string `json:"deleteKind"`
	DeleteCount int    `json:"deleteCount"`
	// SignUpKey: the account was made but signing in failed; the new Secret Key is kept for the next SignIn (empty
	// key) until TuxShell closes.
	SignUpKey bool `json:"signUpKey"`
}

// savedAccount is the keyring entry that keeps this computer signed in. It holds the derived keys, not the password:
// the system keyring (unlocked with the desktop login) protects it, like the saved host passwords.
type savedAccount struct {
	Server    string `json:"server"`
	Email     string `json:"email"`
	SecretKey string `json:"secretKey"`
	AuthKey   []byte `json:"authKey"`
	UnlockKey []byte `json:"unlockKey"`
}

// Service is bound to the frontend (Home → Sync & Teams).
type Service struct {
	local      Local
	state      *State
	kr         secrets.Keyring
	entry      string
	emit       func(name string, data any)
	saveDialog func(filename string) (string, error)
	openDialog func() (string, error)
	open       func(path string) error

	mu      sync.Mutex
	st      Status
	saved   *savedAccount
	client  *Client
	session *Session
	kitKey  *e2e.SecretKey // loaded from an Emergency Kit file for the next sign-in; never sent to the frontend
	// signUpKey: kitKey is the new account's key (sign-in failed right after sign-up); its kit isn't saved yet.
	signUpKey bool
	// allowDeletes has the vaults whose next sync may delete what the user confirmed (allowDeletions).
	allowDeletes map[string]bool
	teamStatus   map[string]vaultStatus // by vault id
	// teams lists the team vaults of a session (loadTeams, or a test's). nil: only the personal vault syncs.
	teams     func(context.Context, *Client, *Session) ([]vaultSync, error)
	teamStore *hosts.TeamStore
	now       *teamsNow // what loadTeams found last, nil before
	// safetyCodes of joins made since the start, by team id.
	safetyCodes map[string]string
	gone        []string // names of teams this account isn't in anymore, noticed since the start
	teamsErr    string   // why the list of teams couldn't be read, as text for the UI
	// Only with syncMu held:
	logs         map[string]*e2e.Team // checked logs by team id
	keyTried     map[string]time.Time // when this computer last tried to change a vault's key by itself
	teamsChanged bool                 // vaults came, went or changed their name since the last round
	progressAt   time.Time            // of the last EventProgress

	lastRun time.Time // when the last sync began; with mu

	syncMu sync.Mutex // one sync at a time
	kick   chan struct{}
	// bg counts the syncs started in the background after signing in or verifying (tests wait for them).
	bg sync.WaitGroup
}

// UseTeams turns teams on, with the file for their hosts. A function, not a method, so it isn't bound to the frontend.
func UseTeams(s *Service, store *hosts.TeamStore) {
	s.teamStore, s.teams = store, s.loadTeams
}

// background runs a sync without blocking the caller.
func (s *Service) background(ctx context.Context) {
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		_ = s.run(context.WithoutCancel(ctx))
	}()
}

// NewService makes the sync service. dataDir tells installs apart (each data folder is its own sign-in);
// saveDialog asks where to save the Emergency Kit, openDialog picks a saved one, open shows it.
func NewService(local Local, state *State, kr secrets.Keyring, dataDir string, emit func(string, any),
	saveDialog func(string) (string, error), openDialog func() (string, error), open func(string) error) *Service {
	h := sha256.Sum256([]byte(dataDir))
	return &Service{local: local, state: state, kr: kr, entry: "sync-account:" + hex.EncodeToString(h[:6]),
		emit: emit, saveDialog: saveDialog, openDialog: openDialog, open: open, kick: make(chan struct{}, 1)}
}

// Start loads a saved sign-in and runs the background sync until ctx ends. Call it once. A function, not a method,
// so the frontend can't start a second loop.
func Start(ctx context.Context, s *Service) {
	if raw, err := s.kr.Get(keyringService, s.entry); err == nil {
		var a savedAccount
		if json.Unmarshal([]byte(raw), &a) == nil && a.Email != "" {
			s.mu.Lock()
			s.saved = &a
			s.st = Status{SignedIn: true, Email: a.Email, Server: a.Server}
			s.mu.Unlock()
		}
	}
	go s.loop(ctx)
}

// LocalChanged tells the service that hosts or snippets changed here (hosts.Store.OnChange). It's a function, not a
// method, so it isn't bound to the frontend.
func LocalChanged(s *Service) {
	s.mu.Lock()
	busy := s.st.Syncing || !s.st.SignedIn
	s.mu.Unlock()
	if busy {
		return // our own writes during a sync, or sync is off
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Service) loop(ctx context.Context) {
	tick := time.NewTicker(syncEvery)
	defer tick.Stop()
	soon := time.NewTimer(time.Second) // first sync shortly after start
	defer soon.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			_ = s.run(ctx)
		case <-soon.C:
			_ = s.run(ctx)
		case <-s.kick:
			soon.Reset(afterEdit)
		}
	}
}

// Status returns the current state.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

func (s *Service) update(f func(*Status)) {
	s.mu.Lock()
	f(&s.st)
	st := s.st
	s.mu.Unlock()
	s.emit(EventStatus, st)
}

// checkServer allows https, and plain http only on this computer (a test server).
func checkServer(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return DefaultURL, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("the server address should look like https://sync.example.com")
	}
	host := u.Hostname()
	local := host == "localhost" || net.ParseIP(host).IsLoopback()
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", errors.New("the server address must start with https:// (http:// only for a test server on this computer)")
	}
	return u.Scheme + "://" + u.Host, nil
}

func checkAccount(email, password string) error {
	at := strings.LastIndex(email, "@")
	if at < 1 || at == len(email)-1 || strings.ContainsAny(email, " \t\n") {
		return errors.New("enter a valid email address")
	}
	if utf8.RuneCountInString(password) < minPassword {
		return fmt.Errorf("the password needs at least %d characters", minPassword)
	}
	return nil
}

const wrongLoginText = "The email, password or Secret Key is wrong."

const verifyText = "Type the code from the email we sent to finish setting up sync."

// friendly turns errors into text for the UI.
func friendly(err error) string {
	var a *APIError
	var n net.Error
	var md *MassDeleteError
	var dm *DamagedError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrWrongLogin):
		return wrongLoginText
	case errors.Is(err, ErrWrongPassword):
		return "The password is wrong."
	case errors.As(err, &md):
		return fmt.Sprintf("%d %s were deleted on this computer. Sync is waiting for you before deleting them on your other computers.",
			md.Count, kindLabel(md.Kind))
	case errors.As(err, &dm) && dm.Count == 1:
		return "One record in this vault is damaged and was left out. Everything else is synced. If somebody did this on purpose, an admin can remove them and change the vault's key."
	case errors.As(err, &dm):
		return fmt.Sprintf("%d records in this vault are damaged and were left out. Everything else is synced. If somebody did this on purpose, an admin can remove them and change the vault's key.", dm.Count)
	case errors.Is(err, ErrRollback):
		return "The sync service sent an older copy of your synced data than this computer has already seen, so sync stopped to keep your hosts safe. Your hosts here are unchanged."
	case errors.Is(err, ErrServerData):
		return "The sync service sent data that doesn't check out, so sync stopped to keep your hosts safe. Try again later."
	case IsCode(err, "email_unverified"):
		return verifyText
	case IsCode(err, "bad_code"):
		return "That code is wrong. Use the code from the newest email."
	case IsCode(err, "code_expired"):
		return "That code has expired. Press Send again for a new one."
	case IsCode(err, "email_unavailable"):
		return "Couldn't send the email right now. Try Send again in a minute."
	case IsCode(err, "too_many_requests"):
		return "Too many attempts. Wait a minute and try again."
	case IsCode(err, "email_taken"):
		return "An account with this email already exists. Sign in instead."
	case IsCode(err, "verify_locked"):
		return "Too many codes were sent or typed for this sign-up. Sign out and create the account again."
	case IsCode(err, "email_limit"):
		return "No more emails can be sent to this address today. Try again tomorrow."
	case errors.Is(err, e2e.ErrTeamNewer):
		return "Someone uses a newer TuxShell in this team. Update TuxShell to go on."
	case errors.Is(err, e2e.ErrInvite):
		return "This invite code or request doesn't check out. Ask for a new invite."
	case IsCode(err, "no_invite"):
		return "This invite doesn't exist anymore: it was used, cancelled or has expired. Ask for a new one."
	case IsCode(err, "other_email"):
		return "This invite is for another email address. If it's yours too, add it under Account, then use the code again."
	case IsCode(err, "bad_email"):
		return "That isn't an email address."
	case IsCode(err, "already_added"):
		return "This address is already on your account."
	case IsCode(err, "too_many_emails"):
		return "Your account has as many addresses as it can have. Remove one first."
	case IsCode(err, "email_is_account"):
		return "This address has its own TuxShell account, so it can't be added to this one."
	case IsCode(err, "email_in_team"):
		return "A team knows you by this address. Leave that team first."
	case IsCode(err, "already_member"):
		return "You are already in this team."
	case IsCode(err, "not_allowed"), IsCode(err, "read_only"):
		return "You don't have the right to do this in the team."
	case IsCode(err, "too_many_teams"):
		return "You own as many teams as an account can have, or deleted too many lately."
	case IsCode(err, "too_many_members"):
		return "The team has as many members as it can have."
	case IsCode(err, "too_many_vaults"):
		return "The team has as many vaults as it can have."
	case IsCode(err, "too_many_invites"):
		return "The team has too many open invites. Cancel some first."
	case IsCode(err, "owns_team"):
		return "You own a team. Hand it over or delete it first."
	case IsCode(err, "in_team"):
		return "You are in a team. Leave it first."
	case IsCode(err, "owner_has_too_many_teams"):
		return "This person already owns as many teams, or as much in them, as an account can have."
	case IsCode(err, "no_consent"):
		return "This person has to agree to it first."
	case IsCode(err, "not_an_admin"):
		return "Make this person an admin first."
	case IsCode(err, "no_offer"):
		return "The offer was taken back or has expired."
	case IsCode(err, "no_team"), IsCode(err, "no_vault"):
		return "This isn't available to you anymore."
	case IsCode(err, "log_moved"), IsCode(err, "changed_meanwhile"), IsCode(err, "rotate_behind"), IsCode(err, "stale_key_gen"):
		return "Others are changing the team right now. Try again in a moment."
	case IsCode(err, "vault_full"):
		return "Your synced data reached the sync service's size limit. Delete hosts or snippets you don't need."
	case errors.As(err, &a):
		return "The sync service answered: " + a.Error()
	case errors.As(err, &n), strings.Contains(err.Error(), "connection refused"), strings.Contains(err.Error(), "no such host"):
		return "Can't reach the sync service. Check the connection and the server address."
	}
	return err.Error()
}

// kindLabel names a kind of synced record for the UI.
func kindLabel(kind string) string {
	switch kind {
	case KindHost:
		return "hosts"
	case KindSnippet:
		return "snippets"
	case KindTunnel:
		return "tunnels"
	case KindLayout:
		return "saved layouts"
	case KindProfile:
		return "terminal profiles"
	case KindTheme:
		return "imported themes"
	case KindTeam:
		return "teams"
	}
	return kind + " records"
}

// SignUp makes an account, signs this computer in and asks for the Emergency Kit next.
func (s *Service) SignUp(ctx context.Context, server, email, password string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	server, err := checkServer(server)
	if err != nil {
		return err
	}
	email = normEmail(email)
	if err := checkAccount(email, password); err != nil {
		return err
	}
	c := NewClient(server)
	sk, sent, err := signUp(ctx, c, email, password)
	if err != nil {
		return errors.New(friendly(err))
	}
	if err := s.signIn(ctx, c, server, email, password, sk); err != nil {
		// The account exists now: keep its Secret Key, so Sign in works without it (the kit isn't saved yet).
		s.mu.Lock()
		s.kitKey, s.signUpKey = &sk, true
		s.mu.Unlock()
		s.update(func(st *Status) { st.SignUpKey = true })
		return fmt.Errorf("the account was made, but signing in failed: %s Press Sign in to try again (TuxShell keeps the new Secret Key until it closes)",
			strings.TrimSpace(err.Error()))
	}
	s.update(func(st *Status) { st.KitPending, st.CodeNotSent = true, !sent })
	return nil
}

// SignIn signs this computer in to an existing account. The Secret Key is as typed (dashes and case don't matter);
// empty uses the one loaded with LoadEmergencyKit.
func (s *Service) SignIn(ctx context.Context, server, email, password, secretKey string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	server, err := checkServer(server)
	if err != nil {
		return err
	}
	var sk e2e.SecretKey
	fromSignUp := false
	if strings.TrimSpace(secretKey) == "" {
		s.mu.Lock()
		k := s.kitKey
		fromSignUp = s.signUpKey
		s.mu.Unlock()
		if k == nil {
			return errors.New("type the Secret Key or load your Emergency Kit")
		}
		sk = *k
	} else if sk, err = e2e.ParseSecretKey(secretKey); err != nil {
		return err
	}
	if err := s.signIn(ctx, NewClient(server), server, normEmail(email), password, sk); err != nil {
		return err
	}
	s.ForgetEmergencyKit()
	if fromSignUp {
		s.update(func(st *Status) { st.KitPending = true })
	}
	return nil
}

// LoadEmergencyKit asks for a saved Emergency Kit (or a text file with the Secret Key in it) and keeps the key for
// the next SignIn. Only the file name, email and server are returned; File is "" if the dialog was cancelled.
func (s *Service) LoadEmergencyKit() (KitInfo, error) {
	if err := applock.Guard(); err != nil {
		return KitInfo{}, err
	}
	path, err := s.openDialog()
	if err != nil || path == "" {
		return KitInfo{}, err
	}
	sk, info, err := readKit(path)
	if err != nil {
		return KitInfo{}, err
	}
	s.mu.Lock()
	s.kitKey = &sk
	s.mu.Unlock()
	return info, nil
}

// ForgetEmergencyKit drops a Secret Key loaded with LoadEmergencyKit.
func (s *Service) ForgetEmergencyKit() {
	if applock.Locked() {
		return
	}
	s.mu.Lock()
	had := s.signUpKey
	s.kitKey, s.signUpKey = nil, false
	s.mu.Unlock()
	if had {
		s.update(func(st *Status) { st.SignUpKey = false })
	}
}

func (s *Service) signIn(ctx context.Context, c *Client, server, email, password string, sk e2e.SecretKey) error {
	sess, err := Login(ctx, c, email, password, sk)
	if err != nil {
		return errors.New(friendly(err))
	}
	a := &savedAccount{Server: server, Email: email, SecretKey: sk.String(),
		AuthKey: sess.keys.AuthKey[:], UnlockKey: sess.keys.UnlockKey[:]}
	raw, _ := json.Marshal(a)
	if err := s.kr.Set(keyringService, s.entry, string(raw)); err != nil {
		return fmt.Errorf("couldn't keep the sign-in in the system keyring: %w", err)
	}
	s.syncMu.Lock() // not while a sync uses the old sign-in or the sync state
	s.mu.Lock()
	same := s.saved != nil && s.saved.Server == server && s.saved.Email == email
	s.mu.Unlock()
	// A different account than last time starts from a clean slate here; signing in again keeps the sync state.
	if !same {
		err := s.state.Reset()
		if err == nil {
			err = s.forgetTeams()
		}
		if err != nil {
			s.syncMu.Unlock()
			return err
		}
	}
	s.mu.Lock()
	s.saved, s.client, s.session, s.allowDeletes = a, c, sess, nil
	s.mu.Unlock()
	s.syncMu.Unlock()
	s.update(func(st *Status) {
		*st = Status{SignedIn: true, Email: email, Server: server, NeedsVerify: !sess.EmailVerified}
	})
	s.background(ctx)
	return nil
}

// SyncNow syncs right away and returns the error text, if any.
func (s *Service) SyncNow(ctx context.Context) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	err := s.run(ctx)
	if s.Status().NeedsPassword {
		return errNeedsPassword
	}
	if err != nil {
		return errors.New(friendly(err))
	}
	return nil
}

// Focused is called when the user comes back to the window: what teammates changed meanwhile shows sooner than with the
// next timed sync. At most one sync a minute starts this way.
func (s *Service) Focused(ctx context.Context) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	s.mu.Lock()
	skip := s.saved == nil || s.st.Syncing || s.st.NeedsPassword || s.st.NeedsVerify || time.Since(s.lastRun) < focusEvery
	if !skip {
		s.lastRun = time.Now()
	}
	s.mu.Unlock()
	if !skip {
		s.background(ctx)
	}
	return nil
}

// progress passes an engine's progress on, not more often than the eye can follow. Only with syncMu held.
func (s *Service) progress(p Progress) {
	if last := p.Total > 0 && p.Done >= p.Total; !last && time.Since(s.progressAt) < progressEvery {
		return
	}
	s.progressAt = time.Now()
	s.emit(EventProgress, p)
}

var errSignedOut = errors.New("not signed in")

// ensure returns a client and session, signing in again with the saved keys when needed.
func (s *Service) ensure(ctx context.Context, force bool) (*Client, *Session, error) {
	s.mu.Lock()
	a, c, sess := s.saved, s.client, s.session
	s.mu.Unlock()
	if a == nil {
		return nil, nil, errSignedOut
	}
	if sess != nil && !force {
		return c, sess, nil
	}
	var keys e2e.AccountKeys
	copy(keys.AuthKey[:], a.AuthKey)
	copy(keys.UnlockKey[:], a.UnlockKey)
	c = NewClient(a.Server)
	sess, err := loginWithKeys(ctx, c, a.Email, keys)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	s.client, s.session = c, sess
	s.mu.Unlock()
	return c, sess, nil
}

// run syncs every vault. The error is the personal vault's or the account's; a team vault's is in teamStatus.
func (s *Service) run(ctx context.Context) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if s.Status().NeedsPassword {
		return errNeedsPassword
	}
	s.mu.Lock()
	signedOut := s.saved == nil
	s.lastRun = time.Now()
	s.mu.Unlock()
	if signedOut {
		return errSignedOut
	}
	s.update(func(st *Status) { st.Syncing = true })
	res := s.syncAll(ctx)
	s.noteTeams(res.teams)
	s.mu.Lock()
	s.teamsErr = friendly(res.teamsErr)
	s.mu.Unlock()
	err := res.err
	var md *MassDeleteError
	mass := errors.As(err, &md)
	s.update(func(st *Status) {
		st.Syncing = false
		st.Sent, st.Received = res.sent, res.applied
		st.LastError = friendly(err)
		if errors.Is(err, ErrWrongLogin) { // the saved keys no longer sign in
			st.NeedsPassword = true
			st.LastError = passwordChangedText
		}
		// The service decides: verified on another computer counts too.
		st.NeedsVerify = IsCode(err, "email_unverified")
		st.DeleteKind, st.DeleteCount = "", 0
		if mass {
			st.DeleteKind, st.DeleteCount = md.Kind, md.Count
		}
		if res.personal {
			st.LastSync = time.Now().UnixMilli()
		}
	})
	if res.applied > 0 || s.teamsChanged {
		s.teamsChanged = false
		s.emit(EventChanged, nil)
	}
	return err
}

const passwordChangedText = "This computer can't sign in anymore: the password was changed, or the account deleted, on another computer."

var errNeedsPassword = errors.New("this computer can't sign in anymore: the password was changed, or the account deleted, on another computer")

// ChangePassword changes the account password from this computer. The other computers stop syncing until the new
// password is typed there. The Emergency Kit stays valid: it doesn't hold the password.
func (s *Service) ChangePassword(ctx context.Context, current, newPassword string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	if current == newPassword {
		return errors.New("the new password is the same as the current one")
	}
	return s.newPassword(ctx, newPassword, func(c *Client, sess *Session, sk e2e.SecretKey) error {
		return ChangePassword(ctx, c, sess, sk, current, newPassword)
	})
}

// RequestPasswordCode emails the user a code for ResetPassword, or another one.
func (s *Service) RequestPasswordCode(ctx context.Context) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	return s.withSession(ctx, func(c *Client, _ *Session) error { return RequestPasswordCode(ctx, c) })
}

// ResetPassword sets a new password when the current one is forgotten, with the emailed code. Everything else is as
// after ChangePassword.
func (s *Service) ResetPassword(ctx context.Context, code, newPassword string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	code, err := cleanCode(code)
	if err != nil {
		return err
	}
	return s.newPassword(ctx, newPassword, func(c *Client, sess *Session, sk e2e.SecretKey) error {
		return ResetPassword(ctx, c, sess, sk, code, newPassword)
	})
}

// newPassword runs change, which gives the session new keys, and keeps them in the keyring.
func (s *Service) newPassword(ctx context.Context, newPassword string, change func(*Client, *Session, e2e.SecretKey) error) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	s.mu.Lock()
	a := s.saved
	s.mu.Unlock()
	if a == nil {
		return errSignedOut
	}
	if err := checkAccount(a.Email, newPassword); err != nil {
		return err
	}
	sk, err := e2e.ParseSecretKey(a.SecretKey)
	if err != nil {
		return err
	}
	s.syncMu.Lock() // no sync (or silent sign-in with the old keys) while the keys change
	defer s.syncMu.Unlock()
	c, sess, err := s.ensure(ctx, false)
	if err != nil {
		return errors.New(friendly(err))
	}
	err = change(c, sess, sk)
	if IsCode(err, "no_session") {
		if c, sess, err = s.ensure(ctx, true); err == nil {
			err = change(c, sess, sk)
		}
	}
	if err != nil {
		return errors.New(friendly(err))
	}
	n := *a
	n.AuthKey, n.UnlockKey = sess.keys.AuthKey[:], sess.keys.UnlockKey[:]
	raw, _ := json.Marshal(&n)
	s.mu.Lock()
	s.saved = &n
	s.mu.Unlock()
	if err := s.kr.Set(keyringService, s.entry, string(raw)); err != nil {
		return fmt.Errorf("the password was changed, but the system keyring couldn't keep the new sign-in; sign in again after a restart: %w", err)
	}
	return nil
}

// VerifyEmail sends the code from the verification email; sync starts right after.
func (s *Service) VerifyEmail(ctx context.Context, code string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	code, err := cleanCode(code)
	if err != nil {
		return err
	}
	err = s.withSession(ctx, func(c *Client, sess *Session) error { return VerifyEmail(ctx, c, sess, code) })
	if err != nil {
		return err
	}
	s.update(func(st *Status) { st.NeedsVerify, st.CodeNotSent, st.LastError = false, false, "" })
	s.background(ctx)
	return nil
}

// ResendCode asks the service for a new verification email.
func (s *Service) ResendCode(ctx context.Context) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	if err := s.withSession(ctx, func(c *Client, _ *Session) error { return ResendCode(ctx, c) }); err != nil {
		return err
	}
	s.update(func(st *Status) { st.CodeNotSent = false })
	return nil
}

// withSession runs f with the signed-in client, signing in again once if the token expired. Errors come back as
// text for the UI.
func (s *Service) withSession(ctx context.Context, f func(*Client, *Session) error) error {
	s.syncMu.Lock() // the client and session aren't swapped by a sync meanwhile
	defer s.syncMu.Unlock()
	c, sess, err := s.ensure(ctx, false)
	if err == nil {
		err = f(c, sess)
		if IsCode(err, "no_session") {
			if c, sess, err = s.ensure(ctx, true); err == nil {
				err = f(c, sess)
			}
		}
	}
	if err != nil {
		return errors.New(friendly(err))
	}
	return nil
}

// SignInAgain signs in with the new password after it was changed on another computer.
func (s *Service) SignInAgain(ctx context.Context, password string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	s.mu.Lock()
	a := s.saved
	s.mu.Unlock()
	if a == nil {
		return errSignedOut
	}
	sk, err := e2e.ParseSecretKey(a.SecretKey)
	if err != nil {
		return err
	}
	return s.signIn(ctx, NewClient(a.Server), a.Server, a.Email, password, sk)
}

// ConfirmDeletions answers a stopped sync (Status.DeleteKind): the records were deleted on purpose, so delete them on
// the other computers too.
func (s *Service) ConfirmDeletions(ctx context.Context) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	s.allowDeletions("")
	return s.SyncNow(ctx)
}

// RestoreDeleted answers a stopped sync (Status.DeleteKind) the other way: the records went missing here by mistake,
// so they come back from the synced copy (and stay on the other computers).
func (s *Service) RestoreDeleted(ctx context.Context) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	if err := s.restoreDeleted(ctx, ""); err != nil {
		return errors.New(friendly(err))
	}
	return s.SyncNow(ctx)
}

// SaveEmergencyKit asks where to save the kit, writes it and opens it. Returns the path ("" if cancelled).
func (s *Service) SaveEmergencyKit() (string, error) {
	if err := applock.Guard(); err != nil {
		return "", err
	}
	s.mu.Lock()
	a := s.saved
	s.mu.Unlock()
	if a == nil {
		return "", errSignedOut
	}
	path, err := s.saveDialog("TuxShell Emergency Kit.html")
	if err != nil || path == "" {
		return "", err
	}
	if err := writeKit(path, a.Email, a.Server, a.SecretKey); err != nil {
		return "", err
	}
	s.update(func(st *Status) { st.KitPending = false })
	_ = s.open(path)
	return path, nil
}

// SignOut forgets the sign-in on this computer. Hosts and snippets stay here; nothing is deleted on the server.
func (s *Service) SignOut(ctx context.Context) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.mu.Lock()
	c := s.client
	s.saved, s.client, s.session = nil, nil, nil
	s.mu.Unlock()
	if c != nil {
		lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = c.Logout(lctx)
		cancel()
	}
	return s.forget()
}

// forget removes this computer's sign-in (keyring entry, sync state, status). Hosts and snippets stay.
func (s *Service) forget() error {
	s.mu.Lock()
	s.saved, s.client, s.session, s.kitKey = nil, nil, nil, nil
	s.signUpKey, s.allowDeletes = false, nil
	s.mu.Unlock()
	if err := s.kr.Delete(keyringService, s.entry); err != nil && !strings.Contains(err.Error(), "not found") {
		return err
	}
	if err := s.state.Reset(); err != nil {
		return err
	}
	if err := s.forgetTeams(); err != nil {
		return err
	}
	s.emit(EventChanged, nil)
	s.update(func(st *Status) { *st = Status{} })
	return nil
}

// DeleteAccount deletes the sync account and everything stored on the service, after checking the password, and
// signs this computer out. Hosts and snippets stay on every computer. It can't be undone.
func (s *Service) DeleteAccount(ctx context.Context, password string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	s.mu.Lock()
	a := s.saved
	s.mu.Unlock()
	if a == nil {
		return errSignedOut
	}
	sk, err := e2e.ParseSecretKey(a.SecretKey)
	if err != nil {
		return err
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	c, sess, err := s.ensure(ctx, false)
	if err != nil {
		return errors.New(friendly(err))
	}
	err = DeleteAccount(ctx, c, sess, sk, password)
	if IsCode(err, "no_session") {
		if c, sess, err = s.ensure(ctx, true); err == nil {
			err = DeleteAccount(ctx, c, sess, sk, password)
		}
	}
	if err != nil {
		return errors.New(friendly(err))
	}
	return s.forget()
}
