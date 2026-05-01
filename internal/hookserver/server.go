package hookserver

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"

	authzed "github.com/authzed/authzed-go/v1"
)

// ServerOption is a functional option for configuring the hook server.
type ServerOption func(*serverConfig)

type serverConfig struct {
	bypassToolCalls       bool
	grantSessionToken     string
	grantSigningKey       []byte
	grantTranslateFn      TranslateFn
	grantWriteRelsFn      WriteRelsFn
	grantSandboxCheckFn   SandboxCheckFn
	grantExclusionCheckFn ExclusionCheckFn
}

// WithBypassToolCalls configures whether all tool calls should be allowed
// without checking SpiceDB.
func WithBypassToolCalls(bypass bool) ServerOption {
	return func(c *serverConfig) {
		c.bypassToolCalls = bypass
	}
}

// WithGrant enables grant handling on the server with the given dependencies.
func WithGrant(sessionToken string, signingKey []byte, translateFn TranslateFn, writeRelsFn WriteRelsFn, sandboxCheckFn SandboxCheckFn, exclusionCheckFn ExclusionCheckFn) ServerOption {
	return func(c *serverConfig) {
		c.grantSessionToken = sessionToken
		c.grantSigningKey = signingKey
		c.grantTranslateFn = translateFn
		c.grantWriteRelsFn = writeRelsFn
		c.grantSandboxCheckFn = sandboxCheckFn
		c.grantExclusionCheckFn = exclusionCheckFn
	}
}

// Server is the HTTP hook server that listens for Claude Code hook requests.
type Server struct {
	httpServer *http.Server
	listener   net.Listener
	Port       int
}

// Start creates and starts the hook server on a random available port.
// serverNames are the configured MCP server names, passed through to the handler.
func Start(client *authzed.Client, cwd string, serverNames []string, opts ...ServerOption) (*Server, error) {
	return StartOnPort(client, cwd, serverNames, 0, opts...)
}

// StartOnPort creates and starts the hook server on the given port.
// If port is 0, a random available port is chosen.
func StartOnPort(client *authzed.Client, cwd string, serverNames []string, port int, opts ...ServerOption) (*Server, error) {
	var cfg serverConfig
	for _, o := range opts {
		o(&cfg)
	}

	addr := fmt.Sprintf(":%d", port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", addr, err)
	}

	port = listener.Addr().(*net.TCPAddr).Port

	mux := http.NewServeMux()

	var grantHandler *GrantHandler
	if cfg.grantSigningKey != nil {
		grantHandler = NewGrantHandler(cfg.grantSigningKey, cfg.grantSessionToken, cwd, cfg.grantTranslateFn, cfg.grantWriteRelsFn, cfg.grantSandboxCheckFn, cfg.grantExclusionCheckFn)
		mux.HandleFunc("/grant/prepare", grantHandler.HandlePrepare)
		mux.HandleFunc("/grant/confirm", grantHandler.HandleConfirm)
	}

	commandFilePath := ""
	if grantHandler != nil {
		commandFilePath = filepath.Join(cwd, ".claude", "commands", "spicebox-grant.md")
	}

	handler := NewHandler(client, cwd, serverNames, grantHandler, commandFilePath)
	handler.SetBypassToolCalls(cfg.bypassToolCalls)
	mux.Handle("/check", handler)

	httpServer := &http.Server{Handler: mux}

	go func() {
		if err := httpServer.Serve(listener); err != http.ErrServerClosed {
			fmt.Printf("hookserver: serve error: %v\n", err)
		}
	}()

	return &Server{
		httpServer: httpServer,
		listener:   listener,
		Port:       port,
	}, nil
}

// Stop gracefully shuts down the hook server.
func (s *Server) Stop(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}
