package cloudsync

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/vgrigolaia/tuxshell/internal/e2e"
)

// The team routes of the sync service. What they answer is only a hint until the log confirms it (teams.go).

type teamReply struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	LogLen  uint64 `json:"logLen"`
	Members []struct {
		Account string `json:"account"`
		Email   string `json:"email"`
	} `json:"members"`
	Vaults []struct {
		ID      string `json:"id"`
		KeyGen  uint64 `json:"keyGen"`
		Wrapped string `json:"wrapped"`
	} `json:"vaults"`
	Offer *teamOffer `json:"offer"`
}

type teamsReply struct {
	Teams []teamReply `json:"teams"`
	// Left has the teams this account isn't in anymore, with the number of the record that says so.
	Left []struct {
		ID     string `json:"id"`
		LogLen uint64 `json:"logLen"`
	} `json:"left"`
	Waiting []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		ExpiresAt int64  `json:"expiresAt"`
	} `json:"waiting"`
}

func (c *Client) teams(ctx context.Context) (teamsReply, error) {
	var r teamsReply
	err := c.do(ctx, http.MethodGet, "/v1/teams", nil, nil, &r)
	return r, err
}

func teamPath(teamID, rest string) string { return "/v1/teams/" + url.PathEscape(teamID) + rest }

func (c *Client) teamLog(ctx context.Context, teamID string, since uint64) (records []e2e.SignedRecord, more bool, err error) {
	var r struct {
		Records []e2e.SignedRecord `json:"records"`
		More    bool               `json:"more"`
	}
	err = c.do(ctx, http.MethodGet, teamPath(teamID, "/log?since="+strconv.FormatUint(since, 10)), nil, nil, &r)
	return r.Records, r.More, err
}

func (c *Client) createTeam(ctx context.Context, r e2e.SignedRecord) error {
	return c.do(ctx, http.MethodPost, "/v1/teams", nil, map[string]any{"record": r}, nil)
}

// wrappedKey is a vault key for one member.
type wrappedKey struct {
	Vault   string `json:"vault"`
	Account string `json:"account"`
	Wrapped string `json:"wrapped"`
}

func (c *Client) appendLog(ctx context.Context, teamID string, r e2e.SignedRecord, keys []wrappedKey) error {
	if keys == nil {
		keys = []wrappedKey{}
	}
	return c.do(ctx, http.MethodPost, teamPath(teamID, "/log"), nil, map[string]any{"record": r, "keys": keys}, nil)
}

// rotatedItem is an item sealed again with a new vault key, replacing version base.
type rotatedItem struct {
	ID      string `json:"id"`
	Base    uint64 `json:"base"`
	Data    string `json:"data"`
	Deleted bool   `json:"deleted"`
}

// uploadRotation stores copies beside the items of a vault. keyGen is the new generation.
func (c *Client) uploadRotation(ctx context.Context, vaultID, attempt string, keyGen uint64, items []rotatedItem) error {
	return c.do(ctx, http.MethodPost, "/v1/vaults/"+url.PathEscape(vaultID)+"/rotate", nil,
		map[string]any{"attempt": attempt, "keyGen": keyGen, "items": items}, nil)
}

// commitRotation swaps the copies in. seq is the vault's seq they were made at; it returns the seq after the swap.
func (c *Client) commitRotation(ctx context.Context, vaultID, attempt string, seq int64, r e2e.SignedRecord, keys []wrappedKey, head string) (int64, error) {
	var out struct {
		Seq int64 `json:"seq"`
	}
	err := c.do(ctx, http.MethodPost, "/v1/vaults/"+url.PathEscape(vaultID)+"/rotate/commit", nil,
		map[string]any{"attempt": attempt, "seq": seq, "record": r, "keys": keys, "head": head}, &out)
	return out.Seq, err
}

type inviteReply struct {
	ID        string `json:"id"`
	Inviter   string `json:"inviter"`
	Email     string `json:"email"`
	ExpiresAt int64  `json:"expiresAt"`
	Sealed    string `json:"sealed"` // only for its inviter
	Request   *struct {
		Account string `json:"account"`
		Email   string `json:"email"`
		EncKey  string `json:"encKey"`
		SigKey  string `json:"sigKey"`
		MAC     string `json:"mac"`
	} `json:"request"`
}

func (c *Client) invites(ctx context.Context, teamID string) ([]inviteReply, error) {
	var r struct {
		Invites []inviteReply `json:"invites"`
	}
	err := c.do(ctx, http.MethodGet, teamPath(teamID, "/invites"), nil, nil, &r)
	return r.Invites, err
}

func (c *Client) createInvite(ctx context.Context, teamID, id, email string, sealed []byte, expires int64) error {
	return c.do(ctx, http.MethodPost, teamPath(teamID, "/invites"), nil,
		map[string]any{"id": id, "email": email, "sealed": b64.EncodeToString(sealed), "expiresAt": expires}, nil)
}

func (c *Client) deleteInvite(ctx context.Context, teamID, id string) error {
	return c.do(ctx, http.MethodDelete, teamPath(teamID, "/invites/"+url.PathEscape(id)), nil, nil, nil)
}

// joinTeam asks to join, with a request for each address of the account: the service passes on the one the invite is
// for. It returns the team's name as the service tells it.
func (c *Client) joinTeam(ctx context.Context, code e2e.InviteCode, reqs []e2e.JoinRequest) (string, error) {
	macs := map[string]string{}
	for _, r := range reqs {
		macs[r.Email] = b64.EncodeToString(r.MAC)
	}
	var out struct {
		Name string `json:"name"`
	}
	err := c.do(ctx, http.MethodPost, "/v1/invites/join", nil,
		map[string]any{"id": b64.EncodeToString(code.ID()), "macs": macs}, &out)
	return out.Name, err
}
