package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

type NodeConfig struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

var nodes []NodeConfig
var trustForwardedFor bool

var httpClient = &http.Client{
	Timeout: 3600 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 100,
		IdleConnTimeout:     90 * time.Second,
		DisableCompression:  true,
		DisableKeepAlives:   false,
	},
}

func main() {
	trustForwardedFor = strings.EqualFold(os.Getenv("TRUST_X_FORWARDED_FOR"), "true")

	raw := os.Getenv("NODES_CONFIG")
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &nodes); err != nil {
			log.Fatalf("NODES_CONFIG parse error: %v", err)
		}
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	execRate := newRateLimiter(envPositiveInt("EXECUTE_RATE_PER_MIN", 20), time.Minute)
	execConcurrency := newConcurrencyLimiter(envPositiveInt("EXECUTE_CONCURRENCY_PER_IP", 3))
	testfileConcurrency := newConcurrencyLimiter(envPositiveInt("TESTFILE_CONCURRENCY_PER_IP", 2))

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/execute", withLogging(withExecuteLimits(execRate, execConcurrency, handleExecute)))
	mux.HandleFunc("GET /api/client-ip", withLogging(handleClientIP))
	mux.HandleFunc("POST /api/set-locale", withLogging(handleSetLocale))
	mux.HandleFunc("GET /api/testfile", withLogging(withConcurrencyLimit(testfileConcurrency, "too many concurrent downloads", handleTestfile)))
	mux.HandleFunc("GET /api/health", withLogging(handleHealth))

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      3600 * time.Second,
		IdleTimeout:       120 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	log.Printf("proxy listening on :%s", port)
	if err := server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

func handleExecute(w http.ResponseWriter, r *http.Request) {
	if len(nodes) == 0 {
		writeJSON(w, 500, map[string]string{"error": "nodes not configured"})
		return
	}

	var body struct {
		Command string `json:"command"`
		Target  string `json:"target"`
		Node    string `json:"node"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
			return
		}
		writeJSON(w, 400, map[string]string{"error": "invalid request"})
		return
	}
	if err := json.NewDecoder(r.Body).Decode(&struct{}{}); err != io.EOF {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "request body too large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}

	node := findNode(body.Node)
	if node == nil {
		writeJSON(w, 400, map[string]string{"error": "unknown node"})
		return
	}

	payload := mustJSON(map[string]string{
		"command": body.Command,
		"target":  body.Target,
	})

	req, err := http.NewRequestWithContext(r.Context(), "POST",
		node.URL+"/execute",
		strings.NewReader(payload),
	)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "internal error"})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+node.Secret)

	resp, err := httpClient.Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": "agent unreachable"})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		var errBody map[string]string
		json.NewDecoder(resp.Body).Decode(&errBody)
		msg := errBody["error"]
		if msg == "" {
			msg = resp.Status
		}
		status := http.StatusBadGateway
		if resp.StatusCode == http.StatusTooManyRequests {
			status = http.StatusTooManyRequests
			if retryAfter := resp.Header.Get("Retry-After"); retryAfter != "" {
				w.Header().Set("Retry-After", retryAfter)
			}
		}
		writeJSON(w, status, map[string]string{"error": "agent error: " + msg})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)

	streamSSE(w, resp.Body)
}

func streamSSE(w http.ResponseWriter, body io.Reader) {
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 4096)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

func handleClientIP(w http.ResponseWriter, r *http.Request) {
	ip := extractClientIP(r)
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, 200, map[string]string{"ip": ip})
}

func extractClientIP(r *http.Request) string {
	if trustForwardedFor {
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			parts := strings.Split(fwd, ",")
			if ip := parseForwardedIP(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	if ip := parseForwardedIP(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

func parseForwardedIP(value string) string {
	value = strings.TrimSpace(value)
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	if ip := net.ParseIP(strings.Trim(value, "[]")); ip != nil {
		return ip.String()
	}
	return ""
}

var validLocales = map[string]bool{
	"ru": true, "en": true, "ar": true, "kk": true, "uk": true,
	"de": true, "fr": true, "zh": true, "es": true, "pl": true,
}

func handleSetLocale(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Locale string `json:"locale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !validLocales[body.Locale] {
		writeJSON(w, 400, map[string]string{"error": "invalid locale"})
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "locale",
		Value:    body.Locale,
		Path:     "/",
		MaxAge:   31536000,
		SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, 200, map[string]bool{"ok": true})
}

var validSizes = map[string]bool{"100": true, "1000": true, "10000": true}

func handleTestfile(w http.ResponseWriter, r *http.Request) {
	size := r.URL.Query().Get("size")
	nodeID := r.URL.Query().Get("node")

	if !validSizes[size] {
		writeJSON(w, 400, map[string]string{"error": "invalid size"})
		return
	}

	if len(nodes) == 0 {
		writeJSON(w, 500, map[string]string{"error": "nodes not configured"})
		return
	}
	node := findNode(nodeID)
	if node == nil {
		writeJSON(w, 400, map[string]string{"error": "unknown node"})
		return
	}

	agentURL := fmt.Sprintf("%s/testfile?size=%s", node.URL, size)
	req, err := http.NewRequestWithContext(r.Context(), r.Method, agentURL, nil)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "internal error"})
		return
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": "agent unreachable"})
		return
	}
	defer resp.Body.Close()

	for _, h := range []string{"Content-Type", "Content-Length", "Content-Disposition"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func findNode(id string) *NodeConfig {
	if len(nodes) == 0 {
		return nil
	}
	for i := range nodes {
		if nodes[i].ID == id {
			return &nodes[i]
		}
	}
	if id == "" {
		return &nodes[0]
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func withLogging(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &responseWriter{ResponseWriter: w, status: 200}
		next(rw, r)
		log.Printf("%s %s %d %dms",
			r.Method, r.URL.Path, rw.status,
			time.Since(start).Milliseconds())
	}
}

type responseWriter struct {
	http.ResponseWriter
	status int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.status = code
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Flush() {
	if flusher, ok := rw.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}
