package mcpserver

// Chunked image upload: same rationale as chunked post drafts — MCP clients
// with small tool-argument limits truncate long base64 strings. The agent
// sends the image in small base64 pieces; the server assembles and decodes,
// then uploads straight to LinkedIn's CDN. Nothing is persisted to disk.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type imageUpload struct {
	b64     strings.Builder
	created time.Time
}

type imageUploadStore struct {
	mu sync.Mutex
	m  map[string]*imageUpload
}

const (
	imageUploadTTL   = 30 * time.Minute
	maxImageB64Chars = 24 << 20 // ~18MB decoded — LinkedIn's own cap is far lower
)

func (s *imageUploadStore) gc() {
	for id, u := range s.m {
		if time.Since(u.created) > imageUploadTTL {
			delete(s.m, id)
		}
	}
}

func (s *imageUploadStore) new(b64 string) (string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gc()
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	id := hex.EncodeToString(buf)
	s.m[id] = &imageUpload{created: time.Now()}
	s.m[id].b64.WriteString(b64)
	return id, s.m[id].b64.Len()
}

func (s *imageUploadStore) append(id, b64 string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.m[id]
	if !ok {
		return 0, fmt.Errorf("upload %s not found (expired or already finished)", id)
	}
	if u.b64.Len()+len(b64) > maxImageB64Chars {
		return u.b64.Len(), fmt.Errorf("image too large: exceeds %d base64 chars", maxImageB64Chars)
	}
	u.b64.WriteString(b64)
	return u.b64.Len(), nil
}

func (s *imageUploadStore) pop(id string) (*imageUpload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.m[id]
	if !ok {
		return nil, fmt.Errorf("upload %s not found (expired or already finished)", id)
	}
	delete(s.m, id)
	return u, nil
}

func registerImageUploadTools(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "start_image_upload",
		Description: "Start a chunked image upload: call with the FIRST base64 piece of the image (keep each piece under ~1000 chars to avoid client-side truncation). Returns an upload_id for append_image_chunk. Use when file_b64 in upload_image would be too long.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		B64Chunk string `json:"b64_chunk" jsonschema:"First base64 piece of the image (keep small — under ~1000 chars)."`
	}) (*mcp.CallToolResult, any, error) {
		if in.B64Chunk == "" {
			return nil, nil, fmt.Errorf("b64_chunk is required")
		}
		id, n := d.Images.new(in.B64Chunk)
		return jsonOut(map[string]any{"upload_id": id, "received_chars": n})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "append_image_chunk",
		Description: "Append the next base64 piece of the image. Returns the running total so you can verify nothing was truncated.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		UploadID string `json:"upload_id" jsonschema:"Upload id from start_image_upload."`
		B64Chunk string `json:"b64_chunk" jsonschema:"Next base64 piece (keep small — under ~1000 chars)."`
	}) (*mcp.CallToolResult, any, error) {
		n, err := d.Images.append(in.UploadID, in.B64Chunk)
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"upload_id": in.UploadID, "received_chars": n})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "finish_image_upload",
		Description: "Finish a chunked upload: decode the assembled base64, upload to LinkedIn, and return the image_urn for create_post. Use expected_bytes to verify the image arrived complete.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		UploadID      string `json:"upload_id" jsonschema:"Upload id from start_image_upload."`
		ExpectedBytes *int   `json:"expected_bytes,omitempty" jsonschema:"Size of the original file in bytes — the server fails the upload if the decoded image doesn't match (catches truncation)."`
	}) (*mcp.CallToolResult, any, error) {
		u, err := d.Images.pop(in.UploadID)
		if err != nil {
			return nil, nil, err
		}
		clean := strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == ' ' {
				return -1
			}
			return r
		}, u.b64.String())
		data, err := base64.StdEncoding.DecodeString(clean)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(clean)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("assembled image is not valid base64: %w", err)
		}
		if eb := derefInt(in.ExpectedBytes); eb > 0 && eb != len(data) {
			return nil, nil, fmt.Errorf(
				"truncation detected: expected %d bytes but assembled %d — re-send the missing chunks with a new start_image_upload",
				eb, len(data))
		}
		m, err := d.Official.GetMe(ctx)
		if err != nil {
			return nil, nil, err
		}
		if err := d.RL.Wait(ctx, "official"); err != nil {
			return nil, nil, err
		}
		urn, err := d.Official.UploadImageBytes(ctx, m.MemberURN(), data)
		if err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"image_urn": urn, "bytes": len(data)})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "discard_image_upload",
		Description: "Throw away an unfinished image upload without uploading anything.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		UploadID string `json:"upload_id" jsonschema:"Upload id from start_image_upload."`
	}) (*mcp.CallToolResult, any, error) {
		if _, err := d.Images.pop(in.UploadID); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"discarded": in.UploadID})
	})
}
