package e2e

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"errors"
)

// Hybrid signatures: ML-DSA-65 (FIPS 204) and Ed25519 over the same message. A signature is valid only when both
// verify, so it holds as long as either algorithm does: Ed25519 if ML-DSA turns out weak, ML-DSA once quantum
// computers can forge Ed25519.

const sigV1 = 1

// SigningPublicKeySize is version byte ‖ Ed25519 public key ‖ ML-DSA-65 public key.
const SigningPublicKeySize = 1 + ed25519.PublicKeySize + mldsa.MLDSA65PublicKeySize

// SignatureSize is version byte ‖ Ed25519 signature ‖ ML-DSA-65 signature.
const SignatureSize = 1 + ed25519.SignatureSize + mldsa.MLDSA65SignatureSize

// ErrSignature is returned for any signature that doesn't verify.
var ErrSignature = errors.New("e2e: bad signature")

const mldsaContext = "tuxshell-sync v1"

// signer holds both private keys.
type signer struct {
	ed ed25519.PrivateKey
	ml *mldsa.PrivateKey
}

func newSigner() (signer, error) {
	var seed [2 * 32]byte
	if _, err := rand.Read(seed[:]); err != nil {
		return signer{}, err
	}
	return signerFromSeeds(seed[:32], seed[32:])
}

func signerFromSeeds(edSeed, mlSeed []byte) (signer, error) {
	ml, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), mlSeed)
	if err != nil {
		return signer{}, err
	}
	return signer{ed: ed25519.NewKeyFromSeed(edSeed), ml: ml}, nil
}

func (s signer) seeds() (edSeed, mlSeed []byte) { return s.ed.Seed(), s.ml.Bytes() }

func (s signer) publicKey() []byte {
	out := make([]byte, 0, SigningPublicKeySize)
	out = append(out, sigV1)
	out = append(out, s.ed.Public().(ed25519.PublicKey)...)
	return append(out, s.ml.PublicKey().Bytes()...)
}

// signedMessage separates purposes ("membership", "vault head", …) so a signature made for one can't be reused for
// another, and binds the version byte so the two halves can't be mixed with another scheme.
func signedMessage(purpose string, msg []byte) []byte {
	return context("tuxshell-sync v1 sig", []byte{sigV1}, []byte(purpose), msg)
}

func (s signer) sign(purpose string, msg []byte) ([]byte, error) {
	m := signedMessage(purpose, msg)
	mlSig, err := s.ml.Sign(nil, m, &mldsa.Options{Context: mldsaContext})
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, SignatureSize)
	out = append(out, sigV1)
	out = append(out, ed25519.Sign(s.ed, m)...)
	return append(out, mlSig...), nil
}

// validSigningKey reports whether b is a signing public key this version can use.
func validSigningKey(b []byte) bool {
	if len(b) != SigningPublicKeySize || b[0] != sigV1 {
		return false
	}
	_, err := mldsa.NewPublicKey(mldsa.MLDSA65(), b[1+ed25519.PublicKeySize:])
	return err == nil
}

// Verify checks a hybrid signature made by Identity.Sign with the same purpose.
func Verify(signingPublicKey []byte, purpose string, msg, sig []byte) error {
	if len(signingPublicKey) != SigningPublicKeySize || signingPublicKey[0] != sigV1 ||
		len(sig) != SignatureSize || sig[0] != sigV1 {
		return ErrSignature
	}
	edPub := ed25519.PublicKey(signingPublicKey[1 : 1+ed25519.PublicKeySize])
	mlPub, err := mldsa.NewPublicKey(mldsa.MLDSA65(), signingPublicKey[1+ed25519.PublicKeySize:])
	if err != nil {
		return ErrSignature
	}
	m := signedMessage(purpose, msg)
	edOK := ed25519.Verify(edPub, m, sig[1:1+ed25519.SignatureSize])
	mlErr := mldsa.Verify(mlPub, m, sig[1+ed25519.SignatureSize:], &mldsa.Options{Context: mldsaContext})
	if !edOK || mlErr != nil {
		return ErrSignature
	}
	return nil
}
