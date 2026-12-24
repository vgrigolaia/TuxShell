package e2e

import (
	"crypto/hpke"
	"errors"
)

// kem is the hybrid post-quantum KEM: ML-KEM-768 + X25519 (X-Wing). Both have to be broken to read a wrapped key.
func kem() hpke.KEM { return hpke.MLKEM768X25519() }

const identityV1 = 1

// Identity is a user's private key material. It is stored on the server only as SealIdentity's output.
// Signing keys (hybrid ML-DSA + Ed25519) are added with the team features.
type Identity struct {
	enc hpke.PrivateKey
}

// NewIdentity makes fresh keys for a new account.
func NewIdentity() (*Identity, error) {
	k, err := kem().GenerateKey()
	if err != nil {
		return nil, err
	}
	return &Identity{enc: k}, nil
}

// EncryptionPublicKey is what other members use to give this user a vault key (1216 bytes).
func (id *Identity) EncryptionPublicKey() []byte { return id.enc.PublicKey().Bytes() }

// SealIdentity encrypts the identity with the account's UnlockKey for storage on the server.
func SealIdentity(id *Identity, keys AccountKeys, accountEmail string) ([]byte, error) {
	seed, err := id.enc.Bytes()
	if err != nil {
		return nil, err
	}
	plain := append([]byte{identityV1}, seed...)
	return seal(keys.UnlockKey[:], plain, context("tuxshell-sync v1 identity", []byte(accountEmail)))
}

// OpenIdentity decrypts what SealIdentity made. A wrong password or Secret Key ends here as ErrDecrypt.
func OpenIdentity(sealed []byte, keys AccountKeys, accountEmail string) (*Identity, error) {
	plain, err := open(keys.UnlockKey[:], sealed, context("tuxshell-sync v1 identity", []byte(accountEmail)))
	if err != nil {
		return nil, err
	}
	if len(plain) < 1 || plain[0] != identityV1 {
		return nil, errors.New("e2e: unknown identity format")
	}
	k, err := kem().NewPrivateKey(plain[1:])
	if err != nil {
		return nil, ErrDecrypt
	}
	return &Identity{enc: k}, nil
}
