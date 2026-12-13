# Changelog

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
