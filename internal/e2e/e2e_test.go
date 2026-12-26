package e2e

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// The cheapest Argon2 settings the check allows, to keep tests fast.
var testKDF = KDFParams{Alg: "argon2id", Version: 1, Memory: 64 * 1024, Time: 3, Threads: 4}

func mustSK(t *testing.T) SecretKey {
	t.Helper()
	sk, err := NewSecretKey()
	if err != nil {
		t.Fatal(err)
	}
	return sk
}

func TestSecretKeyRoundTrip(t *testing.T) {
	sk := mustSK(t)
	s := sk.String()
	if !strings.HasPrefix(s, "TS2-") || len(strings.ReplaceAll(s[4:], "-", "")) != 55 {
		t.Fatalf("format %q", s)
	}
	for _, typed := range []string{s, strings.ToLower(s), strings.ReplaceAll(s, "-", " "), " " + s + "\n"} {
		got, err := ParseSecretKey(typed)
		if err != nil || got != sk {
			t.Fatalf("ParseSecretKey(%q) = %v, %v", typed, got, err)
		}
	}
	for _, bad := range []string{"", "TS2-AAAA", "XX1-" + s[4:], s[:len(s)-1]} {
		if _, err := ParseSecretKey(bad); err == nil {
			t.Errorf("ParseSecretKey(%q) accepted", bad)
		}
	}
	// Every single-letter typo is caught by the checksum, not taken as another valid key: for certain, so it is
	// checked on many keys.
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	for range 300 {
		s := mustSK(t).String()
		for i := 4; i < len(s); i++ {
			if s[i] == '-' {
				continue
			}
			for _, c := range alphabet {
				if byte(c) == s[i] {
					continue
				}
				typo := s[:i] + string(c) + s[i+1:]
				if _, err := ParseSecretKey(typo); !errors.Is(err, ErrSecretKeyTypo) {
					t.Fatalf("typo at %d (%q): %v", i, typo, err)
				}
			}
		}
	}
	// Two neighbouring groups swapped.
	if _, err := ParseSecretKey(s[:4] + s[9:13] + "-" + s[4:8] + s[13:]); !errors.Is(err, ErrSecretKeyTypo) {
		t.Errorf("swapped groups: %v", err)
	}
}

// Keys written down by the first test builds ("TS1", SHA-256 checksum) still work and are the same key.
func TestSecretKeyV1(t *testing.T) {
	sk := mustSK(t)
	old := formatSecretKey(skPrefixV1, append(sk[:], skChecksumV1(sk[:])...))
	if !strings.HasPrefix(old, "TS1-") {
		t.Fatalf("old format %q", old)
	}
	got, err := ParseSecretKey(strings.ToLower(old))
	if err != nil || got != sk {
		t.Fatalf("TS1 key: %v, %v", got, err)
	}
	// The prefix says which checksum: a TS2 key's letters under TS1 (or the other way round) don't pass.
	if _, err := ParseSecretKey("TS1" + sk.String()[3:]); err == nil {
		t.Error("TS2 letters accepted as TS1")
	}
	if _, err := ParseSecretKey("TS2" + old[3:]); err == nil {
		t.Error("TS1 letters accepted as TS2")
	}
	// A known value, so the CRC can't change by accident.
	if got := skCRC([]byte("123456789")); got[0] != 0x31 || got[1] != 0xC3 {
		t.Errorf("CRC-16/XMODEM check value %x, want 31c3", got)
	}
}

func TestDeriveAccountKeys(t *testing.T) {
	sk := mustSK(t)
	a, err := DeriveAccountKeys("correct horse", sk, "Ana@Example.com ", testKDF)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := DeriveAccountKeys("correct horse", sk, "ana@example.com", testKDF)
	if a != b {
		t.Fatal("email case/space must not change the keys")
	}
	if a.AuthKey == a.UnlockKey {
		t.Fatal("auth and unlock keys must differ")
	}
	other, _ := DeriveAccountKeys("correct horse", mustSK(t), "ana@example.com", testKDF)
	wrongPw, _ := DeriveAccountKeys("correct horsf", sk, "ana@example.com", testKDF)
	for _, k := range []AccountKeys{other, wrongPw} {
		if k.AuthKey == a.AuthKey || k.UnlockKey == a.UnlockKey {
			t.Fatal("password and Secret Key must both matter")
		}
	}
}

func TestKDFParamsChecked(t *testing.T) {
	for _, p := range []KDFParams{
		{Alg: "argon2id", Version: 1, Memory: 1024, Time: 3, Threads: 4},
		{Alg: "argon2id", Version: 1, Memory: 65536, Time: 2, Threads: 4},
		{Alg: "argon2id", Version: 1, Memory: 512 * 1024, Time: 3, Threads: 4}, // 512 MiB: a server can't make us use that
		{Alg: "scrypt", Version: 1, Memory: 65536, Time: 3, Threads: 4},
	} {
		if _, err := DeriveAccountKeys("pw", SecretKey{}, "a@b.c", p); err == nil {
			t.Errorf("%+v accepted", p)
		}
	}
	if err := DefaultKDF.check(); err != nil {
		t.Fatal(err)
	}
}

func TestIdentitySealOpen(t *testing.T) {
	sk := mustSK(t)
	keys, _ := DeriveAccountKeys("pw", sk, "a@b.c", testKDF)
	id, err := NewIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(id.EncryptionPublicKey()); n != 1216 {
		t.Fatalf("X-Wing public key is %d bytes", n)
	}
	sealed, err := SealIdentity(id, keys, "a@b.c")
	if err != nil {
		t.Fatal(err)
	}
	if len(sealed) != 138 { // the server's test assumes this
		t.Fatalf("sealed identity is %d bytes", len(sealed))
	}
	back, err := OpenIdentity(sealed, keys, "a@b.c")
	if err != nil || !bytes.Equal(back.EncryptionPublicKey(), id.EncryptionPublicKey()) ||
		!bytes.Equal(back.SigningPublicKey(), id.SigningPublicKey()) {
		t.Fatalf("round trip: %v", err)
	}
	wrong, _ := DeriveAccountKeys("pw2", sk, "a@b.c", testKDF)
	if _, err := OpenIdentity(sealed, wrong, "a@b.c"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := OpenIdentity(sealed, keys, "x@b.c"); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("other account: %v", err)
	}
}

func TestVaultKeyWrap(t *testing.T) {
	alice, _ := NewIdentity()
	bob, _ := NewIdentity()
	vk, _ := NewVaultKey()
	w, err := WrapVaultKey(bob.EncryptionPublicKey(), "vault1", 3, vk)
	if err != nil {
		t.Fatal(err)
	}
	if len(w) != 1169 { // the server's test and size limit assume this
		t.Fatalf("wrapped key is %d bytes", len(w))
	}
	got, err := bob.UnwrapVaultKey(w, "vault1", 3)
	if err != nil || got != vk {
		t.Fatalf("bob: %v", err)
	}
	if _, err := alice.UnwrapVaultKey(w, "vault1", 3); !errors.Is(err, ErrDecrypt) {
		t.Fatal("someone else opened it")
	}
	if _, err := bob.UnwrapVaultKey(w, "vault2", 3); !errors.Is(err, ErrDecrypt) {
		t.Fatal("replayed for another vault")
	}
	if _, err := bob.UnwrapVaultKey(w, "vault1", 2); !errors.Is(err, ErrDecrypt) {
		t.Fatal("replayed for another generation")
	}
	if _, err := WrapVaultKey([]byte("short"), "v", 1, vk); err == nil {
		t.Fatal("bad public key accepted")
	}
	w2, _ := WrapVaultKey(bob.EncryptionPublicKey(), "vault1", 3, vk)
	if bytes.Equal(w, w2) {
		t.Fatal("wrapping must be randomized")
	}
}

func TestItemSealOpen(t *testing.T) {
	vk, _ := NewVaultKey()
	ref := ItemRef{VaultID: "v", ItemID: "i", Version: 2, KeyGen: 1}
	plain := []byte(`{"name":"web1","address":"10.0.0.5"}`)
	ct, err := SealItem(vk, ref, plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte("web1")) {
		t.Fatal("plaintext visible")
	}
	got, err := OpenItem(vk, ref, ct)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("round trip: %v", err)
	}
	other, _ := NewVaultKey()
	for name, try := range map[string]func() error{
		"other key":     func() error { _, err := OpenItem(other, ref, ct); return err },
		"other vault":   func() error { r := ref; r.VaultID = "w"; _, err := OpenItem(vk, r, ct); return err },
		"other item":    func() error { r := ref; r.ItemID = "j"; _, err := OpenItem(vk, r, ct); return err },
		"other version": func() error { r := ref; r.Version = 3; _, err := OpenItem(vk, r, ct); return err },
		"other keygen":  func() error { r := ref; r.KeyGen = 2; _, err := OpenItem(vk, r, ct); return err },
		"tampered": func() error {
			bad := bytes.Clone(ct)
			bad[len(bad)-1] ^= 1
			_, err := OpenItem(vk, ref, bad)
			return err
		},
		"truncated": func() error { _, err := OpenItem(vk, ref, ct[:10]); return err },
		"unknown version": func() error {
			bad := bytes.Clone(ct)
			bad[0] = 9
			_, err := OpenItem(vk, ref, bad)
			return err
		},
	} {
		if err := try(); !errors.Is(err, ErrDecrypt) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestContextIsUnambiguous(t *testing.T) {
	if bytes.Equal(context("x", []byte("ab"), []byte("c")), context("x", []byte("a"), []byte("bc"))) {
		t.Fatal("length prefixes missing")
	}
}

func TestHybridSignature(t *testing.T) {
	alice, _ := NewIdentity()
	bob, _ := NewIdentity()
	pub := alice.SigningPublicKey()
	if len(pub) != SigningPublicKeySize || SigningPublicKeySize != 1985 {
		t.Fatalf("public key %d bytes", len(pub))
	}
	msg := []byte("vault v1 seq 7 hash abc")
	sig, err := alice.Sign("vault head", msg)
	if err != nil {
		t.Fatal(err)
	}
	if len(sig) != SignatureSize || SignatureSize != 3374 {
		t.Fatalf("signature %d bytes", len(sig))
	}
	if err := Verify(pub, "vault head", msg, sig); err != nil {
		t.Fatal(err)
	}
	flip := func(i int) []byte { b := bytes.Clone(sig); b[i] ^= 1; return b }
	for name, err := range map[string]error{
		"other signer":   Verify(bob.SigningPublicKey(), "vault head", msg, sig),
		"other purpose":  Verify(pub, "membership", msg, sig),
		"other message":  Verify(pub, "vault head", []byte("vault v1 seq 8 hash abc"), sig),
		"Ed25519 broken": Verify(pub, "vault head", msg, flip(5)),
		"ML-DSA broken":  Verify(pub, "vault head", msg, flip(len(sig)-5)),
		"version byte":   Verify(pub, "vault head", msg, flip(0)),
		"truncated":      Verify(pub, "vault head", msg, sig[:100]),
		"short key":      Verify(pub[:40], "vault head", msg, sig),
	} {
		if !errors.Is(err, ErrSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Mixing halves from two valid signatures must fail too.
	other, _ := bob.Sign("vault head", msg)
	mixed := append(append([]byte{sig[0]}, sig[1:65]...), other[65:]...)
	if Verify(pub, "vault head", msg, mixed) == nil {
		t.Fatal("mixed halves verified")
	}
}

func TestVaultGrant(t *testing.T) {
	owner, _ := NewIdentity()
	server, _ := NewIdentity() // stands for anyone else, e.g. a server making its own key
	vk, _ := NewVaultKey()
	wrapped, err := WrapVaultKey(owner.EncryptionPublicKey(), "vault0000000000000001", 1, vk)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := owner.SignVaultGrant("vault0000000000000001", 1, wrapped)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyVaultGrant(owner.SigningPublicKey(), "vault0000000000000001", 1, wrapped, sig); err != nil {
		t.Fatal(err)
	}
	// A key wrapped by someone else to the owner's public key, even with their own signature, is refused.
	evil, _ := NewVaultKey()
	evilWrapped, _ := WrapVaultKey(owner.EncryptionPublicKey(), "vault0000000000000001", 1, evil)
	evilSig, _ := server.SignVaultGrant("vault0000000000000001", 1, evilWrapped)
	for name, c := range map[string]struct {
		vault   string
		gen     uint64
		wrapped []byte
		sig     []byte
	}{
		"someone else's key":   {"vault0000000000000001", 1, evilWrapped, evilSig},
		"owner sig, other key": {"vault0000000000000001", 1, evilWrapped, sig},
		"other vault":          {"vault0000000000000002", 1, wrapped, sig},
		"other generation":     {"vault0000000000000001", 2, wrapped, sig},
	} {
		if err := VerifyVaultGrant(owner.SigningPublicKey(), c.vault, c.gen, c.wrapped, c.sig); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
