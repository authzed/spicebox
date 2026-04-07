package netproxy

import (
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func TestProxyAllowsConfiguredHost(t *testing.T) {
	srv, err := Start([]string{"example.com"}, nil)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Stop()

	proxyURL, _ := url.Parse(srv.URL())
	client := &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
		},
	}

	resp, err := client.Get("http://example.com/")
	if err != nil {
		t.Fatalf("GET through proxy: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
}

func TestProxyDeniesUnknownHost(t *testing.T) {
	srv, err := Start([]string{"example.com"}, nil)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Stop()

	proxyURL, _ := url.Parse(srv.URL())
	client := &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
		},
	}

	resp, err := client.Get("http://httpbin.org/get")
	if err != nil {
		t.Fatalf("GET through proxy: %v", err)
	}
	defer resp.Body.Close()
	io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden, got %d", resp.StatusCode)
	}
}

func TestProxyCONNECTAllowed(t *testing.T) {
	srv, err := Start([]string{"example.com"}, nil)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Stop()

	proxyURL, _ := url.Parse(srv.URL())
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:           http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	resp, err := client.Get("https://example.com/")
	if err != nil {
		t.Fatalf("CONNECT through proxy: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
}

func TestProxyCONNECTDenied(t *testing.T) {
	srv, err := Start([]string{"example.com"}, nil)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Stop()

	proxyURL, _ := url.Parse(srv.URL())
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:           http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}

	_, err = client.Get("https://httpbin.org/get")
	if err == nil {
		t.Error("expected error for denied CONNECT, got nil")
	}
}

func TestProxyAlwaysAllowsLocalhost(t *testing.T) {
	srv, err := Start(nil, nil)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Stop()

	if !srv.isAllowed("localhost") {
		t.Error("localhost should always be allowed")
	}
	if !srv.isAllowed("127.0.0.1") {
		t.Error("127.0.0.1 should always be allowed")
	}
	if !srv.isAllowed("::1") {
		t.Error("::1 should always be allowed")
	}
}

func TestProxyURL(t *testing.T) {
	srv, err := Start(nil, nil)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Stop()

	expected := fmt.Sprintf("http://127.0.0.1:%d", srv.Port)
	if srv.URL() != expected {
		t.Errorf("URL() = %s, want %s", srv.URL(), expected)
	}
}
