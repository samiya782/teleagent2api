package main

import (
	"bytes"
	"context"
	"io"
	mrand "math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type upstreamGuardConfig struct {
	maxConcurrency   int
	rpm              int
	burst            int
	minInterval      time.Duration
	maxRetries       int
	retryBase        time.Duration
	retryMax         time.Duration
	retryAfterMax    time.Duration
	circuitThreshold int
	circuitCooldown  time.Duration
}

func defaultUpstreamGuardConfig() upstreamGuardConfig {
	return upstreamGuardConfig{
		maxConcurrency:   envInt("TELEAGENT_MAX_CONCURRENCY", 24),
		rpm:              envInt("TELEAGENT_RPM", 180),
		burst:            envInt("TELEAGENT_RPM_BURST", 60),
		minInterval:      envMillis("TELEAGENT_MIN_INTERVAL_MS", 0),
		maxRetries:       envInt("TELEAGENT_RETRY_MAX", 2),
		retryBase:        envMillis("TELEAGENT_RETRY_BASE_MS", 400),
		retryMax:         envMillis("TELEAGENT_RETRY_MAX_MS", 8000),
		retryAfterMax:    envMillis("TELEAGENT_RETRY_AFTER_MAX_MS", 60000),
		circuitThreshold: envInt("TELEAGENT_CIRCUIT_THRESHOLD", 5),
		circuitCooldown:  envMillis("TELEAGENT_CIRCUIT_COOLDOWN_MS", 3000),
	}
}

func envInt(name string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return fallback
	}
	return value
}

func envMillis(name string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return fallback
	}
	return time.Duration(value) * time.Millisecond
}

type upstreamGuard struct {
	cfg upstreamGuardConfig
	sem chan struct{}

	mu                  sync.Mutex
	tokens              float64
	lastRefill          time.Time
	lastRequest         time.Time
	consecutiveFailures int
	circuitUntil        time.Time
	now                 func() time.Time
	sleep               func(context.Context, time.Duration) error
}

func newUpstreamGuard(cfg upstreamGuardConfig) *upstreamGuard {
	if cfg.burst <= 0 {
		cfg.burst = 1
	}
	if cfg.rpm > 0 && cfg.burst < 1 {
		cfg.burst = 1
	}
	g := &upstreamGuard{
		cfg:        cfg,
		tokens:     float64(cfg.burst),
		lastRefill: time.Now(),
		now:        time.Now,
		sleep:      sleepContext,
	}
	if cfg.maxConcurrency > 0 {
		g.sem = make(chan struct{}, cfg.maxConcurrency)
	}
	return g
}

var upstreamGuardInstance = newUpstreamGuard(defaultUpstreamGuardConfig())

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (g *upstreamGuard) waitCircuit(ctx context.Context) error {
	for {
		g.mu.Lock()
		now := g.now()
		until := g.circuitUntil
		g.mu.Unlock()
		if !until.After(now) {
			return nil
		}
		if err := g.sleep(ctx, until.Sub(now)); err != nil {
			return err
		}
	}
}

func (g *upstreamGuard) waitRate(ctx context.Context) error {
	if g.cfg.rpm <= 0 && g.cfg.minInterval <= 0 {
		return nil
	}
	for {
		g.mu.Lock()
		now := g.now()
		if g.cfg.rpm > 0 {
			if !g.lastRefill.IsZero() {
				elapsed := now.Sub(g.lastRefill).Seconds()
				if elapsed > 0 {
					g.tokens += elapsed * float64(g.cfg.rpm) / 60
					if g.tokens > float64(g.cfg.burst) {
						g.tokens = float64(g.cfg.burst)
					}
					g.lastRefill = now
				}
			} else {
				g.lastRefill = now
			}
			if g.tokens < 1 {
				needed := (1 - g.tokens) * 60 / float64(g.cfg.rpm)
				wait := time.Duration(needed * float64(time.Second))
				if wait < 10*time.Millisecond {
					wait = 10 * time.Millisecond
				}
				g.mu.Unlock()
				if err := g.sleep(ctx, wait); err != nil {
					return err
				}
				continue
			}
		}
		if g.cfg.minInterval > 0 && !g.lastRequest.IsZero() {
			elapsed := now.Sub(g.lastRequest)
			if elapsed < g.cfg.minInterval {
				wait := g.cfg.minInterval - elapsed
				g.mu.Unlock()
				if err := g.sleep(ctx, wait); err != nil {
					return err
				}
				continue
			}
		}
		if g.cfg.rpm > 0 {
			g.tokens--
		}
		g.lastRequest = now
		g.mu.Unlock()
		return nil
	}
}

func (g *upstreamGuard) acquire(ctx context.Context) (func(), error) {
	if g.sem == nil {
		return func() {}, nil
	}
	select {
	case g.sem <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-g.sem }) }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (g *upstreamGuard) noteSuccess() {
	g.mu.Lock()
	g.consecutiveFailures = 0
	g.mu.Unlock()
}

func (g *upstreamGuard) noteFailure(status int, retryAfter time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.consecutiveFailures++
	now := g.now()
	if status == http.StatusTooManyRequests {
		cooldown := retryAfter
		if cooldown < 500*time.Millisecond {
			cooldown = 500 * time.Millisecond
		}
		if cooldown > 5*time.Second {
			cooldown = 5 * time.Second
		}
		until := now.Add(cooldown)
		if until.After(g.circuitUntil) {
			g.circuitUntil = until
		}
	}
	if g.cfg.circuitThreshold > 0 && g.consecutiveFailures >= g.cfg.circuitThreshold {
		until := now.Add(g.cfg.circuitCooldown)
		if until.After(g.circuitUntil) {
			g.circuitUntil = until
		}
		g.consecutiveFailures = 0
	}
}

func (g *upstreamGuard) retryDelay(attempt int, retryAfter time.Duration) time.Duration {
	base := g.cfg.retryBase
	if base <= 0 {
		base = 100 * time.Millisecond
	}
	maxDelay := g.cfg.retryMax
	if maxDelay <= 0 {
		maxDelay = base
	}
	delay := base
	for i := 0; i < attempt && delay < maxDelay; i++ {
		delay *= 2
	}
	if delay > maxDelay {
		delay = maxDelay
	}
	if jitter := time.Duration(mrand.Int64N(int64(delay/4) + 1)); jitter > 0 {
		delay += jitter
	}
	if retryAfter > delay {
		capDelay := g.cfg.retryAfterMax
		if capDelay <= 0 || retryAfter <= capDelay {
			delay = retryAfter
		} else {
			delay = capDelay
		}
	}
	return delay
}

func shouldRetryUpstreamStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return true
	default:
		return status >= 500 && status <= 599
	}
}

func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds < 0 {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(value); err == nil && when.After(now) {
		return when.Sub(now)
	}
	return 0
}

func bodyLooksBanned(body []byte) bool {
	lower := bytes.ToLower(body)
	return bytes.Contains(lower, []byte("banned")) || bytes.Contains(body, []byte("40109"))
}

func responseWithBody(resp *http.Response, body []byte) *http.Response {
	clone := *resp
	clone.Body = io.NopCloser(bytes.NewReader(body))
	clone.ContentLength = int64(len(body))
	return &clone
}

type releaseReadCloser struct {
	io.ReadCloser
	once    sync.Once
	release func()
}

func (r *releaseReadCloser) Close() error {
	err := r.ReadCloser.Close()
	r.once.Do(r.release)
	return err
}

func doUpstream(ctx context.Context, initial authState, build func(authState) (*http.Request, error), reload func() (authState, error)) (*http.Response, error) {
	g := upstreamGuardInstance
	state := initial
	attempt := 0
	reloaded := false
	for {
		if err := g.waitCircuit(ctx); err != nil {
			return nil, err
		}
		if err := g.waitRate(ctx); err != nil {
			return nil, err
		}
		release, err := g.acquire(ctx)
		if err != nil {
			return nil, err
		}
		req, err := build(state)
		if err != nil {
			release()
			return nil, err
		}
		resp, err := upstreamClient.Do(req)
		if err != nil {
			release()
			if ctx.Err() != nil {
				return nil, err
			}
			g.noteFailure(0, 0)
			if attempt >= g.cfg.maxRetries {
				return nil, err
			}
			if err := g.sleep(ctx, g.retryDelay(attempt, 0)); err != nil {
				return nil, err
			}
			attempt++
			continue
		}
		if resp.StatusCode == http.StatusUnauthorized && reload != nil && !reloaded {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			release()
			if readErr != nil {
				return nil, readErr
			}
			if bodyLooksBanned(body) {
				return responseWithBody(resp, body), nil
			}
			refreshed, loadErr := reload()
			if loadErr == nil && refreshed != state {
				state = refreshed
				reloaded = true
				continue
			}
			return responseWithBody(resp, body), nil
		}
		if shouldRetryUpstreamStatus(resp.StatusCode) {
			retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), g.now())
			if attempt < g.cfg.maxRetries {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
				_ = resp.Body.Close()
				release()
				g.noteFailure(resp.StatusCode, retryAfter)
				if err := g.sleep(ctx, g.retryDelay(attempt, retryAfter)); err != nil {
					return nil, err
				}
				attempt++
				continue
			}
			g.noteFailure(resp.StatusCode, retryAfter)
			resp.Body = &releaseReadCloser{ReadCloser: resp.Body, release: release}
			return resp, nil
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			g.noteSuccess()
		}
		resp.Body = &releaseReadCloser{ReadCloser: resp.Body, release: release}
		return resp, nil
	}
}
