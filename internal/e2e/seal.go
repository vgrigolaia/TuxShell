package e2e

import (
	"crypto/rand"
	"errors"

	"golang.org/x/crypto/chacha20poly1305"
)

// KeySize is the size of every symmetric key in this package.
const KeySize = 32

const sealV1 = 1

// ErrDecrypt is returned for any ciphertext that doesn't open: wrong key, wrong context or tampered data.
// It never says which, on purpose.
var ErrDecrypt = errors.New("e2e: cannot decrypt")

// seal encrypts plaintext with XChaCha20-Poly1305 under a 256-bit key. aad binds the ciphertext to its context
// (which vault, item, version) so it can't be moved elsewhere. Output: version byte ‖ 24-byte nonce ‖ ciphertext.
func seal(key, plaintext, aad []byte) ([]byte, error) {
	a, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 1+a.NonceSize(), 1+a.NonceSize()+len(plaintext)+a.Overhead())
	out[0] = sealV1
	if _, err := rand.Read(out[1:]); err != nil {
		return nil, err
	}
	return a.Seal(out, out[1:], plaintext, append([]byte{sealV1}, aad...)), nil
}

func open(key, sealed, aad []byte) ([]byte, error) {
	a, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	n := 1 + a.NonceSize()
	if len(sealed) < n+a.Overhead() || sealed[0] != sealV1 {
		return nil, ErrDecrypt
	}
	pt, err := a.Open(nil, sealed[1:n], sealed[n:], append([]byte{sealV1}, aad...))
	if err != nil {
		return nil, ErrDecrypt
	}
	return pt, nil
}

// context builds unambiguous associated data: a label, then each part with a 4-byte length prefix.
func context(label string, parts ...[]byte) []byte {
	out := []byte(label)
	for _, p := range parts {
		n := len(p)
		out = append(out, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
		out = append(out, p...)
	}
	return out
}

func u64(v uint64) []byte {
	b := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		b[i] = byte(v)
		v >>= 8
	}
	return b
}
