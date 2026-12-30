package cloudsync

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// Handing a team over. The owner offers it to an admin, the admin says yes in their app, and then the owner's app signs
// the record that makes them the owner. The service passes the offer and the answer on, and refuses the record without a
// yes. What the service says is only a hint, as always: this computer signs by itself only for the account that was
// chosen on it. If the offer was made on another of the owner's computers, the owner is asked here.

// teamOffer is an open offer, as the service tells the owner and the one it was made to.
type teamOffer struct {
	Account   string `json:"account"`
	Accepted  bool   `json:"accepted"`
	ExpiresAt int64  `json:"expiresAt"`
}

func (c *Client) makeOffer(ctx context.Context, teamID, account string) error {
	return c.do(ctx, http.MethodPost, teamPath(teamID, "/offer"), nil, map[string]any{"account": account}, nil)
}

func (c *Client) acceptOffer(ctx context.Context, teamID string) error {
	return c.do(ctx, http.MethodPost, teamPath(teamID, "/offer/accept"), nil, nil, nil)
}

func (c *Client) dropOffer(ctx context.Context, teamID string) error {
	return c.do(ctx, http.MethodDelete, teamPath(teamID, "/offer"), nil, nil, nil)
}

// offeredTo is the account the owner chose on this computer, "" if none.
func (s *State) offeredTo(teamID string) (account string, err error) {
	err = s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, "offer:"+teamID).Scan(&account)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return account, err
}

func (s *State) setOfferedTo(teamID, account string) error {
	if account == "" {
		_, err := s.db.Exec(`DELETE FROM meta WHERE key = ?`, "offer:"+teamID)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, "offer:"+teamID, account)
	return err
}

// openOffer is the offer of a team if it makes sense: from the owner to an admin, and this account is one of the two.
func (in *teamInfo) openOffer(me string) *teamOffer {
	if in.offer == nil || in.team == nil || in.team.Members[in.offer.Account].Role != e2e.RoleAdmin ||
		(in.offer.Account != me && in.team.Members[me].Role != e2e.RoleOwner) {
		return nil
	}
	return in.offer
}

// handOver signs the record that makes an admin the owner, with syncMu held.
func (s *Service) handOver(ctx context.Context, c *Client, sess *Session, teamID, account string) error {
	err := s.apply(ctx, c, sess, teamID, func(t *e2e.Team, _ *teamInfo) (change, error) {
		signed, next, err := t.Sign(sess.Identity, sess.AccountID, time.Now().Unix(), e2e.TeamRecord{Type: e2e.TeamTransfer, Account: account})
		return change{record: signed, next: next}, err
	})
	if err != nil {
		return err
	}
	return s.state.setOfferedTo(teamID, "")
}

// finishOffers hands over the teams whose offer, made on this computer, was accepted. Call it after loadTeams. What
// fails is tried again at the next sync.
func (s *Service) finishOffers(ctx context.Context, c *Client, sess *Session) {
	s.mu.Lock()
	var ids []string
	if s.now != nil {
		ids = append(ids, s.now.order...)
	}
	s.mu.Unlock()
	for _, id := range ids {
		in, err := s.info(id)
		if err != nil {
			continue
		}
		chosen, err := s.state.offeredTo(id)
		if err != nil || chosen == "" {
			continue
		}
		switch o := in.openOffer(sess.AccountID); {
		case o == nil || o.Account != chosen || in.team.Members[sess.AccountID].Role != e2e.RoleOwner:
			_ = s.state.setOfferedTo(id, "") // declined, expired, or offered to someone else on another computer
		case o.Accepted:
			_ = s.handOver(ctx, c, sess, id, chosen)
		}
	}
}

// TeamOfferView is an open offer to hand a team over, as shown.
type TeamOfferView struct {
	Account string `json:"account"`
	Email   string `json:"email"`
	ToMe    bool   `json:"toMe"`
	// Accepted: the owner's computer that made the offer finishes it at its next sync.
	Accepted bool `json:"accepted"`
	// Here: it was made on this computer.
	Here    bool  `json:"here"`
	Expires int64 `json:"expires"` // unix seconds
}

func (s *Service) offerView(teamID string, in *teamInfo, me string) *TeamOfferView {
	o := in.openOffer(me)
	if o == nil {
		return nil
	}
	chosen, _ := s.state.offeredTo(teamID)
	return &TeamOfferView{Account: o.Account, Email: in.emails[o.Account], ToMe: o.Account == me, Accepted: o.Accepted, Here: chosen == o.Account, Expires: o.ExpiresAt}
}

// offer changes an offer and shows it right away.
func (x *TeamService) offer(ctx context.Context, f func(c *Client, sess *Session) error) error {
	return x.act(ctx, func(c *Client, sess *Session) error {
		if err := f(c, sess); err != nil {
			return err
		}
		_, err := x.s.loadTeams(ctx, c, sess)
		return err
	})
}

// Offer asks an admin to become the owner. After their yes this computer hands the team over by itself.
func (x *TeamService) Offer(ctx context.Context, teamID, account string) error {
	return x.offer(ctx, func(c *Client, _ *Session) error {
		in, err := x.s.info(teamID)
		if err != nil {
			return err
		}
		if in.team.Members[account].Role != e2e.RoleAdmin {
			return errors.New("make this person an admin first")
		}
		if err := c.makeOffer(ctx, teamID, account); err != nil {
			return err
		}
		return x.s.state.setOfferedTo(teamID, account)
	})
}

// AcceptOffer says yes to becoming the owner. It counts once the owner's computer has signed it.
func (x *TeamService) AcceptOffer(ctx context.Context, teamID string) error {
	return x.offer(ctx, func(c *Client, _ *Session) error { return c.acceptOffer(ctx, teamID) })
}

// DropOffer takes an offer back, or declines it.
func (x *TeamService) DropOffer(ctx context.Context, teamID string) error {
	return x.offer(ctx, func(c *Client, _ *Session) error {
		if err := x.s.state.setOfferedTo(teamID, ""); err != nil { // first, so nothing is signed whatever the service answers
			return err
		}
		return c.dropOffer(ctx, teamID)
	})
}

// FinishOffer hands a team over after a yes, when the offer was made on another computer. account is the one the user
// was shown.
func (x *TeamService) FinishOffer(ctx context.Context, teamID, account string) error {
	return x.act(ctx, func(c *Client, sess *Session) error {
		in, err := x.s.info(teamID)
		if err != nil {
			return err
		}
		if o := in.openOffer(sess.AccountID); o == nil || !o.Accepted || o.Account != account {
			return errors.New("the offer changed meanwhile, look at it again")
		}
		return x.s.handOver(ctx, c, sess, teamID, account)
	})
}
