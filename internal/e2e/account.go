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

// Secret Key text: a prefix, then 55 base32 letters (32 key bytes and a 2-byte checksum) in groups of 4.
//   - "TS2" (since 2026-12-25): the checksum is CRC-16 (XMODEM, big-endian). A letter is 5 bits and CRC-16 catches
//     every error within 16 bits in a row, so any single mistyped letter is reported as a typo, for certain.
//   - "TS1" (the first test builds): the first 2 bytes of a SHA-256. Still read, so those Emergency Kits keep
//     working; a typo passes its check 1 time in 65536 and then shows up as a wrong login instead.
//
// The text is only a way to write the key down: keys are derived from the bytes, so both forms of one key are the
// same key.
const (
	skPrefix   = "TS2"
	skPrefixV1 = "TS1"
	skCheckLen = 2
)

// NewSecretKey makes a random Secret Key.
func NewSecretKey() (SecretKey, error) {
	var k SecretKey
	_, err := rand.Read(k[:])
	return k, err
}

// skCRC is CRC-16/XMODEM (polynomial 0x1021, no reflection, initial value 0) of the key bytes.
func skCRC(k []byte) []byte {
	var crc uint16
	for _, b := range k {
		crc ^= uint16(b) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return []byte{byte(crc >> 8), byte(crc)}
}

// skChecksumV1 is the "TS1" checksum.
func skChecksumV1(k []byte) []byte {
	h := sha256.Sum256(append([]byte("tuxshell secret key v1|"), k...))
	return h[:skCheckLen]
}

func formatSecretKey(prefix string, raw []byte) string {
	s := skEncoding.EncodeToString(raw)
	var b strings.Builder
	b.WriteString(prefix)
	for i := 0; i < len(s); i += 4 {
		b.WriteByte('-')
		b.WriteString(s[i:min(i+4, len(s))])
	}
	return b.String()
}

// String formats the key for the Emergency Kit: "TS2-" then 55 base32 letters in groups of 4.
func (k SecretKey) String() string {
	return formatSecretKey(skPrefix, append(k[:], skCRC(k[:])...))
}

// ErrSecretKeyTypo means the text looks like a Secret Key but a letter is wrong or missing.
var ErrSecretKeyTypo = errors.New("the Secret Key has a typo")

// ParseSecretKey reads a key as typed or pasted ("TS2" or the older "TS1"): case, spaces and dashes don't matter.
// The checksum is checked.
func ParseSecretKey(s string) (SecretKey, error) {
	var k SecretKey
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "", "\n", "", "\r", "", "\t", "").Replace(s))
	check := skCRC
	switch {
	case strings.HasPrefix(s, skPrefix):
	case strings.HasPrefix(s, skPrefixV1):
		check = skChecksumV1
	default:
		return k, errors.New("not a TuxShell Secret Key")
	}
	body := s[len(skPrefix):]
	raw, err := skEncoding.DecodeString(body)
	// The last letter has 3 unused bits that the decoder ignores; re-encoding catches a typo there too.
	if err != nil || len(raw) != SecretKeySize+skCheckLen || skEncoding.EncodeToString(raw) != body {
		return k, ErrSecretKeyTypo
	}
	if subtle.ConstantTimeCompare(raw[SecretKeySize:], check(raw[:SecretKeySize])) != 1 {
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
