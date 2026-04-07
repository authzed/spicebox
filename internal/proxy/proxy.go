package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"

	authzed "github.com/authzed/authzed-go/v1"
	"github.com/authzed/spicebox/internal/debuglog"
)

// OnToolsDiscovered is called when the proxy first sees the agent's tool
// definitions. It should translate permissions and write relationships to
// SpiceDB. The proxy blocks the first request until this returns.
type OnToolsDiscovered func(tools []ToolDef) error

// Server is the HTTP proxy that intercepts Anthropic API responses.
type Server struct {
	httpServer *http.Server
	listener   net.Listener
	Port       int
	rewriter   *Rewriter
	upstream   string

	// Lazy init: permission checking is disabled until tools are discovered.
	onToolsDiscovered OnToolsDiscovered
	initOnce          sync.Once
	initialized       bool
	initErr           error
	mu                sync.RWMutex
}

// Config holds the configuration for the proxy server.
type Config struct {
	Client            *authzed.Client
	CWD               string
	Upstream          string
	Approver          *Approver
	OnToolsDiscovered OnToolsDiscovered // called on first request with agent's tools
}

// Start creates and starts the proxy server on a random available port.
func Start(cfg Config) (*Server, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}

	port := listener.Addr().(*net.TCPAddr).Port
	checker := NewChecker(cfg.Client, cfg.CWD, cfg.Approver)
	rewriter := NewRewriter(checker)

	s := &Server{
		listener:          listener,
		Port:              port,
		rewriter:          rewriter,
		upstream:          strings.TrimRight(cfg.Upstream, "/"),
		onToolsDiscovered: cfg.OnToolsDiscovered,
		initialized:       cfg.OnToolsDiscovered == nil, // if no callback, start ready
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleRequest)
	s.httpServer = &http.Server{Handler: mux}

	go func() {
		if err := s.httpServer.Serve(listener); err != http.ErrServerClosed {
			debuglog.Printf("proxy: serve error: %v", err)
		}
	}()

	debuglog.Printf("proxy: listening on port %d, upstream=%s", port, cfg.Upstream)
	return s, nil
}

// Stop gracefully shuts down the proxy server.
func (s *Server) Stop(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

// BaseURL returns the base URL for this proxy server.
func (s *Server) BaseURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d", s.Port)
}

func (s *Server) handleRequest(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/v1/messages" {
		s.handleMessages(w, r)
		return
	}
	s.proxyPassThrough(w, r)
}

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}
	if err := r.Body.Close(); err != nil {
		debuglog.Printf("proxy: failed to close request body: %v", err)
	}

	// Lazy init: extract tools from the first request.
	if err := s.ensureInitialized(body); err != nil {
		debuglog.Printf("proxy: initialization failed: %v", err)
		http.Error(w, fmt.Sprintf("permission initialization failed: %v", err), http.StatusInternalServerError)
		return
	}

	isStreaming := strings.Contains(string(body), `"stream":true`) ||
		strings.Contains(string(body), `"stream": true`)

	upstreamURL := s.upstream + r.URL.RequestURI()
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, upstreamURL, strings.NewReader(string(body)))
	if err != nil {
		http.Error(w, "failed to create upstream request", http.StatusInternalServerError)
		return
	}

	for _, h := range []string{
		"Content-Type", "X-Api-Key", "Anthropic-Version",
		"Anthropic-Beta", "Authorization",
	} {
		if v := r.Header.Get(h); v != "" {
			upReq.Header.Set(h, v)
		}
	}

	resp, err := http.DefaultClient.Do(upReq)
	if err != nil {
		debuglog.Printf("proxy: upstream request failed: %v", err)
		http.Error(w, "upstream request failed", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		copyHeaders(w.Header(), resp.Header)
		w.WriteHeader(resp.StatusCode)
		if _, err := io.Copy(w, resp.Body); err != nil {
			debuglog.Printf("proxy: failed to copy error response: %v", err)
		}
		return
	}

	ctx := r.Context()

	if isStreaming {
		copyHeaders(w.Header(), resp.Header)
		w.WriteHeader(resp.StatusCode)
		if err := s.rewriter.RewriteStreaming(ctx, resp.Body, w); err != nil {
			debuglog.Printf("proxy: streaming rewrite error: %v", err)
		}
	} else {
		respBody, err := io.ReadAll(resp.Body)
		if err != nil {
			http.Error(w, "failed to read upstream response", http.StatusBadGateway)
			return
		}

		rewritten, err := s.rewriter.RewriteNonStreaming(ctx, respBody)
		if err != nil {
			debuglog.Printf("proxy: non-streaming rewrite error: %v", err)
			rewritten = respBody
		}

		copyHeaders(w.Header(), resp.Header)
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(rewritten)))
		w.WriteHeader(resp.StatusCode)
		if _, err := w.Write(rewritten); err != nil {
			debuglog.Printf("proxy: failed to write response: %v", err)
		}
	}
}

// ensureInitialized extracts tools from the request body on the first call
// and invokes the OnToolsDiscovered callback.
func (s *Server) ensureInitialized(body []byte) error {
	s.mu.RLock()
	if s.initialized {
		s.mu.RUnlock()
		return s.initErr
	}
	s.mu.RUnlock()

	s.initOnce.Do(func() {
		var req MessageRequest
		if err := json.Unmarshal(body, &req); err != nil {
			debuglog.Printf("proxy: failed to parse request for tool discovery: %v", err)
			// Not fatal — proceed without tools.
		}

		var tools []ToolDef
		if len(req.Tools) > 0 {
			if err := json.Unmarshal(req.Tools, &tools); err != nil {
				debuglog.Printf("proxy: failed to parse tools array: %v", err)
			}
		}

		debuglog.Printf("proxy: discovered %d tools from agent", len(tools))
		for _, t := range tools {
			debuglog.Printf("proxy:   tool: %s — %s", t.Name, t.Description)
		}

		if s.onToolsDiscovered != nil {
			s.initErr = s.onToolsDiscovered(tools)
		}

		s.mu.Lock()
		s.initialized = true
		s.mu.Unlock()
	})

	return s.initErr
}

func (s *Server) proxyPassThrough(w http.ResponseWriter, r *http.Request) {
	upstreamURL := s.upstream + r.URL.RequestURI()
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, upstreamURL, r.Body)
	if err != nil {
		http.Error(w, "failed to create upstream request", http.StatusInternalServerError)
		return
	}

	for k, vv := range r.Header {
		for _, v := range vv {
			upReq.Header.Add(k, v)
		}
	}

	resp, err := http.DefaultClient.Do(upReq)
	if err != nil {
		http.Error(w, "upstream request failed", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	copyHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	if _, err := io.Copy(w, resp.Body); err != nil {
		debuglog.Printf("proxy: failed to copy passthrough response: %v", err)
	}
}

func copyHeaders(dst, src http.Header) {
	for k, vv := range src {
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}
