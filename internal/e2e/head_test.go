package e2e

import (
	"crypto/sha256"
	"testing"
)

func TestVaultHead(t *testing.T) {
	id, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	other, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	a := HeadEntry{ID: "a", Version: 2, KeyGen: 1, DataHash: sha256.Sum256([]byte("one"))}
	b := HeadEntry{ID: "b", Version: 1, KeyGen: 1, DataHash: sha256.Sum256([]byte("two"))}
	d := HeadDigest([]HeadEntry{a, b})
	if HeadDigest([]HeadEntry{b, a}) != d {
		t.Fatal("digest depends on order")
	}
	for name, items := range map[string][]HeadEntry{
		"missing item":  {a},
		"older version": {{ID: "a", Version: 1, KeyGen: 1, DataHash: a.DataHash}, b},
		"other data":    {{ID: "a", Version: 2, KeyGen: 1, DataHash: sha256.Sum256([]byte("x"))}, b},
		"other key gen": {{ID: "a", Version: 2, KeyGen: 2, DataHash: a.DataHash}, b},
		"none":          nil,
	} {
		if HeadDigest(items) == d {
			t.Errorf("%s: same digest", name)
		}
	}

	h := VaultHead{VaultID: "v1", SignerID: "acc", Seq: 7, Digest: d}
	sig, err := id.SignVaultHead(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyVaultHead(id.SigningPublicKey(), h, sig); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]VaultHead{
		"vault":  {VaultID: "v2", SignerID: "acc", Seq: 7, Digest: d},
		"signer": {VaultID: "v1", SignerID: "acc2", Seq: 7, Digest: d},
		"seq":    {VaultID: "v1", SignerID: "acc", Seq: 6, Digest: d},
		"digest": {VaultID: "v1", SignerID: "acc", Seq: 7},
	} {
		if VerifyVaultHead(id.SigningPublicKey(), bad, sig) == nil {
			t.Errorf("changed %s still verifies", name)
		}
	}
	if VerifyVaultHead(other.SigningPublicKey(), h, sig) == nil {
		t.Error("another key verifies")
	}
	// A grant signature over the same bytes must not pass as a head (purposes are separate).
	grant, err := id.Sign(grantPurpose, headMessage(h))
	if err != nil {
		t.Fatal(err)
	}
	if VerifyVaultHead(id.SigningPublicKey(), h, grant) == nil {
		t.Error("a signature for another purpose verifies as a head")
	}
}
