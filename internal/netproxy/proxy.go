// Package netproxy provides a filtering HTTP CONNECT proxy that restricts
// outbound connections to a set of allowed hostnames. Used with sandbox-exec
// to enforce network policy: the sandbox restricts to localhost only, and
// this proxy handles the allowlist filtering.
package netproxy

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/authzed/spicebox/internal/debuglog"
)

// Server is a filtering forward proxy that only allows CONNECT to allowed hosts.
type Server struct {
	allowedHosts map[string]bool
	listener     net.Listener
	httpServer   *http.Server
	Port         int
}

// Start creates and starts the filtering proxy on a random localhost port.
// Only connections to hosts in allowedHosts are permitted (exact match).
func Start(allowedHosts []string, hostReasons map[string]string) (*Server, error) {
	hostSet := make(map[string]bool, len(allowedHosts))
	for _, h := range allowedHosts {
		hostSet[strings.ToLower(h)] = true
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("netproxy: listen: %w", err)
	}

	port := listener.Addr().(*net.TCPAddr).Port

	s := &Server{
		allowedHosts: hostSet,
		listener:     listener,
		Port:         port,
	}
	s.httpServer = &http.Server{Handler: s}

	debuglog.Printf("netproxy: filtering proxy listening on localhost:%d", port)
	for _, h := range allowedHosts {
		reason := hostReasons[h]
		if reason != "" {
			debuglog.Printf("netproxy:   allow %s (%s)", h, reason)
		} else {
			debuglog.Printf("netproxy:   allow %s", h)
		}
	}

	go func() {
		if err := s.httpServer.Serve(listener); err != http.ErrServerClosed {
			debuglog.Printf("netproxy: serve error: %v", err)
		}
	}()

	return s, nil
}

// URL returns the proxy URL for use in HTTP_PROXY/HTTPS_PROXY env vars.
func (s *Server) URL() string {
	return fmt.Sprintf("http://127.0.0.1:%d", s.Port)
}

// Stop shuts down the proxy server.
func (s *Server) Stop() {
	if s.httpServer != nil {
		_ = s.httpServer.Close()
	}
}

// ServeHTTP handles incoming proxy requests.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		s.handleConnect(w, r)
		return
	}
	s.handleHTTP(w, r)
}

// handleConnect handles HTTPS CONNECT tunneling requests.
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		// No port — use the host as-is.
		host = r.Host
		port = "443"
	}

	if !s.isAllowed(host) {
		debuglog.Printf("netproxy: DENY CONNECT %s (not in allowlist)", r.Host)
		http.Error(w, "connection to "+host+" is not allowed by network policy", http.StatusForbidden)
		return
	}

	targetAddr := net.JoinHostPort(host, port)
	targetConn, err := net.Dial("tcp", targetAddr)
	if err != nil {
		debuglog.Printf("netproxy: dial %s failed: %v", targetAddr, err)
		http.Error(w, "failed to connect to "+targetAddr, http.StatusBadGateway)
		return
	}

	hijacker, ok := w.(http.Hijacker)
	if !ok {
		targetConn.Close()
		http.Error(w, "hijacking not supported", http.StatusInternalServerError)
		return
	}

	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		targetConn.Close()
		debuglog.Printf("netproxy: hijack failed: %v", err)
		return
	}

	_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))

	debuglog.Printf("netproxy: ALLOW CONNECT %s", targetAddr)

	// Bidirectional copy.
	go func() {
		_, _ = io.Copy(targetConn, clientConn)
		targetConn.Close()
	}()
	_, _ = io.Copy(clientConn, targetConn)
	clientConn.Close()
}

// handleHTTP handles plain HTTP forward proxy requests.
func (s *Server) handleHTTP(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Hostname()
	if host == "" {
		host = r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
	}

	if !s.isAllowed(host) {
		debuglog.Printf("netproxy: DENY HTTP %s %s (not in allowlist)", r.Method, r.URL)
		http.Error(w, "connection to "+host+" is not allowed by network policy", http.StatusForbidden)
		return
	}

	debuglog.Printf("netproxy: ALLOW HTTP %s %s", r.Method, r.URL)

	// Forward the request.
	transport := &http.Transport{}
	resp, err := transport.RoundTrip(r)
	if err != nil {
		http.Error(w, "proxy error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for key, values := range resp.Header {
		for _, v := range values {
			w.Header().Add(key, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// isAllowed checks if the host is in the allowlist.
// Always allows localhost/127.0.0.1/::1.
func (s *Server) isAllowed(host string) bool {
	lower := strings.ToLower(host)
	if lower == "localhost" || lower == "127.0.0.1" || lower == "::1" {
		return true
	}
	return s.allowedHosts[lower]
}
