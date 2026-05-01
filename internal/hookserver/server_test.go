package hookserver

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestStartOnPort_RandomPort(t *testing.T) {
	srv, err := StartOnPort(nil, t.TempDir(), nil, 0)
	if err != nil {
		t.Fatalf("StartOnPort(0): %v", err)
	}
	defer func() { _ = srv.Stop(context.Background()) }()

	if srv.Port == 0 {
		t.Error("Port should be non-zero when using random port")
	}
}

func TestStartOnPort_SpecificPort(t *testing.T) {
	// Find a free port first.
	port := freePort(t)

	srv, err := StartOnPort(nil, t.TempDir(), nil, port)
	if err != nil {
		t.Fatalf("StartOnPort(%d): %v", port, err)
	}
	defer func() { _ = srv.Stop(context.Background()) }()

	if srv.Port != port {
		t.Errorf("Port = %d, want %d", srv.Port, port)
	}
}

func TestStartOnPort_ServesHTTP(t *testing.T) {
	srv, err := StartOnPort(nil, t.TempDir(), nil, 0)
	if err != nil {
		t.Fatalf("StartOnPort: %v", err)
	}
	defer func() { _ = srv.Stop(context.Background()) }()

	// The /check endpoint should respond (will return 405 for GET, but that
	// proves the server is listening).
	url := fmt.Sprintf("http://localhost:%d/check", srv.Port)
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET /check status = %d, want %d", resp.StatusCode, http.StatusMethodNotAllowed)
	}
}

func TestStartOnPort_PortInUse(t *testing.T) {
	// Occupy a port.
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port

	_, err = StartOnPort(nil, t.TempDir(), nil, port)
	if err == nil {
		t.Fatal("expected error when port is in use, got nil")
	}
}

func TestStart_BackwardCompatible(t *testing.T) {
	srv, err := Start(nil, t.TempDir(), nil)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Stop(context.Background()) }()

	if srv.Port == 0 {
		t.Error("Port should be non-zero")
	}
}

func TestStop_GracefulShutdown(t *testing.T) {
	srv, err := StartOnPort(nil, t.TempDir(), nil, 0)
	if err != nil {
		t.Fatalf("StartOnPort: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := srv.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// After stop, connections should be refused.
	url := fmt.Sprintf("http://localhost:%d/check", srv.Port)
	_, err = http.Get(url)
	if err == nil {
		t.Error("expected error after server stop, got nil")
	}
}

func TestServer_GrantRoutes(t *testing.T) {
	srv, err := StartOnPort(nil, "/tmp", nil, 0, WithGrant("test-token", make([]byte, 32), nil, nil, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop(context.Background())

	resp, err := http.Post(
		fmt.Sprintf("http://127.0.0.1:%d/grant/prepare", srv.Port),
		"application/json",
		bytes.NewBufferString(`{"token":"wrong","prompt":"test"}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", resp.StatusCode)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("find free port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}
