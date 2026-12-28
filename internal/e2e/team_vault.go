package e2e

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
)

// ErrNotWriter means an item or head is by someone who may not write to the vault (anymore).
var ErrNotWriter = errors.New("e2e: the author can't write to this vault")

// vaultKeyCheck commits to a vault key. The key is random, so the hash tells nothing about it.
func vaultKeyCheck(teamID, vaultID string, gen uint64, key VaultKey) []byte {
	h := sha256.Sum256(context("tuxshell-sync v1 team vault key check", []byte(teamID), []byte(vaultID), u64(gen), key[:]))
	return h[:]
}

func vaultNameAAD(teamID, vaultID string, gen uint64) []byte {
	return context("tuxshell-sync v1 team vault name", []byte(teamID), []byte(vaultID), u64(gen))
}

func sealVaultName(teamID, vaultID string, gen uint64, key VaultKey, name string) ([]byte, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	return seal(key[:], []byte(name), vaultNameAAD(teamID, vaultID, gen))
}

// OpenVaultName reads a vault's name.
func (t *Team) OpenVaultName(vaultID string, key VaultKey) (string, error) {
	v, ok := t.Vaults[vaultID]
	if !ok {
		return "", ErrDecrypt
	}
	name, err := open(key[:], v.Name, vaultNameAAD(t.ID, vaultID, v.KeyGen))
	if err != nil {
		return "", err
	}
	return string(name), checkName(string(name))
}

// KeyedVault is a new vault key with what goes to the server: the log record and the key wrapped for each member who
// may read the vault, by account.
type KeyedVault struct {
	Record  SignedRecord
	Team    *Team // after Record
	Key     VaultKey
	KeyGen  uint64
	Wrapped map[string][]byte
}

// CreateVault makes a vault in the team.
func (t *Team) CreateVault(id *Identity, account string, at int64, vaultID, name string) (KeyedVault, error) {
	key, err := NewVaultKey()
	if err != nil {
		return KeyedVault{}, err
	}
	return t.newKey(id, account, at, TeamRecord{Type: TeamCreateVault, Vault: vaultID, KeyGen: 1}, name, key)
}

// RotateVaultKey makes next (from NewVaultKey) the key of a vault, for the members it has now. Every item must be
// sealed again with it (SealTeamItem, signed by the admin who rotates), and the server swaps record, keys and items in
// at once. If another record comes first, the same key can be tried again on the team after it: nobody has it yet.
func (t *Team) RotateVaultKey(id *Identity, account string, at int64, vaultID string, old, next VaultKey) (KeyedVault, error) {
	name, err := t.OpenVaultName(vaultID, old)
	if err != nil {
		return KeyedVault{}, err
	}
	return t.newKey(id, account, at, TeamRecord{Type: TeamRotateKey, Vault: vaultID, KeyGen: t.Vaults[vaultID].KeyGen + 1}, name, next)
}

func (t *Team) newKey(id *Identity, account string, at int64, r TeamRecord, name string, key VaultKey) (KeyedVault, error) {
	var err error
	r.KeyCheck = vaultKeyCheck(t.ID, r.Vault, r.KeyGen, key)
	if r.VaultName, err = sealVaultName(t.ID, r.Vault, r.KeyGen, key, name); err != nil {
		return KeyedVault{}, err
	}
	s, n, err := t.Sign(id, account, at, r)
	if err != nil {
		return KeyedVault{}, err
	}
	out := KeyedVault{Record: s, Team: n, Key: key, KeyGen: r.KeyGen, Wrapped: map[string][]byte{}}
	for a := range n.Members {
		if n.Access(a, r.Vault) == AccessNone {
			continue
		}
		if out.Wrapped[a], err = n.WrapFor(a, r.Vault, key); err != nil {
			return KeyedVault{}, err
		}
	}
	return out, nil
}

// RenameVault makes the record that renames a vault.
func (t *Team) RenameVault(id *Identity, account string, at int64, vaultID string, key VaultKey, name string) (SignedRecord, *Team, error) {
	if err := t.checkVaultKey(vaultID, key); err != nil {
		return SignedRecord{}, nil, err
	}
	sealed, err := sealVaultName(t.ID, vaultID, t.Vaults[vaultID].KeyGen, key, name)
	if err != nil {
		return SignedRecord{}, nil, err
	}
	return t.Sign(id, account, at, TeamRecord{Type: TeamRenameVault, Vault: vaultID, VaultName: sealed})
}

func (t *Team) checkVaultKey(vaultID string, key VaultKey) error {
	v, ok := t.Vaults[vaultID]
	if !ok || subtle.ConstantTimeCompare(v.KeyCheck, vaultKeyCheck(t.ID, vaultID, v.KeyGen, key)) != 1 {
		return ErrDecrypt
	}
	return nil
}

// WrapFor encrypts a vault's current key for a member who may read it (one just added, or given access).
func (t *Team) WrapFor(account, vaultID string, key VaultKey) ([]byte, error) {
	if err := t.checkVaultKey(vaultID, key); err != nil {
		return nil, err
	}
	if t.Access(account, vaultID) == AccessNone {
		return nil, errors.New("e2e: this member can't read the vault")
	}
	return WrapVaultKey(t.Members[account].EncKey, vaultID, t.Vaults[vaultID].KeyGen, key)
}

// OpenVaultKey opens the current key of a vault, wrapped for id, and checks that it is the one the log names. So it
// doesn't matter who wrapped it: a server can't hand out a key of its own.
func (t *Team) OpenVaultKey(id *Identity, vaultID string, wrapped []byte) (VaultKey, error) {
	key, err := id.UnwrapVaultKey(wrapped, vaultID, t.Vaults[vaultID].KeyGen)
	if err != nil {
		return VaultKey{}, err
	}
	if err := t.checkVaultKey(vaultID, key); err != nil {
		return VaultKey{}, err
	}
	return key, nil
}

// Items of a team vault carry their author's signature inside the encryption. Everyone who can read the vault has its
// key, so the encryption alone doesn't show that the author may write.

const (
	teamItemV1      = 1
	teamItemPurpose = "team item"
)

func teamItemMessage(teamID, author string, ref ItemRef, plaintext []byte) []byte {
	return context("tuxshell-sync v1 team item", []byte(teamID), []byte(author), []byte(ref.VaultID), []byte(ref.ItemID),
		u64(ref.Version), u64(ref.KeyGen), plaintext)
}

// SealTeamItem signs an item as author and encrypts it.
// Inside: version byte ‖ length of the author ‖ author ‖ signature ‖ plaintext.
func SealTeamItem(teamID string, id *Identity, author string, key VaultKey, ref ItemRef, plaintext []byte) ([]byte, error) {
	if !idRe.MatchString(author) {
		return nil, errors.New("e2e: bad author")
	}
	sig, err := id.Sign(teamItemPurpose, teamItemMessage(teamID, author, ref, plaintext))
	if err != nil {
		return nil, err
	}
	in := make([]byte, 0, 2+len(author)+len(sig)+len(plaintext))
	in = append(in, teamItemV1, byte(len(author)))
	in = append(in, author...)
	in = append(in, sig...)
	return SealItem(key, ref, append(in, plaintext...))
}

// OpenItem decrypts an item of a team vault and checks its author's signature and right to write. ErrNotWriter means
// the author isn't a writer now: an item left by someone who was removed, until the key is rotated, or a forgery.
// The two can't be told apart from the item alone, so it must not be used.
func (t *Team) OpenItem(key VaultKey, ref ItemRef, sealed []byte) (plaintext []byte, author string, err error) {
	return t.openItem(key, ref, sealed, false)
}

// OpenLeftItem is OpenItem for the admin who rotates the key: it also opens items signed by someone who could write to
// the vault once and no longer may. That proves who wrote it, not that they did before they lost the right.
func (t *Team) OpenLeftItem(key VaultKey, ref ItemRef, sealed []byte) (plaintext []byte, author string, err error) {
	return t.openItem(key, ref, sealed, true)
}

func (t *Team) openItem(key VaultKey, ref ItemRef, sealed []byte, left bool) (plaintext []byte, author string, err error) {
	if v, ok := t.Vaults[ref.VaultID]; !ok || ref.KeyGen != v.KeyGen {
		return nil, "", ErrDecrypt
	}
	in, err := OpenItem(key, ref, sealed)
	if err != nil {
		return nil, "", err
	}
	if len(in) < 2 || in[0] != teamItemV1 || len(in) < 2+int(in[1])+SignatureSize {
		return nil, "", ErrDecrypt
	}
	n := 2 + int(in[1])
	author = string(in[2:n])
	sig, plaintext := in[n:n+SignatureSize], in[n+SignatureSize:]
	sigKey := t.Members[author].SigKey
	if t.Access(author, ref.VaultID) != AccessWrite {
		if sigKey = t.writers[writerKey(ref.VaultID, author)]; !left || sigKey == nil {
			return nil, author, ErrNotWriter
		}
	}
	if err := Verify(sigKey, teamItemPurpose, teamItemMessage(t.ID, author, ref, plaintext), sig); err != nil {
		return nil, author, err
	}
	return plaintext, author, nil
}

// TeamHead is a vault head (see VaultHead) that also names the newest log record its signer knew. If the server shows
// members different logs, their heads disagree with each other's log.
type TeamHead struct {
	VaultHead
	LogSeq  uint64
	LogHash [32]byte
}

var (
	// ErrLogBehind means a head names a newer record than this log has: get the log again. If it's still behind, the
	// server is holding records back.
	ErrLogBehind = errors.New("e2e: the team log is older than a vault that uses it")
	// ErrLogForked means a head names another record at the same place: the server shows members different logs.
	ErrLogForked = errors.New("e2e: another member has a different team log")
)

const teamHeadPurpose = "team vault head"

func teamHeadMessage(teamID string, h TeamHead) []byte {
	return context("tuxshell-sync v1 team vault head", []byte(teamID), []byte(h.VaultID), []byte(h.SignerID), u64(h.Seq), h.Digest[:],
		u64(h.LogSeq), h.LogHash[:])
}

// SignHead signs a vault's state as this log's newest record knows it.
func (t *Team) SignHead(id *Identity, h VaultHead) (TeamHead, []byte, error) {
	if t.Access(h.SignerID, h.VaultID) != AccessWrite || !t.Is(h.SignerID, id) {
		return TeamHead{}, nil, ErrNotWriter
	}
	th := TeamHead{VaultHead: h, LogSeq: t.Seq(), LogHash: t.Hash()}
	sig, err := id.Sign(teamHeadPurpose, teamHeadMessage(t.ID, th))
	return th, sig, err
}

// CheckHead checks a head's signature, its signer's right to write, and that the signer had the same log.
func (t *Team) CheckHead(h TeamHead, sig []byte) error {
	m, ok := t.Members[h.SignerID]
	if !ok {
		if h.LogSeq > t.Seq() {
			return ErrLogBehind // perhaps by someone added since
		}
		return ErrNotWriter
	}
	if err := Verify(m.SigKey, teamHeadPurpose, teamHeadMessage(t.ID, h), sig); err != nil {
		return err
	}
	if h.LogSeq > t.Seq() {
		return ErrLogBehind
	}
	if !t.Contains(h.LogSeq, h.LogHash) {
		return ErrLogForked
	}
	if t.Access(h.SignerID, h.VaultID) != AccessWrite {
		return ErrNotWriter
	}
	return nil
}
