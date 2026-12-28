package cloudsync

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// vaultPersonal is the Kind of the one vault every account has, for its own computers.
const vaultPersonal = "personal"

const vaultTeam = "team"

// Vault is a vault this session can read, with its key.
type Vault struct {
	ID     string
	Kind   string
	KeyGen uint64
	Key    e2e.VaultKey
	// Team is the checked team of a team vault, nil for the personal one. It says whose items and heads count.
	Team *e2e.Team
	// ReadOnly: this account may read the vault but not change it. Nothing is sent, and what others change always
	// replaces what is here.
	ReadOnly bool
}

// Session is a signed-in account: the token for the server and the keys to read the data. It lives only in memory;
// what gets stored between runs (in the system keyring) is decided by the caller.
type Session struct {
	Email     string
	AccountID string
	ExpiresAt int64
	Identity  *e2e.Identity
	Personal  Vault
	// EmailVerified is false until the code emailed at sign-up was typed; the vault can't be synced before.
	EmailVerified bool

	keys e2e.AccountKeys // kept to sign in again when the token expires
}

// ErrWrongLogin covers a wrong email, password or Secret Key: the service and the keys can't tell which.
var ErrWrongLogin = errors.New("the email, password or Secret Key is wrong")

func normEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return b64.EncodeToString(b)
}

// SignUp makes a new account and its personal vault. It returns the Secret Key, which the caller must show the user
// (Emergency Kit) and keep in the keyring: without it and the password the synced data can't be read.
func SignUp(ctx context.Context, c *Client, email, password string) (e2e.SecretKey, error) {
	sk, _, err := signUp(ctx, c, email, password)
	return sk, err
}

// signUp is SignUp that also says whether the service could send the verification email.
func signUp(ctx context.Context, c *Client, email, password string) (e2e.SecretKey, bool, error) {
	email = normEmail(email)
	sk, err := e2e.NewSecretKey()
	if err != nil {
		return sk, false, err
	}
	keys, err := e2e.DeriveAccountKeys(password, sk, email, e2e.DefaultKDF)
	if err != nil {
		return sk, false, err
	}
	id, err := e2e.NewIdentity()
	if err != nil {
		return sk, false, err
	}
	sealed, err := e2e.SealIdentity(id, keys, email)
	if err != nil {
		return sk, false, err
	}
	vk, err := e2e.NewVaultKey()
	if err != nil {
		return sk, false, err
	}
	vaultID := newID()
	wrapped, err := e2e.WrapVaultKey(id.EncryptionPublicKey(), vaultID, 1, vk)
	if err != nil {
		return sk, false, err
	}
	grant, err := id.SignVaultGrant(vaultID, 1, wrapped)
	if err != nil {
		return sk, false, err
	}
	var reply struct {
		EmailSent bool `json:"emailSent"`
	}
	err = c.do(ctx, "POST", "/v1/signup", nil, signupRequest{
		Email:               email,
		AuthKey:             b64.EncodeToString(keys.AuthKey[:]),
		KDF:                 e2e.DefaultKDF,
		PubEnc:              b64.EncodeToString(id.EncryptionPublicKey()),
		PubSig:              b64.EncodeToString(id.SigningPublicKey()),
		PrivateKeys:         b64.EncodeToString(sealed),
		VaultID:             vaultID,
		PersonalVaultKey:    b64.EncodeToString(wrapped),
		PersonalVaultKeySig: b64.EncodeToString(grant),
	}, &reply)
	return sk, reply.EmailSent, err
}

// Login signs in, sets c.Token and opens the account's keys.
func Login(ctx context.Context, c *Client, email, password string, sk e2e.SecretKey) (*Session, error) {
	email = normEmail(email)
	rawKDF, err := c.prelogin(ctx, email)
	if err != nil {
		return nil, err
	}
	var p e2e.KDFParams
	if err := json.Unmarshal(rawKDF, &p); err != nil {
		return nil, err
	}
	keys, err := e2e.DeriveAccountKeys(password, sk, email, p)
	if err != nil {
		return nil, err
	}
	return loginWithKeys(ctx, c, email, keys)
}

// loginWithKeys signs in with already derived keys (a saved session whose token expired).
func loginWithKeys(ctx context.Context, c *Client, email string, keys e2e.AccountKeys) (*Session, error) {
	var r loginReply
	err := c.do(ctx, "POST", "/v1/login", nil, map[string]string{"email": email, "authKey": b64.EncodeToString(keys.AuthKey[:])}, &r)
	if IsCode(err, "bad_login") {
		return nil, ErrWrongLogin
	}
	if err != nil {
		return nil, err
	}
	sealed, err := b64.DecodeString(r.PrivateKeys)
	if err != nil {
		return nil, err
	}
	id, err := e2e.OpenIdentity(sealed, keys, email)
	if err != nil {
		return nil, ErrWrongLogin
	}
	s := &Session{Email: email, AccountID: r.AccountID, ExpiresAt: r.ExpiresAt, Identity: id, EmailVerified: r.EmailVerified, keys: keys}
	for _, v := range r.Vaults {
		if v.Kind != vaultPersonal {
			continue // team vaults come with loadTeams
		}
		w, err := b64.DecodeString(v.Wrapped)
		if err != nil {
			return nil, err
		}
		// Only a key this account's own identity signed: the signing key comes from the sealed identity, not from
		// the server.
		sig, err := b64.DecodeString(v.Sig)
		if err != nil || e2e.VerifyVaultGrant(id.SigningPublicKey(), v.ID, v.KeyGen, w, sig) != nil {
			return nil, fmt.Errorf("%w: the vault key isn't signed by this account", ErrServerData)
		}
		k, err := id.UnwrapVaultKey(w, v.ID, v.KeyGen)
		if err != nil {
			return nil, err
		}
		s.Personal = Vault{ID: v.ID, Kind: v.Kind, KeyGen: v.KeyGen, Key: k}
	}
	if s.Personal.ID == "" {
		return nil, errors.New("the account has no personal vault")
	}
	c.Token = r.Token
	return s, nil
}

// ChangePassword sets a new password for the signed-in account. The current password is checked here first (it must
// give the keys this session already has), then the same private keys are sealed with keys from the new password and
// the same Secret Key. Vault keys and items stay as they are. The server ends the account's other sessions.
func ChangePassword(ctx context.Context, c *Client, s *Session, sk e2e.SecretKey, current, newPassword string) error {
	old, err := checkPassword(ctx, c, s, sk, current)
	if err != nil {
		return err
	}
	return setPassword(ctx, c, s, sk, old, newPassword, "/v1/account/password", "")
}

// RequestPasswordCode emails the account a code for ResetPassword (at most one a minute).
func RequestPasswordCode(ctx context.Context, c *Client) error {
	return c.do(ctx, "POST", "/v1/account/password/code", nil, map[string]string{}, nil)
}

// ResetPassword is ChangePassword for a forgotten password: the emailed code stands in for typing the current one. It
// works only on a computer that is still signed in, because that has the account's private keys.
func ResetPassword(ctx context.Context, c *Client, s *Session, sk e2e.SecretKey, code, newPassword string) error {
	return setPassword(ctx, c, s, sk, s.keys, newPassword, "/v1/account/password/reset", code)
}

func setPassword(ctx context.Context, c *Client, s *Session, sk e2e.SecretKey, old e2e.AccountKeys, newPassword, path, code string) error {
	keys, err := e2e.DeriveAccountKeys(newPassword, sk, s.Email, e2e.DefaultKDF)
	if err != nil {
		return err
	}
	sealed, err := e2e.SealIdentity(s.Identity, keys, s.Email)
	if err != nil {
		return err
	}
	err = c.do(ctx, "POST", path, nil, changePasswordRequest{
		AuthKey:     b64.EncodeToString(old.AuthKey[:]),
		NewAuthKey:  b64.EncodeToString(keys.AuthKey[:]),
		KDF:         e2e.DefaultKDF,
		PrivateKeys: b64.EncodeToString(sealed),
		Code:        code,
	}, nil)
	if IsCode(err, "bad_login") {
		return ErrWrongPassword // changed meanwhile on another computer
	}
	if err != nil {
		return err
	}
	s.keys = keys
	return nil
}

// ErrWrongPassword is a wrong current password (ChangePassword, DeleteAccount).
var ErrWrongPassword = errors.New("the current password is wrong")

// checkPassword derives the account keys from password and checks they are this session's.
func checkPassword(ctx context.Context, c *Client, s *Session, sk e2e.SecretKey, password string) (e2e.AccountKeys, error) {
	rawKDF, err := c.prelogin(ctx, s.Email)
	if err != nil {
		return e2e.AccountKeys{}, err
	}
	var p e2e.KDFParams
	if err := json.Unmarshal(rawKDF, &p); err != nil {
		return e2e.AccountKeys{}, err
	}
	keys, err := e2e.DeriveAccountKeys(password, sk, s.Email, p)
	if err != nil {
		return e2e.AccountKeys{}, err
	}
	if subtle.ConstantTimeCompare(keys.AuthKey[:], s.keys.AuthKey[:]) != 1 {
		return e2e.AccountKeys{}, ErrWrongPassword
	}
	return keys, nil
}

// DeleteAccount deletes the account and all its data on the service. The password is checked here first.
func DeleteAccount(ctx context.Context, c *Client, s *Session, sk e2e.SecretKey, password string) error {
	keys, err := checkPassword(ctx, c, s, sk, password)
	if err != nil {
		return err
	}
	err = c.do(ctx, "POST", "/v1/account/delete", nil, map[string]string{"authKey": b64.EncodeToString(keys.AuthKey[:])}, nil)
	if IsCode(err, "bad_login") {
		return ErrWrongPassword
	}
	return err
}

// VerifyEmail sends the 6-digit code from the verification email.
func VerifyEmail(ctx context.Context, c *Client, s *Session, code string) error {
	if err := c.do(ctx, "POST", "/v1/account/verify", nil, map[string]string{"code": code}, nil); err != nil {
		return err
	}
	s.EmailVerified = true
	return nil
}

// ResendCode asks for a new verification email (at most one a minute).
func ResendCode(ctx context.Context, c *Client) error {
	return c.do(ctx, "POST", "/v1/account/verify/resend", nil, map[string]string{}, nil)
}
