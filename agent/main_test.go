package main

import (
	"net/http/httptest"
	"strings"
	"testing"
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
