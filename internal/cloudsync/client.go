// Package cloudsync keeps hosts and snippets in step with the TuxShell sync service. Everything sent is
// encrypted by internal/e2e first; this package only moves ciphertext and keeps track of versions.
package cloudsync

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// DefaultURL is the hosted service.
const DefaultURL = "https://sync.tuxshell.io"

var b64 = base64.RawURLEncoding

// APIError is an error answer from the service, for example 409 "version_conflict".
type APIError struct {
	Status int
	Code   string
	Seq    int64 // rotate_behind: the vault's seq now
}

func (e *APIError) Error() string { return fmt.Sprintf("sync service: %d %s", e.Status, e.Code) }

// IsCode reports whether err is an APIError with this code.
func IsCode(err error, code string) bool {
	var a *APIError
	return errors.As(err, &a) && a.Code == code
}

// Client talks to the sync API. It never logs bodies: they hold key material and ciphertext.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	// Token is the session token from Login; empty before.
	Token string
	// noBatch: the server has no batch writes (an older server); write items one by one.
	noBatch bool
}

// NewClient returns a client for baseURL ("" means DefaultURL).
func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = DefaultURL
	}
	// No redirects: a redirect would resend the body (keys) elsewhere, maybe over plain http.
	return &Client{BaseURL: baseURL, HTTP: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

const maxResponse = 16 << 20

func (c *Client) do(ctx context.Context, method, path string, headers map[string]string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
			Seq   int64  `json:"seq"`
		}
		_ = json.Unmarshal(data, &e)
		return &APIError{Status: res.StatusCode, Code: e.Error, Seq: e.Seq}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

type kdfReply struct {
	KDF json.RawMessage `json:"kdf"`
}

func (c *Client) prelogin(ctx context.Context, email string) (json.RawMessage, error) {
	var r kdfReply
	err := c.do(ctx, http.MethodPost, "/v1/prelogin", nil, map[string]string{"email": email}, &r)
	return r.KDF, err
}

// ErrServerData means the sync service sent something that doesn't check out (a signature, a sealed item or a
// version that doesn't match). Sync stops rather than use it.
var ErrServerData = errors.New("the sync service sent data that doesn't check out")

// ErrRollback means the service served an older copy of the vault than this computer has already seen signed (a
// restored backup, or a server holding changes back). It is also an ErrServerData.
var ErrRollback = fmt.Errorf("%w: the vault is older than this computer has seen", ErrServerData)

type signupRequest struct {
	Email            string `json:"email"`
	AuthKey          string `json:"authKey"`
	KDF              any    `json:"kdf"`
	PubEnc           string `json:"pubEnc"`
	PubSig           string `json:"pubSig"`
	PrivateKeys      string `json:"privateKeys"`
	VaultID          string `json:"vaultId"`
	PersonalVaultKey string `json:"personalVaultKey"`
	// PersonalVaultKeySig is the identity's grant signature over the wrapped key.
	PersonalVaultKeySig string `json:"personalVaultKeySig"`
}

type changePasswordRequest struct {
	AuthKey     string `json:"authKey"`
	NewAuthKey  string `json:"newAuthKey"`
	KDF         any    `json:"kdf"`
	PrivateKeys string `json:"privateKeys"`
	Code        string `json:"code,omitempty"` // ResetPassword only
}

type vaultReply struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	KeyGen  uint64 `json:"keyGen"`
	Wrapped string `json:"wrapped"`
	Sig     string `json:"sig"` // the owner's grant signature over the wrapped key
}

type loginReply struct {
	Token       string `json:"token"`
	ExpiresAt   int64  `json:"expiresAt"`
	AccountID   string `json:"accountId"`
	PubEnc      string `json:"pubEnc"`
	PubSig      string `json:"pubSig"`
	PrivateKeys string `json:"privateKeys"`
	// EmailVerified false: the vaults stay closed until the emailed code is typed (VerifyEmail).
	EmailVerified bool         `json:"emailVerified"`
	Vaults        []vaultReply `json:"vaults"`
}

// RemoteItem is one entry of a changes page. Data is nil for a deleted item.
type RemoteItem struct {
	ID      string `json:"id"`
	Version uint64 `json:"version"`
	KeyGen  uint64 `json:"keyGen"`
	Data    string `json:"data"`
	// Deleted is the server's label only; what counts is the sealed tombstone in Data.
	Deleted bool  `json:"deleted"`
	Seq     int64 `json:"seq"`
}

type changesReply struct {
	Items  []RemoteItem `json:"items"`
	Cursor int64        `json:"cursor"`
	More   bool         `json:"more"`
	// Head is the vault's signed head as a member last stored it (see head.go), "" if none yet.
	Head string `json:"head"`
}

func (c *Client) changes(ctx context.Context, vaultID string, since int64) (changesReply, error) {
	var r changesReply
	path := "/v1/vaults/" + url.PathEscape(vaultID) + "/changes?since=" + strconv.FormatInt(since, 10)
	err := c.do(ctx, http.MethodGet, path, nil, nil, &r)
	return r, err
}

// putItem writes a sealed item (or a sealed tombstone, deleted true) and returns the new version.
func (c *Client) putItem(ctx context.Context, vaultID, itemID string, expected, keyGen uint64, data []byte, deleted bool) (uint64, error) {
	body := map[string]any{"keyGen": keyGen, "data": b64.EncodeToString(data)}
	if deleted {
		body["deleted"] = true
	}
	var r struct {
		Version uint64 `json:"version"`
	}
	path := "/v1/vaults/" + url.PathEscape(vaultID) + "/items/" + url.PathEscape(itemID)
	err := c.do(ctx, http.MethodPut, path, map[string]string{"If-Match": strconv.FormatUint(expected, 10)}, body, &r)
	if err == nil && r.Version != expected+1 {
		// The item was sealed for version expected+1; any other number means the service is broken or lying.
		return 0, fmt.Errorf("%w: wrote version %d, service says %d", ErrServerData, expected+1, r.Version)
	}
	return r.Version, err
}

// itemWrite is one sealed item (or sealed tombstone) for putItems.
type itemWrite struct {
	ID       string
	Expected uint64
	Data     []byte
	Deleted  bool
}

// writeResult is the answer for one itemWrite: the new version, or an error code (version_conflict, vault_full).
type writeResult struct {
	ID      string `json:"id"`
	Version uint64 `json:"version"`
	Error   string `json:"error"`
}

// Batch limits: the server takes up to 40 items and a 1 MiB body.
const (
	batchItems = 40
	batchBytes = 700 << 10 // base64 characters of item data per request, well under the body limit
)

var errNoBatch = errors.New("the sync service has no batch writes")

// putItems writes several items in one transaction on the server and returns one result per write, in order. An
// older server without batch writes gives errNoBatch.
func (c *Client) putItems(ctx context.Context, vaultID string, keyGen uint64, ws []itemWrite) ([]writeResult, error) {
	items := make([]map[string]any, len(ws))
	for i, w := range ws {
		m := map[string]any{"id": w.ID, "expected": w.Expected, "data": b64.EncodeToString(w.Data)}
		if w.Deleted {
			m["deleted"] = true
		}
		items[i] = m
	}
	var r struct {
		Results []writeResult `json:"results"`
	}
	path := "/v1/vaults/" + url.PathEscape(vaultID) + "/items"
	err := c.do(ctx, http.MethodPost, path, nil, map[string]any{"keyGen": keyGen, "items": items}, &r)
	if IsCode(err, "not_found") {
		return nil, errNoBatch
	}
	if err != nil {
		return nil, err
	}
	if len(r.Results) != len(ws) {
		return nil, fmt.Errorf("%w: %d writes, %d answers", ErrServerData, len(ws), len(r.Results))
	}
	for i, res := range r.Results {
		if res.ID != ws[i].ID || (res.Error == "" && res.Version != ws[i].Expected+1) {
			// Each item was sealed for version Expected+1; any other answer means the service is broken or lying.
			return nil, fmt.Errorf("%w: answer %d doesn't match the write", ErrServerData, i)
		}
	}
	return r.Results, nil
}

// putHead stores a signed head (encoded by encodeHead) for the vault at seq. The service takes it only while seq is
// still the vault's change counter, so a head never describes an older vault than the newest writes; otherwise it
// answers 409 head_stale (another computer wrote meanwhile and signs its own head).
func (c *Client) putHead(ctx context.Context, vaultID string, seq uint64, head string) error {
	path := "/v1/vaults/" + url.PathEscape(vaultID) + "/head"
	return c.do(ctx, http.MethodPut, path, nil, map[string]any{"head": head, "seq": seq}, nil)
}

// Logout ends the session on the server.
func (c *Client) Logout(ctx context.Context) error {
	err := c.do(ctx, http.MethodPost, "/v1/logout", nil, nil, nil)
	c.Token = ""
	return err
}
