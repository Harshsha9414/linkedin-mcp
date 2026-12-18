# LinkedIn MCP Server

[![CI](https://github.com/Harshsha9414/linkedin-mcp/actions/workflows/ci.yml/badge.svg)](https://github.com/Harshsha9414/linkedin-mcp/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Model Context Protocol](https://img.shields.io/badge/MCP-compatible-purple)](https://modelcontextprotocol.io)
[![M8ven Score](https://m8ven.ai/badge/mcp/harshsha9414-linkedin-mcp-kcyxzw?v=a59d865b97db5cd832c255d486b3ef3b)](https://m8ven.ai/mcp/harshsha9414-linkedin-mcp-kcyxzw?s=readme)

A [Model Context Protocol](https://modelcontextprotocol.io) server that gives an AI agent **full control of a LinkedIn account** — posting, image uploads, post editing, profile editing (experience, education, projects, certifications, skills, headline, about), comments, reactions, connection invites, feed reading, post analytics and notifications.

Single Go binary. Streamable HTTP transport. Stateless. No database.

```text
                    ┌──────────────────────────────┐
   MCP client       │      linkedin-mcp (Go)       │
  (Claude, Cursor,  │  ┌────────────────────────┐  │
   Rakazo, ...) ───►│  │   28 MCP tools         │  │
   Streamable HTTP  │  └───────────┬────────────┘  │
                    │   ┌──────────┴─────────────┐ │
                    │   │ official REST client   │──► api.linkedin.com
                    │   │ (OAuth token)          │    posting, images, reads
                    │   ├────────────────────────┤
                    │   │ voyager session client │──► www.linkedin.com
                    │   │ (li_at cookie + CSRF)  │    profile edits, social
                    │   └────────────────────────┘
                    │   conservative rate limiter  │
                    └──────────────────────────────┘
```

> [!WARNING]
> **Unofficial endpoints inside.** Profile editing and social actions use LinkedIn's internal ("Voyager") web API — the same endpoints linkedin.com itself calls — authenticated with your browser session cookie. This is a **gray area under LinkedIn's Terms of Service** and carries some account-restriction risk. Posting/image tools use the fully sanctioned official API. Use on your **own account only**, keep automation human-like (the built-in rate limiter enforces this), and understand the risk before deploying. Not affiliated with or endorsed by LinkedIn.

## Why two auth paths?

LinkedIn's official self-serve API can read your profile and publish posts, but **cannot edit profile sections** — those write APIs are reserved for the LinkedIn Partner Program. This server takes the pragmatic hybrid:

| Credential | Env var | Powers | Compliance |
|---|---|---|---|
| Developer-panel OAuth token | `LINKEDIN_ACCESS_TOKEN` | `create_post`, `delete_post`, `get_my_posts`, `get_post_comments`, `upload_image` | Fully sanctioned |
| Browser `li_at` session cookie | `LINKEDIN_SESSION_COOKIE` | profile editing, comments, reactions, invites, feed | Internal API — gray area |

## Tools (31)

**Diagnostics**
- `check_auth_status` — validates both credentials, reports capabilities and expiry

**Posts & media** *(official API)*
- `create_post` — publish a post, optionally with an attached image
- `delete_post`, `get_my_posts`, `get_post_comments`
- `edit_post` — real text editing of published posts *(via session API; the official API cannot edit posts)*
- `upload_image` — local file or URL → returns an `image_urn` for `create_post`

**Profile** *(session; sections: experience, education, project, certification, skill)*
- `get_my_profile` — returned as **clean structured JSON** (name, headline, about, location, experience, education, projects, certifications, skills — each entry with its URN)
- `update_headline`, `update_about`
- `add_experience`, `update_experience`, `add_education`, `update_education`
- `add_project`, `update_project`, `add_certification`, `update_certification`
- `add_skill`, `delete_profile_item`

**Social & insights** *(session)*
- `add_comment`, `get_comments`, `react_to_post`, `undo_reaction`
- `send_connection_invite`, `list_pending_invites`, `accept_invite`
- `get_my_feed` — clean JSON: post URNs, authors, text, timestamps
- `get_post_stats` — reactions / comments / impressions per post
- `get_notifications` — recent comments, reactions and mentions as clean JSON (great for "reply to my comments" workflows)

**Advanced**
- `voyager_request` — arbitrary authenticated probe of LinkedIn's internal API; use to debug or extend coverage of undocumented endpoints

## Quick start

### 1. Build

```bash
go build -o linkedin-mcp ./cmd/server
```

### 2. Get the two credentials

**Official token** (~2-month validity, powers posting):

1. Create an app at [developer.linkedin.com/apps](https://www.linkedin.com/developers/apps)
2. **Products** tab → add **"Share on LinkedIn"** and **"Sign In with LinkedIn using OpenID Connect"**
3. **Auth** tab → open the **OAuth 2.0 tools** link → *Generate Access Token* with scopes `w_member_social openid profile email`

**Session cookie** (months-long validity, powers profile editing + social):

1. Log into linkedin.com, DevTools → **Application → Cookies → linkedin.com**
2. Copy the value of **`li_at`** (raw value or full `li_at=...` string both work)
3. Refresh it whenever `check_auth_status` reports it invalid; rotating it means signing out of all sessions

### 3. Configure and run

```bash
cp .env.example .env   # fill in your values — real env vars always win over the file
./linkedin-mcp         # listens on 127.0.0.1:8000 (set ADDR to change)
```

Or with plain exports:

```bash
export LINKEDIN_ACCESS_TOKEN="..."
export LINKEDIN_SESSION_COOKIE="..."
export MCP_BEARER_TOKEN="$(openssl rand -hex 32)"   # recommended: require auth on /mcp
./linkedin-mcp
```

### 4. Connect your MCP client

```json
{
  "mcpServers": {
    "linkedin": {
      "transport": "http",
      "url": "http://127.0.0.1:8000/mcp",
      "headers": { "Authorization": "Bearer <MCP_BEARER_TOKEN>" }
    }
  }
}
```

First call: `check_auth_status`. Then `get_my_posts` (safe read) before anything else.

## Docker

```bash
docker compose up -d --build
```

- Reads `.env` from the project directory automatically
- MCP endpoint on `http://127.0.0.1:8000/mcp`
- `restart: unless-stopped` + healthcheck; logs via `docker compose logs -f linkedin-mcp`
- The container binds to loopback only — put a TLS proxy in front for remote access (next section)

## Deploy on your own server

1. **DNS**: `A` record, e.g. `linkedin.yourdomain.com` → server IP
2. **Server**: install Docker, clone the repo, fill `.env`, `docker compose up -d --build`
3. **TLS proxy** (required — MCP streaming breaks behind naive proxies):
   - Caddy (automatic HTTPS): copy [`deploy/Caddyfile`](deploy/Caddyfile) to `/etc/caddy/Caddyfile`, adjust the domain
   - nginx: [`deploy/nginx-linkedin-mcp.conf`](deploy/nginx-linkedin-mcp.conf) + `certbot --nginx` (buffering off and long timeouts pre-configured)
4. Generate a strong token: `openssl rand -hex 32` → `MCP_BEARER_TOKEN` in `.env`
5. Point your client at `https://linkedin.yourdomain.com/mcp`

Firewall note: allow 80/443; **do not** expose port 8000.

## Scheduled posting

The server is intentionally stateless — schedule on the agent side: have your agent platform (cron, automation, workflow) call `create_post` at the chosen time. Because the server holds no queue, there's nothing to persist or migrate.

## Configuration reference

| Variable | Default | Purpose |
|---|---|---|
| `LINKEDIN_ACCESS_TOKEN` | — | Official API token (posting, images, reads) |
| `LINKEDIN_SESSION_COOKIE` | — | `li_at` cookie (profile editing, social) |
| `MCP_BEARER_TOKEN` | — | Require `Authorization: Bearer <t>` on `/mcp` |
| `ADDR` | `127.0.0.1:8080` | Listen address |
| `LINKEDIN_VERSION` | `202501` | Versioned REST API header |
| `-env` flag | `.env` | Custom env-file path |

### Rate limiting

A token-bucket limiter with random human-like jitter protects the account. Defaults:

| Category | Per hour | Burst |
|---|---|---|
| Official API reads | 60 | 10 |
| Posts (create/delete) | 30 | 5 |
| Profile edits | 15 | 3 |
| Social actions | 25 | 5 |

Override by editing `internal/ratelimit/ratelimit.go` (v1 keeps this in code — lower the numbers if you want to be extra careful).

## Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| `INVALID_ACCESS_TOKEN` (401) | Token expired/revoked | Re-generate via OAuth 2.0 tools (~60-day TTL) |
| Voyager "no JSESSIONID" / 403 | `li_at` expired or rejected | Re-copy cookie; rotate by signing out of all sessions |
| `bind: address already in use` | Port taken | `ADDR=127.0.0.1:8000 ./linkedin-mcp` |
| Streamed calls hang behind nginx | Proxy buffering | Use [`deploy/nginx-linkedin-mcp.conf`](deploy/nginx-linkedin-mcp.conf) |
| A Voyager tool errors with LinkedIn's raw response | Endpoint drift (undocumented APIs change) | Inspect the error body, use `voyager_request` to probe, adjust `internal/linkedin/voyager/*.go` |
| Official API can't edit posts | LinkedIn limitation | Pattern: `delete_post` → `create_post` |

## Project structure

```
cmd/server/            entrypoint: flags, env loading, HTTP + bearer middleware
internal/config/       env parsing, .env file loader
internal/ratelimit/    token-bucket limiter with human-like jitter
internal/linkedin/
  official/            sanctioned REST client: posts, images, OIDC identity
  voyager/             internal-API client: session bootstrap, profile CRUD, social
internal/mcpserver/    MCP server + 28 tool handlers with schema generation
deploy/                Caddy + nginx configs for public deployment
```

Built with the [official MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk).

## Security notes

- **Never commit `.env`** — it's gitignored; `.env.example` is the template
- Set `MCP_BEARER_TOKEN` whenever the server is reachable beyond localhost
- Everything the agent does is executed **as your account** — the tools are not sandboxed beyond rate limiting
- Report vulnerabilities per [SECURITY.md](SECURITY.md); please do not open public issues for credential-handling bugs

## Disclaimer

This project is an independent tool and is **not affiliated with, endorsed by, or sponsored by LinkedIn Corporation**. "LinkedIn" is a trademark of LinkedIn Corporation. Use of the internal API endpoints may violate LinkedIn's User Agreement; the authors take no responsibility for account actions, data loss, or other consequences. Intended for personal automation on your own account, at modest, human-like volumes.

## Contributing

PRs welcome — see [CONTRIBUTING.md](CONTRIBUTING.md). Especially useful: reporting/fixing Voyager endpoint drift with captured (redacted) payloads, and adding section coverage (languages, honors, projects media, …).

## License

[MIT](LICENSE)
