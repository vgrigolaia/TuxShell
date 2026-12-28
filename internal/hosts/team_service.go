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
type TeamHostService struct{ store *TeamStore }

// NewTeamHostService wraps store for binding.
func NewTeamHostService(store *TeamStore) *TeamHostService { return &TeamHostService{store: store} }

// Vaults returns the team vaults on this computer.
func (s *TeamHostService) Vaults() ([]VaultInfo, error) { return s.store.Vaults() }

// List returns the hosts of every team vault.
func (s *TeamHostService) List() ([]TeamHost, error) { return s.store.List("") }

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
