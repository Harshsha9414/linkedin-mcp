// Command server runs the LinkedIn MCP server over Streamable HTTP.
//
// Configuration (environment variables):
//
//	LINKEDIN_ACCESS_TOKEN     developer-panel OAuth token (posting, images)
//	LINKEDIN_SESSION_COOKIE   li_at browser cookie (profile edits, social)
//	ADDR                      listen address, default 127.0.0.1:8080
//	MCP_BEARER_TOKEN          optional; require "Authorization: Bearer <t>" on /mcp
//	LINKEDIN_VERSION          versioned REST API header, default 202501
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"linkedinmcp/internal/config"
	"linkedinmcp/internal/linkedin/official"
	"linkedinmcp/internal/ratelimit"
	"linkedinmcp/internal/linkedin/voyager"
	"linkedinmcp/internal/mcpserver"
)

func main() {
	envPath := flag.String("env", ".env", "path to a .env file loaded before reading config")
	flag.Parse()

	if err := config.LoadEnvFile(*envPath); err != nil {
		log.Fatalf("env file error: %v", err)
	}
	cfg := config.Load()

	logger := log.New(os.Stderr, "", log.LstdFlags)
	logger.Printf("linkedin-mcp starting (transport=%s addr=%s)", cfg.Transport, cfg.Addr)
	if cfg.AccessToken == "" {
		logger.Printf("WARN: LINKEDIN_ACCESS_TOKEN not set — official posting tools will fail")
	}
	if cfg.SessionCookie == "" {
		logger.Printf("WARN: LINKEDIN_SESSION_COOKIE not set — profile editing / social tools will fail")
	}
	if cfg.BearerToken != "" {
		logger.Printf("auth: bearer token required on /mcp")
	}

	deps := &mcpserver.Deps{
		Cfg:      cfg,
		Official: official.New(cfg.AccessToken, cfg.LinkedInVersion),
		Voyager:  voyager.New(cfg.SessionCookie),
		RL:       ratelimit.New(nil),
	}

	srv := mcpserver.NewServer(deps)

	mux := http.NewServeMux()
	mux.Handle("/mcp", bearerMiddleware(logger, cfg, mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return srv }, nil)))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"status":"ok","addr":%q,"official_configured":%v,"voyager_configured":%v}`+"\n",
			cfg.Addr, cfg.AccessToken != "", cfg.SessionCookie != "")
	})

	logger.Printf("MCP endpoint ready: http://%s/mcp  (health: http://%s/healthz)", cfg.Addr, cfg.Addr)
	if err := http.ListenAndServe(cfg.Addr, mux); err != nil {
		logger.Fatalf("server error: %v", err)
	}
}

func bearerMiddleware(logger *log.Logger, cfg *config.Config, next http.Handler) http.Handler {
	if cfg.BearerToken == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth != "Bearer "+cfg.BearerToken {
			logger.Printf("rejected request from %s: bad bearer token", r.RemoteAddr)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
