package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func withTestUpstream(t *testing.T, handler http.Handler, cfg upstreamGuardConfig) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	oldClient, oldGuard := upstreamClient, upstreamGuardInstance
	upstreamClient = server.Client()
	upstreamGuardInstance = newUpstreamGuard(cfg)
	t.Cleanup(func() {
		server.Close()
		upstreamClient = oldClient
		upstreamGuardInstance = oldGuard
	})
	return server
}

func testGuardConfig() upstreamGuardConfig {
	return upstreamGuardConfig{
		maxConcurrency: 4, rpm: 0, burst: 1, maxRetries: 2,
		retryBase: time.Millisecond, retryMax: 5 * time.Millisecond,
		retryAfterMax: 50 * time.Millisecond, circuitThreshold: 0,
	}
}

func TestUpstreamGuardRetries429(t *testing.T) {
	var attempts atomic.Int32
	server := withTestUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("slow down"))
			return
		}
		_, _ = w.Write([]byte("ok"))
	}), testGuardConfig())
	resp, err := doUpstream(context.Background(), authState{Token: "a.b.c"}, func(authState) (*http.Request, error) {
		return http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("resp=%d body=%q err=%v", resp.StatusCode, body, err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts=%d", attempts.Load())
	}
}

func TestUpstreamGuardDoesNotRetryBanned401(t *testing.T) {
	var attempts, reloads atomic.Int32
	server := withTestUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":40109,"message":"current user is banned"}`))
	}), testGuardConfig())
	resp, err := doUpstream(context.Background(), authState{Token: "old"}, func(authState) (*http.Request, error) {
		return http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	}, func() (authState, error) {
		reloads.Add(1)
		return authState{Token: "new"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), "40109") {
		t.Fatalf("resp=%d body=%q", resp.StatusCode, body)
	}
	if attempts.Load() != 1 || reloads.Load() != 0 {
		t.Fatalf("attempts=%d reloads=%d", attempts.Load(), reloads.Load())
	}
}

func TestUpstreamGuardReloadsTokenOn401(t *testing.T) {
	var attempts atomic.Int32
	server := withTestUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		if r.Header.Get("X-Token") == "old" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":40101,"message":"token expired"}`))
			return
		}
		_, _ = w.Write([]byte("ok"))
	}), testGuardConfig())
	resp, err := doUpstream(context.Background(), authState{Token: "old"}, func(state authState) (*http.Request, error) {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
		if err == nil {
			req.Header.Set("X-Token", state.Token)
		}
		return req, err
	}, func() (authState, error) {
		return authState{Token: "new"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "ok" || attempts.Load() != 2 {
		t.Fatalf("resp=%d body=%q attempts=%d", resp.StatusCode, body, attempts.Load())
	}
}

func TestUpstreamGuardLimitsConcurrency(t *testing.T) {
	var active, peak atomic.Int32
	server := withTestUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := active.Add(1)
		for {
			old := peak.Load()
			if now <= old || peak.CompareAndSwap(old, now) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		active.Add(-1)
		_, _ = w.Write([]byte("ok"))
	}), upstreamGuardConfig{maxConcurrency: 2, maxRetries: 0})
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := doUpstream(context.Background(), authState{}, func(authState) (*http.Request, error) {
				return http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
			}, nil)
			if err != nil {
				t.Errorf("request failed: %v", err)
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}()
	}
	wg.Wait()
	if peak.Load() > 2 {
		t.Fatalf("peak concurrency=%d, want <=2", peak.Load())
	}
}
