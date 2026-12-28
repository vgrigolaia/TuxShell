package cloudsync

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// Signed vault heads (DESIGN.md 6). After each sync that wrote something, the app signs the vault as it is on the
// server: its seq and a digest of every item. Every pull checks the head the server serves:
//   - signed by this account for this vault (a personal vault has no other writer);
//   - not older than the newest head this computer has seen, and the server's change list reaches that seq
//     (otherwise the server serves an older copy or holds changes back: ErrRollback);
//   - when it is at the same seq as what was just pulled, its digest matches the items served (nothing dropped,
//     swapped or replayed).
// A new computer trusts the first head it sees; later ones must not go back.

type headWire struct {
	V      int    `json:"v"`
	Vault  string `json:"vault"`
	Signer string `json:"signer"`
	Seq    uint64 `json:"seq"`
	Digest string `json:"digest"`
	Sig    string `json:"sig"`
	// The newest log record the signer knew; only in heads of team vaults (v 2).
	LogSeq  uint64 `json:"logSeq,omitempty"`
	LogHash string `json:"logHash,omitempty"`
}

const (
	headPersonal = 1
	headTeam     = 2
)

func encodeHead(h e2e.VaultHead, sig []byte) (string, error) {
	return encodeWire(headWire{V: headPersonal}, h, sig)
}

func encodeTeamHead(h e2e.TeamHead, sig []byte) (string, error) {
	return encodeWire(headWire{V: headTeam, LogSeq: h.LogSeq, LogHash: b64.EncodeToString(h.LogHash[:])}, h.VaultHead, sig)
}

func encodeWire(w headWire, h e2e.VaultHead, sig []byte) (string, error) {
	w.Vault, w.Signer, w.Seq = h.VaultID, h.SignerID, h.Seq
	w.Digest, w.Sig = b64.EncodeToString(h.Digest[:]), b64.EncodeToString(sig)
	raw, err := json.Marshal(w)
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(raw), nil
}

func decodeHead(s string) (e2e.VaultHead, []byte, error) {
	h, sig, err := decodeWire(s, headPersonal)
	return h.VaultHead, sig, err
}

func decodeWire(s string, version int) (e2e.TeamHead, []byte, error) {
	var h e2e.TeamHead
	raw, err := b64.DecodeString(s)
	if err != nil {
		return h, nil, err
	}
	var w headWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return h, nil, err
	}
	d, err := b64.DecodeString(w.Digest)
	if err != nil || w.V != version || len(d) != len(h.Digest) {
		return h, nil, fmt.Errorf("unknown head format")
	}
	sig, err := b64.DecodeString(w.Sig)
	if err != nil {
		return h, nil, err
	}
	h.VaultID, h.SignerID, h.Seq = w.Vault, w.Signer, w.Seq
	copy(h.Digest[:], d)
	if version == headTeam {
		lh, err := b64.DecodeString(w.LogHash)
		if err != nil || len(lh) != len(h.LogHash) {
			return h, nil, fmt.Errorf("unknown head format")
		}
		h.LogSeq = w.LogSeq
		copy(h.LogHash[:], lh)
	}
	return h, sig, nil
}

func entryOf(itemID string, version, keyGen uint64, sealed []byte) e2e.HeadEntry {
	return e2e.HeadEntry{ID: itemID, Version: version, KeyGen: keyGen, DataHash: sha256.Sum256(sealed)}
}

// openHead checks who signed a head. ok is false for one that says nothing anymore: its signer was removed from the
// team since. The next writer signs a new one.
func (e *Engine) openHead(raw string) (h e2e.VaultHead, ok bool, err error) {
	v := e.Vault
	if v.Team == nil {
		h, sig, err := decodeHead(raw)
		if err != nil {
			return h, false, fmt.Errorf("%w: head: %w", ErrServerData, err)
		}
		if h.VaultID != v.ID || h.SignerID != e.Session.AccountID ||
			e2e.VerifyVaultHead(e.Session.Identity.SigningPublicKey(), h, sig) != nil {
			return h, false, fmt.Errorf("%w: the vault head isn't signed by this account", ErrServerData)
		}
		return h, true, nil
	}
	th, sig, err := decodeWire(raw, headTeam)
	if err != nil {
		return th.VaultHead, false, fmt.Errorf("%w: head: %w", ErrServerData, err)
	}
	if th.VaultID != v.ID {
		return th.VaultHead, false, fmt.Errorf("%w: the head is of another vault", ErrServerData)
	}
	switch err := v.Team.CheckHead(th, sig); {
	case errors.Is(err, e2e.ErrNotWriter):
		return th.VaultHead, false, nil
	case err != nil:
		return th.VaultHead, false, fmt.Errorf("%w: head: %w", ErrServerData, err)
	}
	return th.VaultHead, true, nil
}

// checkHead checks the head served with a pull that reached cursor. It records the newest head seq seen.
func (e *Engine) checkHead(raw string, cursor int64) error {
	v := e.Vault
	seen, err := e.State.headSeq(v.ID)
	if err != nil {
		return err
	}
	e.headSeq = 0
	if uint64(cursor) < seen {
		return fmt.Errorf("%w: changes stop at %d, the signed head said %d", ErrRollback, cursor, seen)
	}
	if raw == "" {
		if seen > 0 {
			return fmt.Errorf("%w: the signed head is gone", ErrRollback)
		}
		return nil
	}
	h, ok, err := e.openHead(raw)
	if err != nil || !ok {
		return err
	}
	if h.Seq < seen {
		return fmt.Errorf("%w: head %d, already seen %d", ErrRollback, h.Seq, seen)
	}
	if h.Seq == uint64(cursor) {
		ready, err := e.State.remoteReady(v.ID)
		if err != nil {
			return err
		}
		if ready {
			d, err := e.State.remoteDigest(v.ID)
			if err != nil {
				return err
			}
			if d != h.Digest {
				return fmt.Errorf("%w: the items don't match the signed head", ErrServerData)
			}
		}
	}
	// h.Seq > cursor: another computer wrote and signed after this pull read the items; the next pull checks it.
	e.headSeq = h.Seq
	if h.Seq > seen {
		return e.State.setHeadSeq(v.ID, h.Seq)
	}
	return nil
}

func (e *Engine) sealHead(h e2e.VaultHead) (string, error) {
	if t := e.Vault.Team; t != nil {
		th, sig, err := t.SignHead(e.Session.Identity, h)
		if err != nil {
			return "", err
		}
		return encodeTeamHead(th, sig)
	}
	sig, err := e.Session.Identity.SignVaultHead(h)
	if err != nil {
		return "", err
	}
	return encodeHead(h, sig)
}

// signHead signs the vault at cursor, when the served head is older. It needs the whole vault in the remote table.
// A head_stale answer means another computer wrote meanwhile; its own head will cover this.
func (e *Engine) signHead(ctx context.Context, cursor int64) error {
	v := e.Vault
	if cursor <= 0 || e.headSeq >= uint64(cursor) {
		return nil
	}
	if ready, err := e.State.remoteReady(v.ID); err != nil || !ready {
		return err
	}
	d, err := e.State.remoteDigest(v.ID)
	if err != nil {
		return err
	}
	h := e2e.VaultHead{VaultID: v.ID, SignerID: e.Session.AccountID, Seq: uint64(cursor), Digest: d}
	raw, err := e.sealHead(h)
	if err != nil {
		return err
	}
	err = e.Client.putHead(ctx, v.ID, h.Seq, raw)
	if IsCode(err, "head_stale") {
		return nil
	}
	if err != nil {
		return err
	}
	e.headSeq = h.Seq
	return e.State.setHeadSeq(v.ID, h.Seq)
}
