// Package voyager is a client for LinkedIn's internal website API
// (www.linkedin.com/voyager/api), authenticated with the li_at browser
// session cookie + CSRF token. This is what powers profile editing and
// member social actions that the official API does not expose.
//
// NOTE: these are undocumented endpoints; payload shapes are grounded in the
// open-source linkedin-api implementations and may need occasional tuning.
// The generic `voyager_request` MCP tool exists precisely to probe/adjust.
package voyager

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	siteBase  = "https://www.linkedin.com"
	apiBase   = siteBase + "/voyager/api/"
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// Client holds the authenticated Voyager session.
type Client struct {
	hc *http.Client

	once             sync.Once
	bootErr          error
	csrf             string
	profileID        string // plain member profile id (e.g. "1450768606")
	publicID         string // public identifier / vanity slug
	memberID         string // miniProfile entity id (ACoAA...), for dash queries
	memberURN        string
	profilePathCache  string // last known-good profile READ path (probed)
	profileWriteCache string // last known-good profile WRITE path (probed)
}

// New creates a Voyager client for the given li_at cookie value.
func New(liAt string) *Client {
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(siteBase)
	jar.SetCookies(u, []*http.Cookie{{Name: "li_at", Value: liAt, Path: "/"}})
	return &Client{hc: &http.Client{Timeout: 30 * time.Second, Jar: jar}}
}

// ensureSession lazily bootstraps the session: one warm-up request to
// www.linkedin.com collects the JSESSIONID cookie that doubles as the CSRF
// token, and /voyager/api/me resolves the member ids.
func (c *Client) ensureSession(ctx context.Context) error {
	c.once.Do(func() {
		if err := c.warmUp(ctx); err != nil {
			c.bootErr = err
			return
		}
		if err := c.fetchMe(ctx); err != nil {
			c.bootErr = err
		}
	})
	return c.bootErr
}

func (c *Client) warmUp(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, siteBase+"/", nil)
	if err != nil {
		return err
	}
	c.setBaseHeaders(req, "")
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("linkedin session warm-up failed (is li_at valid?): %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))

	for _, ck := range c.hc.Jar.Cookies(mustURL(siteBase)) {
		if ck.Name == "JSESSIONID" {
			c.csrf = strings.Trim(ck.Value, `"`)
			break
		}
	}
	if c.csrf == "" {
		return fmt.Errorf("no JSESSIONID cookie received — li_at cookie is probably expired/invalid")
	}
	if !strings.HasPrefix(c.csrf, "ajax:") {
		c.csrf = "ajax:" + c.csrf
	}
	return nil
}

func (c *Client) setBaseHeaders(req *http.Request, csrf string) {
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/vnd.linkedin.normalized+json+2.1")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("X-Li-Lang", "en_US")
	req.Header.Set("X-Restli-Protocol-Version", "2.0.0")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	if csrf != "" {
		req.Header.Set("Csrf-Token", csrf)
	}
	req.Header.Set("Referer", siteBase+"/feed/")
	req.Header.Set("Origin", siteBase)
}

func mustURL(s string) *url.URL { u, _ := url.Parse(s); return u }

// fetchMe resolves profileID, publicIdentifier and member URN.
func (c *Client) fetchMe(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"me", nil)
	if err != nil {
		return err
	}
	c.setBaseHeaders(req, c.csrf)
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("voyager me -> %d: %s", resp.StatusCode, trunc(data, 800))
	}
	var doc struct {
		Data struct {
			PlainID          int64  `json:"plainId"`
			MiniProfile      string `json:"*miniProfile"`
			PublicIdentifier string `json:"publicIdentifier"`
		} `json:"data"`
		Included []map[string]any `json:"included"`
	}
	_ = json.Unmarshal(data, &doc)

	// Modern shape: fields live at data level.
	if doc.Data.PlainID != 0 {
		c.profileID = strconv.FormatInt(doc.Data.PlainID, 10)
	}
	if doc.Data.PublicIdentifier != "" {
		c.publicID = doc.Data.PublicIdentifier
	}
	// miniProfile URN looks like "urn:li:fs_miniProfile:ACoAA..." — the
	// suffix is the member entity id usable in dash memberIdentity queries.
	if doc.Data.MiniProfile != "" {
		miniSuffix := strings.TrimPrefix(doc.Data.MiniProfile, "urn:li:fs_miniProfile:")
		if c.publicID == "" {
			c.publicID = miniSuffix
		}
		c.memberID = miniSuffix
	}
	// Legacy shape: fields live in included[] entries.
	for _, e := range doc.Included {
		if pid, ok := e["profileId"].(string); ok && pid != "" {
			c.profileID = pid
		}
		if pub, ok := e["publicIdentifier"].(string); ok && pub != "" {
			c.publicID = pub
		}
		if ent, ok := e["entityUrn"].(string); ok && strings.HasPrefix(ent, "urn:li:fs_miniProfile:") {
			if c.memberID == "" {
				c.memberID = strings.TrimPrefix(ent, "urn:li:fs_miniProfile:")
			}
		}
	}
	if c.profileID == "" {
		return fmt.Errorf("could not resolve profileId from /voyager/api/me: %s", trunc(data, 800))
	}
	c.memberURN = "urn:li:person:" + c.publicID
	return nil
}

// do performs an authenticated Voyager request. path is relative to
// /voyager/api/ (e.g. "identity/profiles/<id>/positions") or may be an
// absolute https URL. body may be nil, map[string]any, or []any.
func (c *Client) do(ctx context.Context, method, path string, body any) ([]byte, error) {
	if err := c.ensureSession(ctx); err != nil {
		return nil, err
	}
	endpoint := path
	if !strings.HasPrefix(path, "http") {
		endpoint = apiBase + strings.TrimLeft(path, "/")
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, rd)
	if err != nil {
		return nil, err
	}
	c.setBaseHeaders(req, c.csrf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("voyager %s %s -> %d: %s", method, path, resp.StatusCode, trunc(data, 2000))
	}
	return data, nil
}

// Identity accessors (populated after ensureSession).

func (c *Client) ProfileID(ctx context.Context) (string, error) {
	if err := c.ensureSession(ctx); err != nil {
		return "", err
	}
	return c.profileID, nil
}

func (c *Client) PublicID(ctx context.Context) (string, error) {
	if err := c.ensureSession(ctx); err != nil {
		return "", err
	}
	return c.publicID, nil
}

func (c *Client) MemberURN(ctx context.Context) (string, error) {
	if err := c.ensureSession(ctx); err != nil {
		return "", err
	}
	return c.memberURN, nil
}

// MemberID returns the miniProfile entity id (ACoAA...) usable in dash
// memberIdentity queries.
func (c *Client) MemberID(ctx context.Context) (string, error) {
	if err := c.ensureSession(ctx); err != nil {
		return "", err
	}
	return c.memberID, nil
}

// CachedProfilePath returns the pinned working profile READ path, if known.
func (c *Client) CachedProfilePath() string { return c.profilePathCache }

// SessionInfo reports current session details without erroring on stale state.
func (c *Client) SessionInfo(ctx context.Context) (profileID, publicID string, err error) {
	if err := c.ensureSession(ctx); err != nil {
		return "", "", err
	}
	return c.profileID, c.publicID, nil
}

func trunc(b []byte, n int) string {
	s := string(bytes.TrimSpace(b))
	if len(s) > n {
		s = s[:n] + "..."
	}
	return s
}
