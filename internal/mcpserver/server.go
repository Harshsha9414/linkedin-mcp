// Package mcpserver wires the LinkedIn clients into MCP tools.
package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"linkedinmcp/internal/config"
	"linkedinmcp/internal/linkedin/official"
	"linkedinmcp/internal/ratelimit"
	"linkedinmcp/internal/linkedin/voyager"
)

// Deps bundles the clients used by tool handlers.
type Deps struct {
	Cfg      *config.Config
	Official *official.Client
	Voyager  *voyager.Client
	RL       *ratelimit.Limiter
	Drafts   *draftStore
	Images   *imageUploadStore
}

// NewServer builds the MCP server with all LinkedIn tools registered.
func NewServer(d *Deps) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "linkedin-mcp", Version: "0.1.0"}, nil)
	if d.Drafts == nil {
		d.Drafts = &draftStore{m: map[string]*postDraft{}}
	}
	if d.Images == nil {
		d.Images = &imageUploadStore{m: map[string]*imageUpload{}}
	}
	registerDiagnostics(s, d)
	registerPosts(s, d)
	registerDraftTools(s, d)
	registerImageUploadTools(s, d)
	registerProfile(s, d)
	registerSocial(s, d)
	return s
}

// text returns a plain-text tool result.
func text(s string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: s}},
	}, nil, nil
}

// jsonOut marshals v and returns it as a tool result.
func jsonOut(v any) (*mcp.CallToolResult, any, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	return text(string(b))
}

// jsonUnmarshalStr parses a JSON string into a generic value.
func jsonUnmarshalStr(s string, v any) error {
	return json.Unmarshal([]byte(s), v)
}

// str dereferences an optional string pointer to "".
func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// derefInt dereferences an optional int pointer to 0.
func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func derefBool(p *bool) bool {
	return p != nil && *p
}

// registerDiagnostics adds credential-checking tools.
func registerDiagnostics(s *mcp.Server, d *Deps) {
	type in struct{}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "check_auth_status",
		Description: "Check whether both LinkedIn credentials are valid. Reports which capabilities are available (official API for posting; Voyager session for profile editing and social actions) and identifies errors, e.g. an expired token or cookie.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ in) (*mcp.CallToolResult, any, error) {
		out := map[string]any{}

		if d.Cfg.AccessToken == "" {
			out["official_api"] = map[string]any{"ok": false, "error": "LINKEDIN_ACCESS_TOKEN not configured — posting/upload tools unavailable"}
		} else if m, err := d.Official.GetMe(ctx); err != nil {
			out["official_api"] = map[string]any{"ok": false, "error": err.Error()}
		} else {
			out["official_api"] = map[string]any{
				"ok":         true,
				"name":       m.Name,
				"member_urn": m.MemberURN(),
				"note":       "create_post / delete_post / get_my_posts / upload_image / get_post_comments available",
			}
		}

		if d.Cfg.SessionCookie == "" {
			out["voyager_session"] = map[string]any{"ok": false, "error": "LINKEDIN_SESSION_COOKIE not configured — profile editing and social tools unavailable"}
		} else if pid, pub, err := d.Voyager.SessionInfo(ctx); err != nil {
			out["voyager_session"] = map[string]any{"ok": false, "error": err.Error()}
		} else {
			out["voyager_session"] = map[string]any{
				"ok":                 true,
				"profile_id":         pid,
				"public_id":          pub,
				"profile_read_path":  d.Voyager.CachedProfilePath(),
				"note":               "profile editing, comments, reactions, invites, feed tools available",
			}
		}
		return jsonOut(out)
	})
}

// registerPosts adds official-API posting tools.
func registerPosts(s *mcp.Server, d *Deps) {
	type createIn struct {
		Text       string   `json:"text" jsonschema:"The full text of the post. LinkedIn auto-detects URLs and renders link previews."`
		ImageURN   *string  `json:"image_urn,omitempty" jsonschema:"Optional single image URN from the upload_image tool."`
		ImageURNs  []string `json:"image_urns,omitempty" jsonschema:"OR a list of 2..20 image URNs (each from upload_image) for a multi-image post."`
		Visibility *string  `json:"visibility,omitempty" jsonschema:"\"PUBLIC\" (default) or \"CONNECTIONS\" (followers-only)."`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_post",
		Description: "Create (publish) a post on the authenticated member's LinkedIn feed. Attach one image with image_urn, a multi-image post (up to 20) with image_urns — upload each image first via upload_image.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in createIn) (*mcp.CallToolResult, any, error) {
		m, err := d.Official.GetMe(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("cannot resolve identity (check LINKEDIN_ACCESS_TOKEN): %w", err)
		}
		urns := in.ImageURNs
		if u := str(in.ImageURN); u != "" {
			urns = append(urns, u)
		}
		if len(urns) > 20 {
			return nil, nil, fmt.Errorf("LinkedIn allows at most 20 images per post (got %d)", len(urns))
		}
		if err := d.RL.Wait(ctx, "post"); err != nil {
			return nil, nil, err
		}
		urn, err := d.Official.CreatePost(ctx, m.MemberURN(), in.Text, urns, str(in.Visibility))
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"post_urn": urn, "status": "published", "images": len(urns), "received_chars": len(in.Text)})
	})

	type urnIn struct {
		PostURN string `json:"post_urn" jsonschema:"The URN of the post, e.g. urn:li:share:123456789 or urn:li:ugcPost:123456789."`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_post",
		Description: "Delete one of the member's own posts by URN.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in urnIn) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "post"); err != nil {
			return nil, nil, err
		}
		if err := d.Official.DeletePost(ctx, in.PostURN); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"deleted": in.PostURN})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "edit_post",
		Description: "Edit the text of one of the member's own published posts (via the session API, since the official API can't edit post text). Find post URNs with get_my_posts.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		PostURN string `json:"post_urn" jsonschema:"URN of the post to edit."`
		Text    string `json:"text" jsonschema:"New full text of the post (replaces existing text)."`
	}) (*mcp.CallToolResult, any, error) {
		if d.Cfg.SessionCookie == "" {
			return nil, nil, fmt.Errorf("edit_post requires LINKEDIN_SESSION_COOKIE (official API cannot edit posts)")
		}
		if err := d.RL.Wait(ctx, "post"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.EditPost(ctx, in.PostURN, in.Text); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"edited": in.PostURN})
	})

	type countIn struct {
		Count *int `json:"count,omitempty" jsonschema:"Max number of posts to return (default 20, max 100)."`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_my_posts",
		Description: "List the member's own recent posts, newest first, with their URNs (needed for delete/edit operations).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in countIn) (*mcp.CallToolResult, any, error) {
		m, err := d.Official.GetMe(ctx)
		if err != nil {
			return nil, nil, err
		}
		if err := d.RL.Wait(ctx, "official"); err != nil {
			return nil, nil, err
		}
		posts, err := d.Official.GetPosts(ctx, m.MemberURN(), derefInt(in.Count))
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"posts": posts})
	})

	type commentsIn struct {
		PostURN string `json:"post_urn" jsonschema:"The URN of the post."`
		Count   *int   `json:"count,omitempty" jsonschema:"Max number of comments (default 20)."`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_post_comments",
		Description: "Fetch comments on one of the member's posts.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in commentsIn) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "official"); err != nil {
			return nil, nil, err
		}
		out, err := d.Official.GetPostComments(ctx, in.PostURN, derefInt(in.Count))
		if err != nil {
			return nil, nil, err
		}
		if clean := voyager.ParseCommentsJSON([]byte(out)); clean != nil {
			return jsonOut(clean)
		}
		return text(out)
	})

	type uploadIn struct {
		FilePath *string `json:"file_path,omitempty" jsonschema:"Local path of an image file on the SERVER machine (png/jpeg). Only works when the file physically exists where the server runs."`
		ImageURL *string `json:"image_url,omitempty" jsonschema:"OR an http(s) URL of the image."`
		FileB64  *string `json:"file_b64,omitempty" jsonschema:"OR base64-encoded image bytes — PREFERRED when the file is on the agent's own machine: read the file, base64-encode it, and pass it here. Works regardless of where the server runs."`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "upload_image",
		Description: "Upload an image to LinkedIn and return its image URN, which create_post accepts as image_urn. Provide exactly one source: file_b64 (base64 bytes — works from anywhere), image_url (public URL), or file_path (only if the file exists on the server machine).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in uploadIn) (*mcp.CallToolResult, any, error) {
		m, err := d.Official.GetMe(ctx)
		if err != nil {
			return nil, nil, err
		}
		if err := d.RL.Wait(ctx, "official"); err != nil {
			return nil, nil, err
		}
		if b64 := str(in.FileB64); b64 != "" {
			clean := strings.Map(func(r rune) rune {
				if r == '\n' || r == '\r' || r == ' ' {
					return -1
				}
				return r
			}, b64)
			data, err := base64.StdEncoding.DecodeString(clean)
			if err != nil {
				data, err = base64.RawStdEncoding.DecodeString(clean)
			}
			if err != nil {
				return nil, nil, fmt.Errorf("file_b64 is not valid base64: %w", err)
			}
			urn, err := d.Official.UploadImageBytes(ctx, m.MemberURN(), data)
			if err != nil {
				return nil, nil, err
			}
			return jsonOut(map[string]any{"image_urn": urn, "bytes": len(data)})
		}
		src := str(in.ImageURL)
		if src == "" {
			src = str(in.FilePath)
		}
		if src == "" {
			return nil, nil, fmt.Errorf("provide one of: file_b64 (preferred), image_url, or file_path")
		}
		urn, err := d.Official.UploadImage(ctx, m.MemberURN(), src)
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"image_urn": urn})
	})
}
