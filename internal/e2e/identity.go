package e2e

import (
	"crypto/hpke"
	"errors"
)

// kem is the hybrid post-quantum KEM: ML-KEM-768 + X25519 (X-Wing). Both have to be broken to read a wrapped key.
func kem() hpke.KEM { return hpke.MLKEM768X25519() }

// identityV1 layout: version ‖ X-Wing seed (32) ‖ Ed25519 seed (32) ‖ ML-DSA-65 seed (32).
const (
	identityV1   = 1
	identityLen1 = 1 + 3*32
)

// Identity is a user's private key material: a hybrid encryption key (receives vault keys) and a hybrid signing key
// (team membership, vault heads). It is stored on the server only as SealIdentity's output.
type Identity struct {
	enc hpke.PrivateKey
	sig signer
}

// NewIdentity makes fresh keys for a new account.
func NewIdentity() (*Identity, error) {
	k, err := kem().GenerateKey()
	if err != nil {
		return nil, err
	}
	s, err := newSigner()
	if err != nil {
		return nil, err
	}
	return &Identity{enc: k, sig: s}, nil
}

// EncryptionPublicKey is what other members use to give this user a vault key (1216 bytes).
func (id *Identity) EncryptionPublicKey() []byte { return id.enc.PublicKey().Bytes() }

// SigningPublicKey is what others use to check this user's signatures (SigningPublicKeySize bytes).
func (id *Identity) SigningPublicKey() []byte { return id.sig.publicKey() }

// Sign makes a hybrid signature over msg for one purpose (for example "vault head"); see Verify.
func (id *Identity) Sign(purpose string, msg []byte) ([]byte, error) {
	return id.sig.sign(purpose, msg)
}

func identityAAD(email string) []byte { return context("tuxshell-sync v1 identity", []byte(email)) }

// SealIdentity encrypts the identity with the account's UnlockKey for storage on the server.
func SealIdentity(id *Identity, keys AccountKeys, accountEmail string) ([]byte, error) {
	encSeed, err := id.enc.Bytes()
	if err != nil {
		return nil, err
	}
	edSeed, mlSeed := id.sig.seeds()
	plain := make([]byte, 0, identityLen1)
	plain = append(plain, identityV1)
	plain = append(plain, encSeed...)
	plain = append(plain, edSeed...)
	plain = append(plain, mlSeed...)
	if len(plain) != identityLen1 {
		return nil, errors.New("e2e: unexpected key seed size")
	}
	return seal(keys.UnlockKey[:], plain, identityAAD(accountEmail))
}

// OpenIdentity decrypts what SealIdentity made. A wrong password or Secret Key ends here as ErrDecrypt.
func OpenIdentity(sealed []byte, keys AccountKeys, accountEmail string) (*Identity, error) {
	plain, err := open(keys.UnlockKey[:], sealed, identityAAD(accountEmail))
	if err != nil {
		return nil, err
	}
	if len(plain) != identityLen1 || plain[0] != identityV1 {
		return nil, errors.New("e2e: unknown identity format")
	}
	k, err := kem().NewPrivateKey(plain[1:33])
	if err != nil {
		return nil, ErrDecrypt
	}
	s, err := signerFromSeeds(plain[33:65], plain[65:97])
	if err != nil {
		return nil, ErrDecrypt
	}
	return &Identity{enc: k, sig: s}, nil
}
