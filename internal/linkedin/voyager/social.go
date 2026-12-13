package voyager

import (
	"context"
	"fmt"
	"strings"
)

// AddComment posts a comment on a post (or replies to a comment when the URN
// is a comment URN).
func (c *Client) AddComment(ctx context.Context, actionURN, text string) error {
	urn, err := c.MemberURN(ctx)
	if err != nil {
		return err
	}
	body := map[string]any{
		"actor":  map[string]any{"urn": urn},
		"object": map[string]any{"urn": actionURN},
		"message": map[string]any{
			"text": text,
		},
	}
	_, err = c.do(ctx, "POST", "socialActions/"+urlEncodeID(actionURN)+"/comments", body)
	return err
}

// GetComments returns the raw comments payload for a post.
func (c *Client) GetComments(ctx context.Context, actionURN string, count int) (string, error) {
	if count <= 0 || count > 100 {
		count = 20
	}
	data, err := c.do(ctx, "GET", fmt.Sprintf("socialActions/%s/comments?count=%d", urlEncodeID(actionURN), count), nil)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// React adds a reaction to a post. reactionType is one of: LIKE, PRAISE,
// EMPATHY, APPRECIATION, INTEREST, ENTERTAINMENT (LIKE is the thumbs-up).
func (c *Client) React(ctx context.Context, actionURN, reactionType string) error {
	if reactionType == "" {
		reactionType = "LIKE"
	}
	_, err := c.do(ctx, "POST", "socialActions/"+urlEncodeID(actionURN)+"/reactions",
		map[string]any{"reactionType": reactionType})
	return err
}

// UndoReaction removes the viewer's reaction from a post.
func (c *Client) UndoReaction(ctx context.Context, actionURN string) error {
	urn, err := c.MemberURN(ctx)
	if err != nil {
		return err
	}
	_, err = c.do(ctx, "DELETE", "socialActions/"+urlEncodeID(actionURN)+"/reactions/"+urlEncodeID(urn), nil)
	return err
}

// SendConnectionInvite sends a connection request to a member URN.
// trackingID is the member's trackingId (base64) when known; it improves
// acceptance reliability but may be empty.
func (c *Client) SendConnectionInvite(ctx context.Context, memberURN, trackingID, message string) error {
	if !strings.HasPrefix(memberURN, "urn:li:person:") {
		memberURN = "urn:li:person:" + memberURN
	}
	invitee := map[string]any{"inviteeUrn": memberURN}
	if trackingID != "" {
		invitee["trackingId"] = trackingID
	}
	body := map[string]any{
		"emberEntityName": "growth.ember.nus",
		"invitationsCount": 0,
		"invitee": map[string]any{
			"com.linkedin.voyager.growth.invitation.GenericInvitee": invitee,
		},
		"customMessage": message,
	}
	_, err := c.do(ctx, "POST", "relationships/invitation/"+urlEncodeID(memberURN), body)
	return err
}

// ListPendingInvites returns the raw payload of received connection invites.
func (c *Client) ListPendingInvites(ctx context.Context) (string, error) {
	data, err := c.do(ctx, "GET", "relationships/memberRelationships?q=receivedInvitation&count=50", nil)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// AcceptInvite accepts a received connection invite by its invitation id and
// shared secret (both visible in list_pending_invites output).
func (c *Client) AcceptInvite(ctx context.Context, invitationID, sharedSecret string) error {
	path := fmt.Sprintf("relationships/invitation/%s?action=accept&invitationId=%s&sharedSecret=%s",
		invitationID, invitationID, sharedSecret)
	_, err := c.do(ctx, "POST", path, nil)
	return err
}

// GetFeed returns the home feed updates (raw normalized JSON).
func (c *Client) GetFeed(ctx context.Context, count int) (string, error) {
	if count <= 0 || count > 50 {
		count = 10
	}
	data, err := c.do(ctx, "GET", fmt.Sprintf("feed/updates?count=%d&includeLongArrayMedia=true&q=network", count), nil)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// GenericRequest performs an arbitrary authenticated Voyager call; used by
// the `voyager_request` MCP tool to probe/adjust undocumented endpoints.
func (c *Client) GenericRequest(ctx context.Context, method, path string, body any) (string, error) {
	data, err := c.do(ctx, method, path, body)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
