// Package config loads server configuration from environment variables.
package config

import (
	"os"
	"strings"
)

// Config holds all runtime configuration for the MCP server.
type Config struct {
	// Transport is the MCP transport type. Only "http" is supported (v1).
	Transport string
	// Addr is the listen address for the HTTP server, e.g. "127.0.0.1:8080".
	Addr string

	// AccessToken is the LinkedIn developer-panel OAuth token
	// (scopes: w_member_social + OpenID Connect). Used for posting, images,
	// and profile reads via the official REST API.
	AccessToken string
	// SessionCookie is the li_at browser session cookie value. Used for
	// profile editing and social actions via LinkedIn's internal Voyager API.
	SessionCookie string
	// LinkedInVersion is the LinkedIn-Version header for the official
	// versioned REST API, e.g. "202501".
	LinkedInVersion string

	// BearerToken, when set, requires every MCP HTTP request to carry
	// "Authorization: Bearer <token>". Recommended when exposing the server
	// beyond localhost.
	BearerToken string
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// Load reads configuration from the environment.
func Load() *Config {
	c := &Config{
		Transport:       getenv("TRANSPORT", "http"),
		Addr:            getenv("ADDR", "127.0.0.1:8080"),
		AccessToken:     strings.TrimSpace(os.Getenv("LINKEDIN_ACCESS_TOKEN")),
		SessionCookie:   normalizeSessionCookie(os.Getenv("LINKEDIN_SESSION_COOKIE")),
		LinkedInVersion: getenv("LINKEDIN_VERSION", "202501"),
		BearerToken:     strings.TrimSpace(os.Getenv("MCP_BEARER_TOKEN")),
	}
	return c
}

// normalizeSessionCookie accepts either the raw li_at value or a full
// "li_at=..." cookie string.
func normalizeSessionCookie(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.Index(v, "li_at="); i >= 0 {
		v = v[i+len("li_at="):]
	}
	if i := strings.IndexAny(v, "; \t"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}
