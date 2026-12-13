# Contributing

Thanks for helping improve linkedin-mcp! This document covers the essentials.

## Project purpose & guardrails

This server gives an agent control of **one's own** LinkedIn account via the
official API (where possible) and LinkedIn's internal web API (where the
official API falls short). Contributions that encourage spam, bulk scraping,
or mass-automation will not be accepted, and the conservative rate limiter is
a deliberate design feature — don't remove it.

## Development

```bash
go build ./...          # compile
go vet ./...            # static checks (CI runs both)
go build -o linkedin-mcp ./cmd/server && ./linkedin-mcp   # run locally
```

Code layout is described in the README. Tool handlers live in
`internal/mcpserver/tools_*.go`; LinkedIn transport logic in
`internal/linkedin/{official,voyager}`.

## Adding a tool

1. Add the capability method on the appropriate client (`official/` or `voyager/`)
2. Register a typed handler in the matching `tools_*.go` file — the MCP SDK
   infers the JSON schema from the input struct (`jsonschema` struct tags)
3. Wrap every side-effecting call with the rate limiter category it belongs to
4. Keep errors self-describing: include LinkedIn's raw response body so users
   can debug undocumented-endpoint drift

## Reporting Voyager endpoint drift

The internal endpoints are undocumented and change occasionally. When a tool
starts failing:

1. Run `check_auth_status` to confirm credentials are fine
2. Use the `voyager_request` tool (or curl with your own cookie) to capture the
   raw request/response
3. **Redact all personal data** (names, ids, tokens, cookies) before sharing
4. Open an issue with the endpoint path, method, payload shape, and error status

## Submitting a PR

- Keep PRs focused; one feature or fix per PR
- Run `go build ./... && go vet ./...` before pushing
- No secrets in commits: `.env`, tokens, cookies, or real account data
- Describe what changed and why; link to related issues

## Reporting security issues

Do **not** open public issues for security problems — see [SECURITY.md](SECURITY.md).
