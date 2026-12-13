package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"linkedinmcp/internal/linkedin/voyager"
)

// registerSocial adds social-action tools (Voyager cookie session).
func registerSocial(s *mcp.Server, d *Deps) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_comment",
		Description: "Comment on a post, or reply to a comment when the URN is a comment URN.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		ActionURN string `json:"action_urn" jsonschema:"Post URN (urn:li:ugcPost:... / urn:li:share:...) or comment URN to reply to."`
		Text      string `json:"text" jsonschema:"Comment text."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.AddComment(ctx, in.ActionURN, in.Text); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"commented_on": in.ActionURN})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_comments",
		Description: "Fetch comments on any post (works on posts from other members too).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		ActionURN string `json:"action_urn" jsonschema:"Post URN."`
		Count     *int   `json:"count,omitempty" jsonschema:"Max comments (default 20)."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		out, err := d.Voyager.GetComments(ctx, in.ActionURN, derefInt(in.Count))
		if err != nil {
			return nil, nil, err
		}
		if clean := voyager.ParseCommentsJSON([]byte(out)); clean != nil {
			return jsonOut(clean)
		}
		return text(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "react_to_post",
		Description: "React to a post. reaction_type: LIKE (thumbs up), PRAISE (clap), EMPATHY, APPRECIATION, INTEREST, ENTERTAINMENT.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		ActionURN    string  `json:"action_urn" jsonschema:"Post URN."`
		ReactionType *string `json:"reaction_type,omitempty" jsonschema:"Default LIKE."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.React(ctx, in.ActionURN, str(in.ReactionType)); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"reacted_to": in.ActionURN, "type": str(in.ReactionType)})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "undo_reaction",
		Description: "Remove the member's own reaction from a post.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		ActionURN string `json:"action_urn" jsonschema:"Post URN."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.UndoReaction(ctx, in.ActionURN); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"reaction_removed": in.ActionURN})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "send_connection_invite",
		Description: "Send a connection request to another member.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		MemberURN  string  `json:"member_urn" jsonschema:"Target member URN (urn:li:person:...) or public identifier slug; found via their profile."`
		TrackingID *string `json:"tracking_id,omitempty" jsonschema:"Optional trackingId from their profile entity; improves reliability."`
		Message    *string `json:"message,omitempty" jsonschema:"Optional invitation note."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.SendConnectionInvite(ctx, in.MemberURN, str(in.TrackingID), str(in.Message)); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"invite_sent_to": in.MemberURN})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_pending_invites",
		Description: "List received connection invites awaiting a decision (includes invitation ids and shared secrets for accept_invite).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		out, err := d.Voyager.ListPendingInvites(ctx)
		if err != nil {
			return nil, nil, err
		}
		return text(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "accept_invite",
		Description: "Accept a received connection invite by its invitation id and shared secret from list_pending_invites.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		InvitationID string `json:"invitation_id" jsonschema:"Invitation id from list_pending_invites."`
		SharedSecret string `json:"shared_secret" jsonschema:"Shared secret from list_pending_invites."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		if err := d.Voyager.AcceptInvite(ctx, in.InvitationID, in.SharedSecret); err != nil {
			return nil, nil, err
		}
		return jsonOut(map[string]any{"accepted": in.InvitationID})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_my_feed",
		Description: "Fetch recent updates from the member's home feed as clean JSON: post URNs, authors, text, timestamps.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Count *int `json:"count,omitempty" jsonschema:"Max updates (default 10, max 50)."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		out, err := d.Voyager.GetFeed(ctx, derefInt(in.Count))
		if err != nil {
			return nil, nil, err
		}
		if clean := voyager.ParseFeedJSON([]byte(out)); clean != nil {
			return jsonOut(clean)
		}
		return text(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_post_stats",
		Description: "Get engagement stats for a post: reactions, comments, impressions (where LinkedIn exposes them).",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		PostURN string `json:"post_urn" jsonschema:"Post URN (urn:li:ugcPost:... / urn:li:share:... / urn:li:activity:...)."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		out, err := d.Voyager.GetPostStats(ctx, in.PostURN)
		if err != nil {
			return nil, nil, err
		}
		return text(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_notifications",
		Description: "Fetch recent notifications (comments on your posts, reactions, mentions) as clean JSON. Great starting point for 'reply to my comments' workflows — pair with add_comment using the referenced post URNs.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Count *int `json:"count,omitempty" jsonschema:"Max notifications (default 20, max 50)."`
	}) (*mcp.CallToolResult, any, error) {
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		out, err := d.Voyager.GetNotifications(ctx, derefInt(in.Count))
		if err != nil {
			return nil, nil, err
		}
		if clean := voyager.ParseNotificationsJSON([]byte(out)); clean != nil {
			return jsonOut(clean)
		}
		return text(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "voyager_request",
		Description: "Advanced: perform an arbitrary authenticated call to LinkedIn's internal Voyager API. Use to probe endpoints or fetch data no dedicated tool covers. path is relative to /voyager/api/ (e.g. 'identity/profiles/<id>/positions') or an absolute https URL.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in struct {
		Method string  `json:"method" jsonschema:"HTTP method: GET, POST, PUT, PATCH or DELETE."`
		Path   string  `json:"path" jsonschema:"Endpoint path relative to /voyager/api/, or an absolute URL."`
		Body   *string `json:"body,omitempty" jsonschema:"Optional JSON body as a string."`
	}) (*mcp.CallToolResult, any, error) {
		var body any
		if s := str(in.Body); s != "" {
			if err := jsonUnmarshalStr(s, &body); err != nil {
				return nil, nil, err
			}
		}
		if err := d.RL.Wait(ctx, "social"); err != nil {
			return nil, nil, err
		}
		out, err := d.Voyager.GenericRequest(ctx, in.Method, in.Path, body)
		if err != nil {
			return nil, nil, err
		}
		return text(out)
	})
}
