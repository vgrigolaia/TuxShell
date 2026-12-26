package cloudsync

import (
	"context"
	"crypto/sha256"
	"encoding/json"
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
}

func encodeHead(h e2e.VaultHead, sig []byte) (string, error) {
	raw, err := json.Marshal(headWire{V: 1, Vault: h.VaultID, Signer: h.SignerID, Seq: h.Seq,
		Digest: b64.EncodeToString(h.Digest[:]), Sig: b64.EncodeToString(sig)})
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(raw), nil
}

func decodeHead(s string) (e2e.VaultHead, []byte, error) {
	var h e2e.VaultHead
	raw, err := b64.DecodeString(s)
	if err != nil {
		return h, nil, err
	}
	var w headWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return h, nil, err
	}
	d, err := b64.DecodeString(w.Digest)
	if err != nil || w.V != 1 || len(d) != len(h.Digest) {
		return h, nil, fmt.Errorf("unknown head format")
	}
	sig, err := b64.DecodeString(w.Sig)
	if err != nil {
		return h, nil, err
	}
	h.VaultID, h.SignerID, h.Seq = w.Vault, w.Signer, w.Seq
	copy(h.Digest[:], d)
	return h, sig, nil
}

func entryOf(itemID string, version, keyGen uint64, sealed []byte) e2e.HeadEntry {
	return e2e.HeadEntry{ID: itemID, Version: version, KeyGen: keyGen, DataHash: sha256.Sum256(sealed)}
}

// checkHead checks the head served with a pull that reached cursor. It records the newest head seq seen.
func (e *Engine) checkHead(raw string, cursor int64) error {
	v := e.Session.Personal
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
	h, sig, err := decodeHead(raw)
	if err != nil {
		return fmt.Errorf("%w: head: %w", ErrServerData, err)
	}
	if h.VaultID != v.ID || h.SignerID != e.Session.AccountID ||
		e2e.VerifyVaultHead(e.Session.Identity.SigningPublicKey(), h, sig) != nil {
		return fmt.Errorf("%w: the vault head isn't signed by this account", ErrServerData)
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

// signHead signs the vault at cursor, when the served head is older. It needs the whole vault in the remote table.
// A head_stale answer means another computer wrote meanwhile; its own head will cover this.
func (e *Engine) signHead(ctx context.Context, cursor int64) error {
	v := e.Session.Personal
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
	sig, err := e.Session.Identity.SignVaultHead(h)
	if err != nil {
		return err
	}
	raw, err := encodeHead(h, sig)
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
