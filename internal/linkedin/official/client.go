// Package official is a client for LinkedIn's sanctioned, versioned REST API
// (api.linkedin.com), authenticated with a developer-panel access token.
//
// Required app scopes/products: "Share on LinkedIn" (w_member_social) and
// "Sign In with LinkedIn using OpenID Connect" (for /v2/userinfo).
package official

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	baseVersioned = "https://api.linkedin.com/rest"
	baseLegacy    = "https://api.linkedin.com/v2"
)

// Client talks to the official LinkedIn REST API.
type Client struct {
	hc      *http.Client
	token   string
	version string
}

// New creates an official API client.
func New(token, linkedInVersion string) *Client {
	return &Client{
		hc:      &http.Client{Timeout: 30 * time.Second},
		token:   token,
		version: linkedInVersion,
	}
}

// Member is the identity of the authenticated user (from OIDC userinfo).
type Member struct {
	Sub        string         `json:"sub"`
	Name       string         `json:"name"`
	GivenName  string         `json:"given_name"`
	FamilyName string         `json:"family_name"`
	Email      string         `json:"email"`
	Locale     map[string]any `json:"locale,omitempty"`
}

// MemberURN returns the member URN used as post author.
func (m *Member) MemberURN() string { return "urn:li:person:" + m.Sub }

// do performs an authenticated request against LinkedIn and returns the body.
func (c *Client) do(ctx context.Context, method, url string, body any, extra map[string]string) ([]byte, http.Header, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal body: %w", err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("LinkedIn-Version", c.version)
	req.Header.Set("X-Restli-Protocol-Version", "2.0.0")
	req.Header.Set("Content-Type", "application/json")
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, resp.Header, fmt.Errorf("linkedin official API %s %s -> %d: %s",
			method, url, resp.StatusCode, truncate(data, 2000))
	}
	return data, resp.Header, nil
}

// GetMe returns the authenticated member identity via OIDC userinfo.
func (c *Client) GetMe(ctx context.Context) (*Member, error) {
	data, _, err := c.do(ctx, http.MethodGet, baseLegacy+"/userinfo", nil, nil)
	if err != nil {
		return nil, err
	}
	var m Member
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse userinfo: %w", err)
	}
	return &m, nil
}

// Post is a member post.
type Post struct {
	ID           string `json:"id"`
	Text         string `json:"text"`
	CreatedAt    int64  `json:"created_at,omitempty"`
	LastModified int64  `json:"last_modified,omitempty"`
	Visibility   string `json:"visibility,omitempty"`
}

// CreatePost publishes a member post. imageURNs may contain 1..20 image URNs
// (from UploadImage); 1 image is attached as a single media object, 2+ as a
// multi-image carousel-style array. visibility is "PUBLIC" (default) or
// "CONNECTIONS".
func (c *Client) CreatePost(ctx context.Context, memberURN, text string, imageURNs []string, visibility string) (string, error) {
	if visibility == "" {
		visibility = "PUBLIC"
	}
	body := map[string]any{
		"author":     memberURN,
		"commentary": text,
		"visibility": visibility,
		"distribution": map[string]any{
			"feedDistribution":            "MAIN_FEED",
			"targetEntities":              []any{},
			"thirdPartyDistributionChannels": []any{},
		},
		"lifecycleState":              "PUBLISHED",
		"isReshareDisabledByAuthor":   false,
	}
	switch len(imageURNs) {
	case 0:
		// text-only
	case 1:
		body["content"] = map[string]any{
			"media": map[string]any{"id": imageURNs[0]},
		}
	default:
		// Multi-image posts use the multiImage union member with an images array.
		images := make([]any, 0, len(imageURNs))
		for _, urn := range imageURNs {
			images = append(images, map[string]any{"id": urn})
		}
		body["content"] = map[string]any{
			"multiImage": map[string]any{"images": images},
		}
	}
	data, hdr, err := c.do(ctx, http.MethodPost, baseVersioned+"/posts", body, nil)
	if err != nil {
		return "", err
	}
	// Rest.li create returns the id in the body and/or x-restli-id header.
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(data, &out)
	if out.ID == "" {
		out.ID = hdr.Get("x-restli-id")
	}
	if out.ID == "" {
		return "", fmt.Errorf("post created but no id returned (body: %s)", truncate(data, 500))
	}
	return out.ID, nil
}

// DeletePost deletes one of the member's posts.
func (c *Client) DeletePost(ctx context.Context, postURN string) error {
	_, _, err := c.do(ctx, http.MethodDelete, baseVersioned+"/posts/"+urlEncodeURN(postURN), nil, nil)
	return err
}

// GetPosts lists the member's recent posts. NOTE: as of 2026-12 the
// q=author finder is partner-scoped (partnerApiPostsExternal); self-serve
// apps with w_member_social cannot list posts, so this surfaces a clear
// error instead of a cryptic 403.
func (c *Client) GetPosts(ctx context.Context, memberURN string, count int) ([]Post, error) {
	if count <= 0 || count > 100 {
		count = 20
	}
	url := fmt.Sprintf("%s/posts?q=author&author=%s&count=%d&sortBy=LAST_MODIFIED", baseVersioned, urlEncodeURN(memberURN), count)
	data, _, err := c.do(ctx, http.MethodGet, url, nil, nil)
	if err != nil {
		if strings.Contains(err.Error(), "partnerApiPosts") {
			return nil, fmt.Errorf(
				"listing own posts via the official API now requires a LinkedIn partner scope " +
					"(partnerApiPostsExternal) that self-serve apps do not have. " +
					"create_post / delete_post / edit_post still work with a known URN; " +
					"post listing must come from the session (Voyager) side instead")
		}
		return nil, err
	}
	var raw struct {
		Elements []struct {
			ID           string `json:"id"`
			CreatedAt    int64  `json:"createdAt"`
			LastModified int64  `json:"lastModified"`
			Visibility   *struct {
				Access string `json:"accessType"`
			} `json:"visibility"`
			Commentary *struct {
				Text string `json:"text"`
			} `json:"commentary"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse posts: %w (body: %s)", err, truncate(data, 800))
	}
	posts := make([]Post, 0, len(raw.Elements))
	for _, e := range raw.Elements {
		p := Post{ID: e.ID, Text: "", CreatedAt: e.CreatedAt, LastModified: e.LastModified}
		if e.Commentary != nil {
			p.Text = e.Commentary.Text
		}
		if e.Visibility != nil {
			p.Visibility = e.Visibility.Access
		}
		posts = append(posts, p)
	}
	return posts, nil
}

// GetPostComments returns the comments payload for a post. NOTE: partner-
// scoped on the official API (partnerApiSocialActions); use the Voyager
// get_comments tool instead.
func (c *Client) GetPostComments(ctx context.Context, postURN string, count int) (string, error) {
	if count <= 0 || count > 100 {
		count = 20
	}
	url := fmt.Sprintf("%s/socialActions/%s/comments?count=%d", baseVersioned, urlEncodeURN(postURN), count)
	data, _, err := c.do(ctx, http.MethodGet, url, nil, nil)
	if err != nil {
		if strings.Contains(err.Error(), "partnerApiSocialActions") {
			return "", fmt.Errorf(
				"reading comments via the official API requires a partner scope " +
					"(partnerApiSocialActions); use the session-side get_comments tool instead")
		}
		return "", err
	}
	return string(data), nil
}

// InitializeImageUpload registers an image upload with LinkedIn and returns
// the presigned upload URL plus the image URN. Since API version 2026xx the
// request carries ONLY the owner — fileSize/uploadType fields are rejected.
func (c *Client) InitializeImageUpload(ctx context.Context, memberURN string, fileSize int64) (uploadURL, imageURN string, err error) {
	body := map[string]any{
		"initializeUploadRequest": map[string]any{
			"owner": memberURN,
		},
	}
	data, _, err := c.do(ctx, http.MethodPost, baseVersioned+"/images?action=initializeUpload", body, nil)
	if err != nil {
		return "", "", err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return "", "", fmt.Errorf("parse initializeUpload: %w", err)
	}
	uploadURL = findString(m, "uploadUrl")
	imageURN = findString(m, "urn:li:image")
	if uploadURL == "" {
		return "", "", fmt.Errorf("no uploadUrl in response: %s", truncate(data, 800))
	}
	if imageURN == "" {
		imageURN = findString(m, "urn") // fallback: first URN-looking value
	}
	return uploadURL, imageURN, nil
}

// UploadImageBytes uploads raw image bytes and returns the image URN ready to
// attach to a post.
func (c *Client) UploadImageBytes(ctx context.Context, memberURN string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("image bytes are empty")
	}
	uploadURL, imageURN, err := c.InitializeImageUpload(ctx, memberURN, int64(len(data)))
	if err != nil {
		return "", err
	}
	contentType := http.DetectContentType(data)
	if !strings.HasPrefix(contentType, "image/") {
		contentType = "application/octet-stream"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("image PUT -> %d", resp.StatusCode)
	}
	return imageURN, nil
}

// UploadImage uploads an image from a local file path or http(s) URL and
// returns the image URN ready to attach to a post.
func (c *Client) UploadImage(ctx context.Context, memberURN, pathOrURL string) (string, error) {
	var data []byte
	var err error
	switch {
	case strings.HasPrefix(pathOrURL, "http://"), strings.HasPrefix(pathOrURL, "https://"):
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, pathOrURL, nil)
		if e != nil {
			return "", e
		}
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			return "", e
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			return "", fmt.Errorf("fetch image %s -> %d", pathOrURL, resp.StatusCode)
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	default:
		data, err = os.ReadFile(pathOrURL)
		if err != nil && os.IsNotExist(err) {
			// Docker deployment: the host root filesystem is mounted read-only
			// at /host, so any absolute host path resolves as /host/<path>
			// (works for /Users/..., /home/..., /root/... alike).
			for _, alt := range altHostPaths(pathOrURL) {
				if d2, e2 := os.ReadFile(alt); e2 == nil {
					data, err = d2, nil
					break
				}
			}
		}
	}
	if err != nil {
		return "", fmt.Errorf("read image: %w", err)
	}
	return c.UploadImageBytes(ctx, memberURN, data)
}

// ---- helpers ----

func urlEncodeURN(urn string) string {
	// Rest.li path keys require full percent-encoding (e.g. urn%3Ali%3Ashare%3A...).
	urn = strings.ReplaceAll(urn, ":", "%3A")
	urn = strings.ReplaceAll(urn, "(", "%28")
	urn = strings.ReplaceAll(urn, ")", "%29")
	return urn
}

func truncate(b []byte, n int) string {
	s := string(bytes.TrimSpace(b))
	if len(s) > n {
		s = s[:n] + "..."
	}
	return s
}

// altHostPaths returns candidate mount-relative paths for a host absolute
// path. /host is the read-only mount of the host root; /host-home is the
// legacy home-only mount kept for compatibility.
func altHostPaths(p string) []string {
	var out []string
	out = append(out, "/host"+p)
	if parts := strings.SplitN(strings.TrimPrefix(p, "/"), "/", 3); len(parts) == 3 && parts[0] == "Users" && parts[1] != "" {
		out = append(out, "/host-home/"+parts[2])
	}
	return out
}

// findString searches a decoded JSON object recursively for the first string
// value whose key or value matches the needle.
func findString(v any, needle string) string {
	switch t := v.(type) {
	case map[string]any:
		for k, sub := range t {
			if sv, ok := sub.(string); ok {
				if strings.EqualFold(k, needle) || strings.Contains(sv, needle) {
					return sv
				}
			}
		}
		for _, sub := range t {
			if s := findString(sub, needle); s != "" {
				return s
			}
		}
	case []any:
		for _, sub := range t {
			if s := findString(sub, needle); s != "" {
				return s
			}
		}
	}
	return ""
}
