package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHandleExecuteRejectsOversizedBody(t *testing.T) {
	body := `{"command":"ping","target":"127.0.0.1"}` + strings.Repeat(" ", 5000)
	req := httptest.NewRequest("POST", "/execute", strings.NewReader(body))
	res := httptest.NewRecorder()

	handleExecute(res, req)

	if res.Code != 413 {
		t.Fatalf("status = %d, want 413", res.Code)
	}
}

func TestValidateTarget(t *testing.T) {
	tests := []struct {
		name   string
		target string
		valid  bool
	}{
		{name: "IPv4", target: "192.0.2.10", valid: true},
		{name: "domain", target: "looking-glass.example", valid: true},
		{name: "shell separator", target: "example.com;id"},
		{name: "command substitution", target: "$(whoami).example.com"},
		{name: "spaces", target: "example.com ping"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := validateTarget(tt.target); got != tt.valid {
				t.Errorf("validateTarget(%q) = %t, want %t", tt.target, got, tt.valid)
			}
		})
	}
}

func TestHandleTestfileRejectsWhenConcurrencyLimitIsFull(t *testing.T) {
	previousSlots := testfileSlots
	testfileSlots = make(chan struct{}, 1)
	testfileSlots <- struct{}{}
	t.Cleanup(func() { testfileSlots = previousSlots })

	req := httptest.NewRequest("GET", "/testfile?size=100", nil)
	res := httptest.NewRecorder()

	handleTestfile(res, req)

	if res.Code != 429 {
		t.Fatalf("status = %d, want 429", res.Code)
	}
	if got := res.Header().Get("Retry-After"); got != "5" {
		t.Fatalf("Retry-After = %q, want %q", got, "5")
	}
	if got := res.Header().Get("Content-Length"); got == "104857600" {
		t.Fatal("rate-limited response must not advertise the testfile length")
	}
}

func TestHandleTestfileHeadReturnsHeadersWithoutStreaming(t *testing.T) {
	previousSlots := testfileSlots
	testfileSlots = make(chan struct{}, 1)
	t.Cleanup(func() { testfileSlots = previousSlots })

	req := httptest.NewRequest("HEAD", "/testfile?size=100", nil)
	res := httptest.NewRecorder()

	handleTestfile(res, req)

	if res.Code != 200 {
		t.Fatalf("status = %d, want 200", res.Code)
	}
	if got := res.Header().Get("Content-Length"); got != "104857600" {
		t.Fatalf("Content-Length = %q, want %q", got, "104857600")
	}
	if res.Body.Len() != 0 {
		t.Fatalf("HEAD response body has %d bytes, want 0", res.Body.Len())
	}
	if len(testfileSlots) != 0 {
		t.Fatal("HEAD request should not acquire a download slot")
	}
}

func TestHandleTestfileReleasesSlotAfterStalledWrite(t *testing.T) {
	previousTimeout := testfileWriteTimeout
	testfileWriteTimeout = 50 * time.Millisecond
	t.Cleanup(func() { testfileWriteTimeout = previousTimeout })

	previousSlots := testfileSlots
	testfileSlots = make(chan struct{}, 1)
	t.Cleanup(func() { testfileSlots = previousSlots })

	server := httptest.NewServer(http.HandlerFunc(handleTestfile))
	defer server.Close()

	resp, err := server.Client().Get(server.URL + "/testfile?size=100")
	if err != nil {
		t.Fatalf("GET /testfile: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	deadline := time.Now().Add(2 * time.Second)
	for len(testfileSlots) != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(testfileSlots) != 0 {
		t.Fatal("stalled download did not release its concurrency slot")
	}
}
