# Security Policy

## Supported versions

Only the latest `main` branch is supported; pull latest before reporting.

## Reporting a vulnerability

**Do not open a public issue.** Email the maintainer or use GitHub's
*Report a vulnerability* (Security → Advisories → New draft advisory) with:

- A description and impact assessment
- Reproduction steps (a minimal probe with `voyager_request` is ideal)
- Any relevant logs — **redacted**: no tokens, cookies, or account identifiers

Expect a response within ~7 days.

## Scope

In scope:

- Credential leakage via the server (bearer-token bypass, response echo of secrets)
- SSRF or request-smuggling through `voyager_request` / `upload_image` URL handling
- Anything allowing an MCP client to act on a *different* member's account than configured

Out of scope (won't fix, by design):

- LinkedIn-side risks of using internal endpoints with a session cookie — that is the documented, deliberate design of this tool
- Rate-limit evasion techniques

## Safe handling of your own credentials

- `li_at` and OAuth tokens grant full account access — treat them like passwords
- Never commit `.env`; never paste credentials into bug reports or chats
- Rotate the `li_at` cookie by signing out of all LinkedIn sessions; rotate the
  OAuth token from the developer portal
