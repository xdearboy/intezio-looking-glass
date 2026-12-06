package main

import (
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

type rateWindow struct {
	started time.Time
	count   int
}

type rateLimiter struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	clients   map[string]rateWindow
	nextSweep time.Time
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		limit:   limit,
		window:  window,
		clients: make(map[string]rateWindow),
	}
}

func (l *rateLimiter) allow(client string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if !now.Before(l.nextSweep) {
		for key, entry := range l.clients {
			if now.Sub(entry.started) >= l.window {
				delete(l.clients, key)
			}
		}
		l.nextSweep = now.Add(l.window)
	}

	entry := l.clients[client]
	if entry.started.IsZero() || now.Sub(entry.started) >= l.window {
		entry = rateWindow{started: now}
	}
	entry.count++
	l.clients[client] = entry
	return entry.count <= l.limit
}

type concurrencyLimiter struct {
	mu      sync.Mutex
	limit   int
	clients map[string]int
}

func newConcurrencyLimiter(limit int) *concurrencyLimiter {
	return &concurrencyLimiter{limit: limit, clients: make(map[string]int)}
}

func (l *concurrencyLimiter) acquire(client string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.clients[client] >= l.limit {
		return false
	}
	l.clients[client]++
	return true
}

func (l *concurrencyLimiter) release(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.clients[client] <= 1 {
		delete(l.clients, client)
		return
	}
	l.clients[client]--
}

func withExecuteLimits(rate *rateLimiter, concurrency *concurrencyLimiter, next http.HandlerFunc) http.HandlerFunc {
	limited := withConcurrencyLimit(concurrency, "too many concurrent requests", next)
	return func(w http.ResponseWriter, r *http.Request) {
		client := extractClientIP(r)
		if !rate.allow(client) {
			w.Header().Set("Retry-After", strconv.Itoa(int(rate.window.Seconds())))
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "request rate limit exceeded"})
			return
		}
		limited(w, r)
	}
}

func withConcurrencyLimit(concurrency *concurrencyLimiter, message string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		client := extractClientIP(r)
		if !concurrency.acquire(client) {
			w.Header().Set("Retry-After", "5")
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": message})
			return
		}
		defer concurrency.release(client)
		next(w, r)
	}
}

func envPositiveInt(name string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil || value < 1 {
		return fallback
	}
	return value
}
