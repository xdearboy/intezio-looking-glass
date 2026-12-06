package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestHandleExecutePreservesAgentRateLimit(t *testing.T) {
	previousNodes := nodes
	previousClient := httpClient
	nodes = []NodeConfig{{ID: "de", URL: "http://agent.invalid", Secret: "test-secret"}}
	httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if got := req.Header.Get("Authorization"); got != "Bearer test-secret" {
			t.Errorf("Authorization = %q, want bearer token", got)
		}
		return &http.Response{
			StatusCode: http.StatusTooManyRequests,
			Status:     "429 Too Many Requests",
			Header:     http.Header{"Retry-After": []string{"5"}},
			Body:       io.NopCloser(strings.NewReader(`{"error":"too many concurrent requests"}`)),
			Request:    req,
		}, nil
	})}
	t.Cleanup(func() {
		nodes = previousNodes
		httpClient = previousClient
	})

	req := httptest.NewRequest("POST", "/api/execute", strings.NewReader(`{"command":"ping","target":"127.0.0.1","node":"de"}`))
	res := httptest.NewRecorder()
	handleExecute(res, req)

	if res.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", res.Code)
	}
	if got := res.Header().Get("Retry-After"); got != "5" {
		t.Fatalf("Retry-After = %q, want %q", got, "5")
	}
}

func TestHandleExecuteRejectsOversizedBody(t *testing.T) {
	previousNodes := nodes
	nodes = []NodeConfig{{ID: "de", URL: "http://agent.invalid", Secret: "test-secret"}}
	t.Cleanup(func() { nodes = previousNodes })

	body := `{"command":"ping","target":"127.0.0.1","node":"de"}` + strings.Repeat(" ", 5000)
	req := httptest.NewRequest("POST", "/api/execute", strings.NewReader(body))
	res := httptest.NewRecorder()
	handleExecute(res, req)

	if res.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", res.Code)
	}
}

func TestHandleTestfileConcurrencyLimitReturnsRetryAfter(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/testfile?size=100&node=de", nil)
	limiter := newConcurrencyLimiter(1)
	if !limiter.acquire(extractClientIP(req)) {
		t.Fatal("failed to occupy test client slot")
	}
	called := false
	handler := withConcurrencyLimit(limiter, "too many concurrent downloads", func(http.ResponseWriter, *http.Request) {
		called = true
	})
	res := httptest.NewRecorder()

	handler(res, req)

	if res.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", res.Code)
	}
	if got := res.Header().Get("Retry-After"); got != "5" {
		t.Fatalf("Retry-After = %q, want %q", got, "5")
	}
	if called {
		t.Fatal("rate-limited request reached downstream handler")
	}
}

func TestHandleTestfileForwardsHead(t *testing.T) {
	previousNodes := nodes
	previousClient := httpClient
	nodes = []NodeConfig{{ID: "de", URL: "http://agent.invalid", Secret: "test-secret"}}
	httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodHead {
			t.Errorf("agent request method = %q, want HEAD", req.Method)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Length": []string{"104857600"}},
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    req,
		}, nil
	})}
	t.Cleanup(func() {
		nodes = previousNodes
		httpClient = previousClient
	})

	req := httptest.NewRequest(http.MethodHead, "/api/testfile?size=100&node=de", nil)
	res := httptest.NewRecorder()
	handleTestfile(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Code)
	}
	if res.Body.Len() != 0 {
		t.Fatalf("HEAD response body has %d bytes, want 0", res.Body.Len())
	}
}

func TestExtractClientIPUsesTrustedForwardedChain(t *testing.T) {
	previousTrust := trustForwardedFor
	trustForwardedFor = true
	t.Cleanup(func() { trustForwardedFor = previousTrust })

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Forwarded-For", "198.51.100.77, 203.0.113.8")
	req.Header.Set("X-Real-IP", "10.0.0.4")

	if got := extractClientIP(req); got != "203.0.113.8" {
		t.Fatalf("client IP = %q, want trusted rightmost address", got)
	}
}

func TestExtractClientIPIgnoresUntrustedForwardedChain(t *testing.T) {
	previousTrust := trustForwardedFor
	trustForwardedFor = false
	t.Cleanup(func() { trustForwardedFor = previousTrust })

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Forwarded-For", "198.51.100.77")
	req.Header.Set("X-Real-IP", "203.0.113.8")

	if got := extractClientIP(req); got != "203.0.113.8" {
		t.Fatalf("client IP = %q, want X-Real-IP when forwarding is untrusted", got)
	}
}
