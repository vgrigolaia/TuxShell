package cloudsync

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/vgrigolaia/tuxshell/internal/applock"
)

// More addresses of the account, so a company can invite its owner at their work address. Each is proved with an
// emailed code. They can't sign in, and a team sees only the one it knows the person by.

// Emails are the added addresses, without the account's own.
type Emails struct {
	Available bool     `json:"available"` // false: this sync service doesn't have them
	Emails    []string `json:"emails"`
	Adding    string   `json:"adding"` // waits for its code
}

func (c *Client) emails(ctx context.Context) (Emails, error) {
	var r struct {
		Emails []string `json:"emails"`
		Adding string   `json:"adding"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/account/emails", nil, nil, &r); err != nil {
		return Emails{}, err
	}
	return Emails{Available: true, Emails: r.Emails, Adding: r.Adding}, nil
}

// Emails lists the added addresses.
func (s *Service) Emails(ctx context.Context) (Emails, error) {
	if err := applock.Guard(); err != nil {
		return Emails{}, err
	}
	var out Emails
	err := s.withSession(ctx, func(c *Client, _ *Session) (err error) {
		out, err = c.emails(ctx)
		var a *APIError
		if errors.As(err, &a) && a.Status == http.StatusNotFound {
			return nil
		}
		return err
	})
	return out, err
}

func (s *Service) emailAction(ctx context.Context, path string, body map[string]string) error {
	if err := applock.Guard(); err != nil {
		return err
	}
	return s.withSession(ctx, func(c *Client, _ *Session) error {
		return c.do(ctx, http.MethodPost, "/v1/account/emails"+path, nil, body, nil)
	})
}

// AddEmail sends a code to another address of the user, or another code (at most one a minute).
func (s *Service) AddEmail(ctx context.Context, email string) error {
	return s.emailAction(ctx, "", map[string]string{"email": strings.TrimSpace(email)})
}

// VerifyAddedEmail sends the code from that email; the address belongs to the account from then on.
func (s *Service) VerifyAddedEmail(ctx context.Context, code string) error {
	code, err := cleanCode(code)
	if err != nil {
		return err
	}
	return s.emailAction(ctx, "/verify", map[string]string{"code": code})
}

// RemoveEmail takes an added address off the account, or stops adding it.
func (s *Service) RemoveEmail(ctx context.Context, email string) error {
	return s.emailAction(ctx, "/remove", map[string]string{"email": email})
}

// cleanCode is a typed 6-digit code without spaces and dashes.
func cleanCode(code string) (string, error) {
	code = strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(code))
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return "", errors.New("the code has 6 digits")
	}
	return code, nil
}
