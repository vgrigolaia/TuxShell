package e2e

import (
	"crypto/sha256"
	"sort"
)

// A vault head is a member's signature over the whole vault at one point: its id, the change counter (seq) and a
// digest of every item the server holds (id, version, key generation and a hash of the ciphertext). Items alone are
// sealed one by one, so a server could still serve an older copy of the vault, hold back changes, or drop a
// deletion; a head that doesn't match what was served shows it.

const headPurpose = "vault head"

// VaultHead is what a head signature covers.
type VaultHead struct {
	VaultID  string
	SignerID string // the account that signed (the owner for a personal vault)
	Seq      uint64
	Digest   [32]byte
}

func headMessage(h VaultHead) []byte {
	return context("tuxshell-sync v1 vault head", []byte(h.VaultID), []byte(h.SignerID), u64(h.Seq), h.Digest[:])
}

// SignVaultHead signs a vault head.
func (id *Identity) SignVaultHead(h VaultHead) ([]byte, error) {
	return id.Sign(headPurpose, headMessage(h))
}

// VerifyVaultHead checks a head signature made with SignVaultHead by the holder of signingPublicKey.
func VerifyVaultHead(signingPublicKey []byte, h VaultHead, sig []byte) error {
	return Verify(signingPublicKey, headPurpose, headMessage(h), sig)
}

// HeadEntry is one item as the server holds it. DataHash is SHA-256 of the sealed item (or sealed tombstone).
type HeadEntry struct {
	ID       string
	Version  uint64
	KeyGen   uint64
	DataHash [32]byte
}

// HeadDigest hashes a vault's items in item id order, so every member that holds the same items gets the same
// digest whatever order they arrived in.
func HeadDigest(items []HeadEntry) [32]byte {
	sorted := append([]HeadEntry(nil), items...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	h := sha256.New()
	h.Write(context("tuxshell-sync v1 head digest", u64(uint64(len(sorted)))))
	for _, it := range sorted {
		h.Write(context("item", []byte(it.ID), u64(it.Version), u64(it.KeyGen), it.DataHash[:]))
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}
