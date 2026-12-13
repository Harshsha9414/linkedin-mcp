# Changelog

## 0.2.0 — 2026-12-13

- **Clean tool outputs**: `get_my_profile`, `get_my_feed`, comments tools now return parsed, structured JSON instead of raw normalized blobs (raw payload is surfaced automatically if parsing misses the current schema)
- **New tools** (31 total):
  - `edit_post` — real text editing of published posts via the session API
  - `get_post_stats` — engagement counters (reactions, comments, impressions where exposed)
  - `get_notifications` — recent comments/reactions/mentions as clean JSON

## 0.1.0 — 2026-12-13

Initial release.

- Streamable HTTP MCP server (official MCP Go SDK), stateless, no database
- Hybrid auth: official LinkedIn REST API (OAuth token) + internal Voyager API (li_at cookie)
- 28 tools:
  - posts & images (official API): create_post, delete_post, get_my_posts, get_post_comments, upload_image
  - profile editing (Voyager): headline, about, experience, education, projects, certifications, skills, delete_profile_item, get_my_profile
  - social (Voyager): add_comment, get_comments, react_to_post, undo_reaction, send_connection_invite, list_pending_invites, accept_invite, get_my_feed
  - diagnostics: check_auth_status; advanced: voyager_request
- Conservative rate limiting with human-like jitter
- Bearer-token auth for the HTTP endpoint, .env file support
- Dockerfile + docker-compose.yml; Caddy & nginx reverse-proxy configs with streaming-safe settings
