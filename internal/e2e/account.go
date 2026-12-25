package e2e

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// SecretKeySize is 256 bits: with the password it protects the account even if the server's data leaks, and it
// keeps a post-quantum margin (Grover's algorithm halves the effective strength of a key search).
const SecretKeySize = 32

// SecretKey is a random key made at sign-up and kept on the user's computers (system keyring) and in the printed
// Emergency Kit. The server never sees it.
type SecretKey [SecretKeySize]byte

var skEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

const skPrefix = "TS1"

// NewSecretKey makes a random Secret Key.
func NewSecretKey() (SecretKey, error) {
	var k SecretKey
	_, err := rand.Read(k[:])
	return k, err
}

// skCheckLen is the number of checksum bytes after the key. Two bytes catch any single mistyped letter and all but
// 1 in 65536 random errors, so a typo is reported as a typo instead of as a wrong login.
const skCheckLen = 2

func skChecksum(k []byte) []byte {
	h := sha256.Sum256(append([]byte("tuxshell secret key v1|"), k...))
	return h[:skCheckLen]
}

// String formats the key for the Emergency Kit: "TS1-" then 55 base32 letters in groups of 4 (32 key bytes and a
// 2-byte checksum).
func (k SecretKey) String() string {
	s := skEncoding.EncodeToString(append(k[:], skChecksum(k[:])...))
	var b strings.Builder
	b.WriteString(skPrefix)
	for i := 0; i < len(s); i += 4 {
		b.WriteByte('-')
		b.WriteString(s[i:min(i+4, len(s))])
	}
	return b.String()
}

// ErrSecretKeyTypo means the text looks like a Secret Key but a letter is wrong or missing.
var ErrSecretKeyTypo = errors.New("the Secret Key has a typo")

// ParseSecretKey reads a key as typed or pasted: case, spaces and dashes don't matter. The checksum is checked.
func ParseSecretKey(s string) (SecretKey, error) {
	var k SecretKey
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "", "\n", "", "\r", "", "\t", "").Replace(s))
	if !strings.HasPrefix(s, skPrefix) {
		return k, errors.New("not a TuxShell Secret Key")
	}
	body := strings.TrimPrefix(s, skPrefix)
	raw, err := skEncoding.DecodeString(body)
	// The last letter has 3 unused bits that the decoder ignores; re-encoding catches a typo there too.
	if err != nil || len(raw) != SecretKeySize+skCheckLen || skEncoding.EncodeToString(raw) != body {
		return k, ErrSecretKeyTypo
	}
	if subtle.ConstantTimeCompare(raw[SecretKeySize:], skChecksum(raw[:SecretKeySize])) != 1 {
		return k, ErrSecretKeyTypo
	}
	copy(k[:], raw[:SecretKeySize])
	return k, nil
}

// KDFParams are the Argon2id settings. They are stored on the server (not secret) so every computer derives the
// same keys. Defaults follow RFC 9106's second recommended option (64 MiB, 3 passes).
type KDFParams struct {
	Alg     string `json:"alg"`
	Version int    `json:"v"`
	Memory  uint32 `json:"m"` // KiB
	Time    uint32 `json:"t"`
	Threads uint8  `json:"p"`
}

// DefaultKDF must match DEFAULT_KDF on the server.
var DefaultKDF = KDFParams{Alg: "argon2id", Version: 1, Memory: 64 * 1024, Time: 3, Threads: 4}

// check refuses settings a server could send to weaken the keys (too little work) or to stall this computer (more
// than 256 MiB of memory).
func (p KDFParams) check() error {
	if p.Alg != "argon2id" || p.Version != 1 || p.Memory < 64*1024 || p.Memory > 256*1024 || p.Time < 3 || p.Time > 10 ||
		p.Threads < 1 || p.Threads > 16 {
		return fmt.Errorf("unsupported key settings %+v", p)
	}
	return nil
}

// AccountKeys are derived from the password and the Secret Key.
type AccountKeys struct {
	// AuthKey is sent to the server to log in; the server stores only its hash.
	AuthKey [KeySize]byte
	// UnlockKey never leaves the computer; it decrypts the user's private keys.
	UnlockKey [KeySize]byte
}

// DeriveAccountKeys turns password + Secret Key into the two account keys. Both inputs are needed: the password
// alone (guessed) or the Secret Key alone (stolen from one computer) gives nothing.
func DeriveAccountKeys(password string, sk SecretKey, email string, p KDFParams) (AccountKeys, error) {
	var out AccountKeys
	if err := p.check(); err != nil {
		return out, err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	salt, err := hkdf.Key(sha256.New, sk[:], nil, "tuxshell-sync v1 salt|"+email, 32)
	if err != nil {
		return out, err
	}
	stretched := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Threads, KeySize)
	root, err := hkdf.Extract(sha256.New, stretched, sk[:])
	if err != nil {
		return out, err
	}
	auth, err := hkdf.Expand(sha256.New, root, "tuxshell-sync v1 auth", KeySize)
	if err != nil {
		return out, err
	}
	unlock, err := hkdf.Expand(sha256.New, root, "tuxshell-sync v1 unlock", KeySize)
	if err != nil {
		return out, err
	}
	copy(out.AuthKey[:], auth)
	copy(out.UnlockKey[:], unlock)
	return out, nil
}
