package e2e

import (
	"crypto/hpke"
	"crypto/rand"
	"errors"
)

// VaultKey encrypts every item of one vault at one key generation.
type VaultKey [KeySize]byte

// NewVaultKey makes a random vault key (a new vault, or a rotation after a member leaves).
func NewVaultKey() (VaultKey, error) {
	var k VaultKey
	_, err := rand.Read(k[:])
	return k, err
}

const wrapV1 = 1

func wrapInfo(vaultID string, gen uint64) []byte {
	return context("tuxshell-sync v1 vault key", []byte(vaultID), u64(gen))
}

// WrapVaultKey encrypts a vault key to a member's encryption public key with HPKE (X-Wing, HKDF-SHA-256,
// ChaCha20-Poly1305). The vault id and key generation are bound in, so a wrapped key can't be replayed for
// another vault or an older generation.
func WrapVaultKey(memberPublicKey []byte, vaultID string, gen uint64, key VaultKey) ([]byte, error) {
	pk, err := kem().NewPublicKey(memberPublicKey)
	if err != nil {
		return nil, errors.New("e2e: bad member public key")
	}
	ct, err := hpke.Seal(pk, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), wrapInfo(vaultID, gen), key[:])
	if err != nil {
		return nil, err
	}
	return append([]byte{wrapV1}, ct...), nil
}

// UnwrapVaultKey opens a vault key wrapped for this identity.
func (id *Identity) UnwrapVaultKey(wrapped []byte, vaultID string, gen uint64) (VaultKey, error) {
	var k VaultKey
	if len(wrapped) < 2 || wrapped[0] != wrapV1 {
		return k, ErrDecrypt
	}
	pt, err := hpke.Open(id.enc, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), wrapInfo(vaultID, gen), wrapped[1:])
	if err != nil || len(pt) != KeySize {
		return k, ErrDecrypt
	}
	copy(k[:], pt)
	return k, nil
}

// ItemRef says where an item lives. All of it is bound into the ciphertext: the server can't swap items, move
// them to another vault, or serve an old version under a new version number.
type ItemRef struct {
	VaultID string
	ItemID  string
	Version uint64
	KeyGen  uint64
}

func (r ItemRef) aad() []byte {
	return context("tuxshell-sync v1 item", []byte(r.VaultID), []byte(r.ItemID), u64(r.Version), u64(r.KeyGen))
}

// SealItem encrypts one item (a host, snippet, … as JSON) for the given place.
func SealItem(key VaultKey, ref ItemRef, plaintext []byte) ([]byte, error) {
	return seal(key[:], plaintext, ref.aad())
}

// OpenItem decrypts an item. Any mismatch in ref gives ErrDecrypt.
func OpenItem(key VaultKey, ref ItemRef, sealed []byte) ([]byte, error) {
	return open(key[:], sealed, ref.aad())
}

// grantPurpose is the signature purpose for "this wrapped key is the vault key I (or a vault admin) handed out".
const grantPurpose = "vault key grant"

func grantMessage(vaultID string, gen uint64, wrapped []byte) []byte {
	return context("tuxshell-sync v1 vault grant", []byte(vaultID), u64(gen), wrapped)
}

// SignVaultGrant signs a wrapped vault key. HPKE alone doesn't say who wrapped a key (anyone with the public key
// can), so a client only uses a wrapped key whose grant signature checks out; otherwise a server could hand out a
// key of its own and read what is encrypted with it.
func (id *Identity) SignVaultGrant(vaultID string, gen uint64, wrapped []byte) ([]byte, error) {
	return id.Sign(grantPurpose, grantMessage(vaultID, gen, wrapped))
}

// VerifyVaultGrant checks a grant signature made with SignVaultGrant by the holder of signingPublicKey.
func VerifyVaultGrant(signingPublicKey []byte, vaultID string, gen uint64, wrapped, sig []byte) error {
	return Verify(signingPublicKey, grantPurpose, grantMessage(vaultID, gen, wrapped), sig)
}
