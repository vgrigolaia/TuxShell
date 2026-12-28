package e2e

import (
	"bytes"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/hpke"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// Inviting someone to a team. The admin's app makes a random code, which the admin sends over a channel they trust.
// The server gets only ID(), so it can't join by itself. The invited person's app sends its public keys with a MAC
// made from the code, so the server can't swap them. Only the admin who made the invite can approve it: the code stays
// between the two, and the new member can check that this very admin signed them in (CheckJoined).

// InviteCode is what the admin sends to the person they invite.
type InviteCode struct {
	Secret  [32]byte
	Team    [32]byte // the team's id, as bytes
	Inviter [32]byte // fingerprint of the admin's signing key
}

const (
	invitePrefix = "TSI1"
	inviteLen    = 3 * 32
)

var (
	// ErrInviteTypo means the text looks like an invite code, but part of it is wrong or missing.
	ErrInviteTypo = errors.New("the invite code is incomplete or has a typo")
	// ErrInvite means a request to join doesn't fit the invite.
	ErrInvite = errors.New("e2e: the request doesn't fit the invite")
)

// keyFingerprint is a hash of a signing key.
func keyFingerprint(sigKey []byte) [32]byte {
	return sha256.Sum256(context("tuxshell-sync v1 key fingerprint", sigKey))
}

// String formats the code: "TSI1-" then base32 letters in groups of 4, ending with a checksum (CRC-16).
func (c InviteCode) String() string {
	raw := make([]byte, 0, inviteLen+skCheckLen)
	raw = append(raw, c.Secret[:]...)
	raw = append(raw, c.Team[:]...)
	raw = append(raw, c.Inviter[:]...)
	return formatSecretKey(invitePrefix, append(raw, skCRC(raw)...))
}

// ParseInviteCode reads a code as pasted. Case, spaces and dashes don't matter.
func ParseInviteCode(s string) (InviteCode, error) {
	var c InviteCode
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "", "\n", "", "\r", "", "\t", "").Replace(s))
	body, ok := strings.CutPrefix(s, invitePrefix)
	if !ok {
		return c, errors.New("not a TuxShell invite code")
	}
	raw, err := skEncoding.DecodeString(body)
	if err != nil || len(raw) != inviteLen+skCheckLen || skEncoding.EncodeToString(raw) != body ||
		subtle.ConstantTimeCompare(raw[inviteLen:], skCRC(raw[:inviteLen])) != 1 {
		return c, ErrInviteTypo
	}
	copy(c.Secret[:], raw)
	copy(c.Team[:], raw[32:])
	copy(c.Inviter[:], raw[64:])
	return c, nil
}

// TeamID is the team the code is for.
func (c InviteCode) TeamID() string { return base64.RawURLEncoding.EncodeToString(c.Team[:]) }

func (c InviteCode) derive(label string) []byte {
	k, err := hkdf.Key(sha256.New, c.Secret[:], c.Team[:], "tuxshell-sync v1 invite "+label, KeySize)
	if err != nil {
		panic(err) // only for an impossible output length
	}
	return k
}

// ID is how the server knows the invite. Whoever has it can ask to join, so the server should store only a hash.
func (c InviteCode) ID() []byte { return c.derive("id") }

// tag names the invite in the log, so it can be used once.
func (c InviteCode) tag() []byte {
	h := sha256.Sum256(context("tuxshell-sync v1 invite tag", c.ID()))
	return h[:]
}

// Invite is what the admin's app keeps about an invite it made.
type Invite struct {
	Email   string        `json:"email"`
	Role    Role          `json:"role"`
	Access  []VaultAccess `json:"access,omitempty"`
	Expires int64         `json:"expires"` // unix seconds
	Code    InviteCode    `json:"code"`
}

// NewInvite makes an invite by account, who must be allowed to add someone with this role and access.
func (t *Team) NewInvite(id *Identity, account, email string, role Role, access []VaultAccess, expires int64) (Invite, error) {
	in := Invite{Email: normEmail(email), Role: role, Access: access, Expires: expires}
	m := t.Members[account]
	if !t.Is(account, id) || !m.isAdmin() || (role == RoleAdmin && m.Role != RoleOwner) || t.Deleted {
		return in, badLog("%s may not invite this member", account)
	}
	if _, err := t.accessList(role, access); err != nil {
		return in, err
	}
	raw, err := base64.RawURLEncoding.DecodeString(t.ID)
	if err != nil || len(raw) != len(in.Code.Team) {
		return in, badLog("bad team id")
	}
	copy(in.Code.Team[:], raw)
	in.Code.Inviter = keyFingerprint(id.SigningPublicKey())
	_, err = rand.Read(in.Code.Secret[:])
	return in, err
}

const (
	inviteNoteV1      = 1
	inviteNotePurpose = "invite note"
)

func inviteNoteInfo(teamID string) []byte {
	return context("tuxshell-sync v1 invite note", []byte(teamID))
}

// SealInvite encrypts an invite for the admin who made it, so all their computers can approve it. It is signed too:
// anyone can encrypt to a public key, and the server must not be able to make up an invite.
func SealInvite(id *Identity, in Invite) ([]byte, error) {
	plain, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	info := inviteNoteInfo(in.Code.TeamID())
	sig, err := id.Sign(inviteNotePurpose, append(info[:len(info):len(info)], plain...))
	if err != nil {
		return nil, err
	}
	ct, err := hpke.Seal(id.enc.PublicKey(), hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), info, append(sig, plain...))
	if err != nil {
		return nil, err
	}
	return append([]byte{inviteNoteV1}, ct...), nil
}

// OpenInvite opens what SealInvite made for this team.
func OpenInvite(id *Identity, teamID string, sealed []byte) (Invite, error) {
	var in Invite
	if len(sealed) < 2 || sealed[0] != inviteNoteV1 {
		return in, ErrDecrypt
	}
	info := inviteNoteInfo(teamID)
	raw, err := hpke.Open(id.enc, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), info, sealed[1:])
	if err != nil || len(raw) < SignatureSize {
		return in, ErrDecrypt
	}
	sig, plain := raw[:SignatureSize], raw[SignatureSize:]
	if err := Verify(id.SigningPublicKey(), inviteNotePurpose, append(info[:len(info):len(info)], plain...), sig); err != nil {
		return in, err
	}
	if err := json.Unmarshal(plain, &in); err != nil {
		return in, ErrDecrypt
	}
	if in.Code.TeamID() != teamID {
		return in, ErrDecrypt
	}
	return in, nil
}

// JoinRequest is what the invited person's app sends.
type JoinRequest struct {
	Account string `json:"account"`
	Email   string `json:"email"`
	EncKey  []byte `json:"encKey"`
	SigKey  []byte `json:"sigKey"`
	MAC     []byte `json:"mac"`
}

func (c InviteCode) mac(r JoinRequest) []byte {
	h := hmac.New(sha256.New, c.derive("mac"))
	h.Write(context("tuxshell-sync v1 join", c.Team[:], []byte(r.Account), []byte(normEmail(r.Email)), r.EncKey, r.SigKey))
	return h.Sum(nil)
}

// Join makes the request to join with a code.
func (c InviteCode) Join(id *Identity, account, email string) JoinRequest {
	r := JoinRequest{Account: account, Email: normEmail(email), EncKey: id.EncryptionPublicKey(), SigKey: id.SigningPublicKey()}
	r.MAC = c.mac(r)
	return r
}

// SafetyCode is 20 digits that both sides can compare by phone: they match only if the admin got this person's own
// keys. It matters when someone else may have seen the invite code.
func (c InviteCode) SafetyCode(r JoinRequest) string {
	h := sha256.Sum256(context("tuxshell-sync v1 safety code", c.Team[:], c.Inviter[:], []byte(r.Account), r.EncKey, r.SigKey))
	n := new(big.Int).SetBytes(h[:])
	s := fmt.Sprintf("%020d", n.Mod(n, new(big.Int).Exp(big.NewInt(10), big.NewInt(20), nil)))
	return s[:4] + " " + s[4:8] + " " + s[8:12] + " " + s[12:16] + " " + s[16:]
}

// Check checks a request against the invite, before the admin is asked to approve it. now is in unix seconds.
func (in Invite) Check(r JoinRequest, now int64) error {
	if !hmac.Equal(r.MAC, in.Code.mac(r)) || normEmail(r.Email) != in.Email {
		return ErrInvite
	}
	if now > in.Expires {
		return errors.New("the invite has expired")
	}
	return nil
}

// Approve signs the person into the team. account must be the admin who made the invite.
func (t *Team) Approve(id *Identity, account string, at int64, in Invite, r JoinRequest) (SignedRecord, *Team, error) {
	if err := in.Check(r, at); err != nil {
		return SignedRecord{}, nil, err
	}
	if in.Code.TeamID() != t.ID || in.Code.Inviter != keyFingerprint(id.SigningPublicKey()) {
		return SignedRecord{}, nil, ErrInvite
	}
	return t.Sign(id, account, at, TeamRecord{Type: TeamAddMember, Account: r.Account, EmailTag: EmailTag(r.Account, r.Email),
		EncKey: r.EncKey, SigKey: r.SigKey, Invite: in.Code.tag(), Role: in.Role, Access: in.Access})
}

// JoinProof is what a member's own computers keep to recognize a team: the server can list any team, but not one this
// proof fits. It holds nothing secret.
type JoinProof struct {
	Team string `json:"team"`
	// Inviter is the fingerprint of the signing key of the admin who sent the code; the member's own if they made the
	// team.
	Inviter []byte `json:"inviter"`
	Invite  []byte `json:"invite,omitempty"` // how the log names the invite; empty if they made the team
}

// Proof is the proof for joining with this code.
func (c InviteCode) Proof() JoinProof {
	return JoinProof{Team: c.TeamID(), Inviter: append([]byte(nil), c.Inviter[:]...), Invite: c.tag()}
}

// FounderProof is the proof for a team that id made.
func FounderProof(id *Identity, teamID string) JoinProof {
	fp := keyFingerprint(id.SigningPublicKey())
	return JoinProof{Team: teamID, Inviter: fp[:]}
}

// CheckProof is a member's check of the team they got: it has their own keys, and the admin who sent the code signed
// them in (or they made the team). That signature covers the log up to that point, so the server can't show an old or
// forked one to someone new.
func (t *Team) CheckProof(p JoinProof, id *Identity, account string) error {
	if t.ID != p.Team || !t.Is(account, id) {
		return ErrInvite
	}
	if a, ok := t.added[account]; !ok || !bytes.Equal(a.signer[:], p.Inviter) || a.invite != string(p.Invite) {
		return ErrInvite
	}
	return nil
}

// CheckJoined is CheckProof with the code itself.
func (t *Team) CheckJoined(c InviteCode, id *Identity, account string) error {
	return t.CheckProof(c.Proof(), id, account)
}
