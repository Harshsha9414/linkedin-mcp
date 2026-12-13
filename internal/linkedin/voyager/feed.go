package voyager

import (
	"context"
	"encoding/json"
	"fmt"
)

// EditPost edits the text of one of the member's published posts through the
// internal feed API (the official API cannot edit post text). Tries the
// modern path first, then the legacy updates path.
func (c *Client) EditPost(ctx context.Context, postURN, newText string) error {
	body := map[string]any{
		"patch": map[string]any{
			"$set": map[string]any{
				"commentaryV2": map[string]any{
					"text":       newText,
					"attributes": []any{},
				},
			},
		},
	}
	candidates := []string{
		"feed/posts/" + urlEncodeID(postURN),
		"feed/updates/" + urlEncodeID(postURN),
	}
	var lastErr error
	for _, path := range candidates {
		if _, err := c.do(ctx, "PATCH", path, body); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	return lastErr
}

// GetPostStats returns engagement counters for a post (likes, comments,
// impressions where available). Uses the socialActions entity first, then a
// socialDetail probe as fallback.
func (c *Client) GetPostStats(ctx context.Context, postURN string) (string, error) {
	candidates := []string{
		"socialActions/" + urlEncodeID(postURN),
		"contentmanagement/socialDetail/" + urlEncodeID(postURN),
	}
	var lastErr error
	for _, path := range candidates {
		data, err := c.do(ctx, "GET", path, nil)
		if err != nil {
			lastErr = err
			continue
		}
		stats := ParseStatsJSON(data)
		if stats != nil && len(stats) > 0 {
			out, _ := json.MarshalIndent(stats, "", "  ")
			return string(out), nil
		}
		lastErr = fmt.Errorf("no engagement counters found in response: %s", trunc(data, 800))
	}
	return "", lastErr
}

// GetNotifications returns the member's recent notifications. Tries the known
// endpoint variants; the caller parses the winner.
func (c *Client) GetNotifications(ctx context.Context, count int) (string, error) {
	if count <= 0 || count > 50 {
		count = 20
	}
	candidates := []string{
		fmt.Sprintf("notifications/notificationsV2?count=%d&notificationTypes=INBOX", count),
		fmt.Sprintf("notifications/v2?count=%d&notificationTypes=INBOX&bookmarkCurrentState=true", count),
	}
	var lastErr error
	for _, path := range candidates {
		data, err := c.do(ctx, "GET", path, nil)
		if err == nil {
			return string(data), nil
		}
		lastErr = err
	}
	return "", lastErr
}
