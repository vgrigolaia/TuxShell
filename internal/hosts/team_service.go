package hosts

import (
	"errors"

	"github.com/vgrigolaia/tuxshell/internal/applock"
)

// ErrReadOnly means the member may look at and use a vault, but not change it.
var ErrReadOnly = errors.New("you can use the hosts of this vault, but not change them")

// writable checks that the member may change a vault. The server and the other members check it too.
func (s *TeamStore) writable(vaultID string) error {
	list, err := s.Vaults()
	if err != nil {
		return err
	}
	for _, v := range list {
		if v.ID == vaultID {
			if v.ReadOnly {
				return ErrReadOnly
			}
			return nil
		}
	}
	return ErrNotFound
}

// TeamHostService exposes the hosts of team vaults to the frontend.
type TeamHostService struct {
	store        *TeamStore
	book         Book
	copyPassword func(from, to int64, target string) error
}

// NewTeamHostService wraps the team hosts of book for binding. copyPassword gives a team host the password saved for
// one of the member's own hosts; it may be nil.
func NewTeamHostService(book Book, copyPassword func(from, to int64, target string) error) *TeamHostService {
	return &TeamHostService{store: book.Teams, book: book, copyPassword: copyPassword}
}

// Vaults returns the team vaults on this computer.
func (s *TeamHostService) Vaults() ([]VaultInfo, error) { return s.store.Vaults() }

// List returns the hosts of every team vault.
func (s *TeamHostService) List() ([]TeamHost, error) { return s.store.List("") }

// MarkSeen notes that the member was shown the new hosts of a vault.
func (s *TeamHostService) MarkSeen(vaultID string) error { return s.store.MarkSeen(vaultID) }

// Save creates (id 0) or updates a host: the shared part for the whole vault, the own part for this computer. target is
// the one the host had when the form was opened.
func (s *TeamHostService) Save(vaultID string, id int64, shared SharedHost, own Own, target string) (TeamHost, error) {
	if err := applock.Guard(); err != nil {
		return TeamHost{}, err
	}
	if err := s.store.writable(vaultID); err != nil {
		return TeamHost{}, err
	}
	return s.store.SaveHost(vaultID, id, shared, own, target)
}

// SaveOwn stores only what the member sets for themselves, which works in read-only vaults too.
func (s *TeamHostService) SaveOwn(id int64, own Own, target string) (TeamHost, error) {
	if err := applock.Guard(); err != nil {
		return TeamHost{}, err
	}
	if err := s.store.SaveOwn(id, own, target); err != nil {
		return TeamHost{}, err
	}
	return s.store.Get(id)
}

// SetUser saves the member's own login name for a host, e.g. after it was typed at connect time.
func (s *TeamHostService) SetUser(id int64, user string) (TeamHost, error) {
	if err := applock.Guard(); err != nil {
		return TeamHost{}, err
	}
	h, err := s.store.Get(id)
	if err != nil {
		return h, err
	}
	if h.Changed {
		return TeamHost{}, ErrTargetChanged
	}
	own := Own{User: user, IdentityFile: h.IdentityFile, PasswordRef: h.PasswordRef, Profile: h.Profile, RDP: h.RDP}
	if user == h.SharedUser {
		own.User = ""
	}
	if err := s.store.SaveOwn(id, own, h.Target); err != nil {
		return TeamHost{}, err
	}
	return s.store.Get(id)
}

// TeamSnippet is a snippet of a team vault.
type TeamSnippet struct {
	Snippet
	VaultID string `json:"vaultId"`
}

// Snippets returns the snippets of every team vault.
func (s *TeamHostService) Snippets() ([]TeamSnippet, error) {
	vaults, err := s.store.Vaults()
	if err != nil {
		return nil, err
	}
	out := []TeamSnippet{}
	for _, v := range vaults {
		list, err := s.store.Snippets(v.ID)
		if err != nil {
			return nil, err
		}
		for _, sn := range list {
			out = append(out, TeamSnippet{Snippet: sn, VaultID: v.ID})
		}
	}
	return out, nil
}

// SaveSnippet creates (id 0) or updates a snippet for the whole vault.
func (s *TeamHostService) SaveSnippet(vaultID string, sn Snippet) (TeamSnippet, error) {
	if err := applock.Guard(); err != nil {
		return TeamSnippet{}, err
	}
	if err := s.store.writable(vaultID); err != nil {
		return TeamSnippet{}, err
	}
	sn, err := s.store.SaveSnippet(vaultID, sn)
	return TeamSnippet{Snippet: sn, VaultID: vaultID}, err
}

// DeleteSnippet removes a snippet for the whole vault.
func (s *TeamHostService) DeleteSnippet(vaultID string, id int64) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	if err := s.store.writable(vaultID); err != nil {
		return err
	}
	return s.store.DeleteSnippet(vaultID, id)
}

// Approve accepts the changed target the member was shown. keep uses their saved password, reference and key file for
// it too; otherwise those are removed from this computer.
func (s *TeamHostService) Approve(id int64, target string, keep bool) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	if keep {
		return s.store.Approve(id, target)
	}
	return s.store.ApproveWithout(id, target)
}

// Delete removes a host for the whole vault.
func (s *TeamHostService) Delete(id int64) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	h, err := s.store.Get(id)
	if err != nil {
		return err
	}
	if err := s.store.writable(h.VaultID); err != nil {
		return err
	}
	return s.store.Delete(h.VaultID, id)
}
