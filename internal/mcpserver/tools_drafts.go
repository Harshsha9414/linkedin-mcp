package mcpserver

// Chunked post drafting: some MCP clients silently truncate long tool
// arguments (observed: 1,463 chars cut to 339). These tools let an agent send
// the post text in small pieces — each call tiny — and publish once complete.
// Drafts live in memory with a 30-minute TTL; nothing is persisted.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type postDraft struct {
	text       strings.Builder
	imageURNs  []string
	visibility string
	created    time.Time
}

type draftStore struct {
	mu sync.Mutex
	m  map[string]*postDraft
}

const draftTTL = 30 * time.Minute

func (s *draftStore) gc() {
	for id, d := range s.m {
		if time.Since(d.created) > draftTTL {
			delete(s.m, id)
		}
	}
}

func (s *draftStore) new(text string, imageURNs []string, visibility string) (string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gc()
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	id := hex.EncodeToString(buf)
	s.m[id] = &postDraft{
		imageURNs:  imageURNs,
		visibility: visibility,
		created:    time.Now(),
	}
	s.m[id].text.WriteString(text)
	return id, len(text)
}

func (s *draftStore) append(id, text string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.m[id]
	if !ok {
		return 0, fmt.Errorf("draft %s not found (expired or already published)", id)
	}
	d.text.WriteString(text)
	return d.text.Len(), nil
}

func (s *draftStore) pop(id string) (*postDraft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.m[id]
	if !ok {
		return nil, fmt.Errorf("draft %s not found (expired or already published)", id)
	}
	delete(s.m, id)
	return d, nil
}

// registerDraftTools adds the chunked post-draft tools.
func registerDraftTools(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "start_post_draft",
		Description: "Start a chunked post: call this with the FIRST piece of your post text (keep each call under ~300 characters to avoid client-side truncation). Returns a draft_id to feed append_post_draft. Use when the post text is long or was ever truncated.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		TextChunk  string   `json:"text_chunk" jsonschema:"First piece of the post text (keep small — under ~300 chars)."`
		ImageURNs  []string `json:"image_urns,omitempty" jsonschema:"Optional image URNs (upload_image first); 1 image = single, 2-20 = multi-image."`
		Visibility *string  `json:"visibility,omitempty" jsonschema:"\"PUBLIC\" (default) or \"CONNECTIONS\"."`
	}) (*mcp.CallToolResult, any, error) {
		id, n := d.Drafts.new(in.TextChunk, in.ImageURNs, str(in.Visibility))
		return jsonOut(map[string]any{"draft_id": id, "received_chars": n})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "append_post_draft",
		Description: "Append the next piece of text to a post draft. Returns the running total so you can verify nothing was truncated.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		DraftID   string `json:"draft_id" jsonschema:"Draft id from start_post_draft."`
		TextChunk string `json:"text_chunk" jsonschema:"Next piece of text (keep small — under ~300 chars)."`
	}) (*mcp.CallToolResult, any, error) {
		n, err := d.Drafts.append(in.DraftID, in.TextChunk)
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"draft_id": in.DraftID, "total_chars": n})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "publish_post_draft",
		Description: "Publish a completed draft as a real LinkedIn post and delete the draft. The response includes total_chars — verify it matches what you assembled.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		DraftID string `json:"draft_id" jsonschema:"Draft id from start_post_draft."`
	}) (*mcp.CallToolResult, any, error) {
		draft, err := d.Drafts.pop(in.DraftID)
		if err != nil {
			return nil, nil, err
		}
		text := draft.text.String()
		if strings.TrimSpace(text) == "" {
			return nil, nil, fmt.Errorf("draft is empty")
		}
		if len(draft.imageURNs) > 20 {
			return nil, nil, fmt.Errorf("LinkedIn allows at most 20 images per post")
		}
		m, err := d.Official.GetMe(ctx)
		if err != nil {
			return nil, nil, err
		}
		if err := d.RL.Wait(ctx, "post"); err != nil {
			return nil, nil, err
		}
		urn, err := d.Official.CreatePost(ctx, m.MemberURN(), text, draft.imageURNs, draft.visibility)
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{
			"post_urn":      urn,
			"status":        "published",
			"total_chars":   len(text),
			"images":        len(draft.imageURNs),
			"received_chars": len(text),
		})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "discard_post_draft",
		Description: "Throw away an unfinished draft without posting.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		DraftID string `json:"draft_id" jsonschema:"Draft id from start_post_draft."`
	}) (*mcp.CallToolResult, any, error) {
		if _, err := d.Drafts.pop(in.DraftID); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"discarded": in.DraftID})
	})
}
