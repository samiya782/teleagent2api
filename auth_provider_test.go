package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLoadDesktopFromUsesCurrentOwner(t *testing.T) {
	root := t.TempDir()
	writeDesktopIdentity(t, root, "3.2.0", "new")
	oldToken := testJWT(t, time.Now().Add(48*time.Hour).Unix())
	newToken := testJWT(t, time.Now().Add(24*time.Hour).Unix())
	writeFixtureOwner(t, root, "old", oldToken)
	writeFixtureOwner(t, root, "new", newToken)
	state, err := loadDesktopFrom([]string{root})
	if err != nil || state.State.Token == oldToken || state.TokenPath != filepath.Join(root, "users", "new", "app-auth", "token.json") {
		t.Fatalf("current owner was not selected: %v", err)
	}
	if state.State.AppVersion != "3.2.0" {
		t.Fatalf("desktop app version not applied: %q", state.State.AppVersion)
	}
}

func TestLoadDesktopFromPicksLatestValidToken(t *testing.T) {
	root := t.TempDir()
	writeDesktopIdentity(t, root, "3.2.0", "owner")
	older := testJWT(t, time.Now().Add(24*time.Hour).Unix())
	newer := testJWT(t, time.Now().Add(48*time.Hour).Unix())
	writeFixtureOwner(t, root, "older", older)
	writeFixtureOwner(t, root, "newer", newer)
	writeFixtureOwner(t, root, "expired", testJWT(t, time.Now().Add(-time.Hour).Unix()))
	state, err := loadDesktopFrom([]string{root})
	if err != nil || state.State.Token != newer {
		t.Fatalf("latest valid token not selected: %v", err)
	}
}

func TestDesktopTokenPathsRejectsOwnerTraversal(t *testing.T) {
	for _, owner := range []string{"", ".", "..", `..\other`, `other\owner`, "other/owner"} {
		if validOwnerDir(owner) {
			t.Fatalf("unsafe owner accepted: %q", owner)
		}
	}
	if !validOwnerDir("v1_public_123") {
		t.Fatal("valid owner rejected")
	}
}

func TestDesktopAppVersion(t *testing.T) {
	t.Setenv("TELEAGENT_APP_VERSION", "")
	t.Setenv("SUPER_AGENT_APP_VERSION", "")
	for input, want := range map[string]string{
		`{"lastVersion":"3.2.0"}`:        "3.2.0",
		`{"lastVersion":"3.2.0-rc.1"}`:   "3.2.0-rc.1",
		`{"lastVersion":"3.4.0-rc.1"}`:   "3.4.0-rc.1",
		`{"lastVersion":"../../secret"}`: appVersion,
		`not json`:                       appVersion,
	} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "updater.json"), []byte(input), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := desktopAppVersion(root); got != want {
			t.Errorf("version %q = %q, want %q", input, got, want)
		}
	}
}

func TestAuthProviderCachesAndInvalidatesDesktop(t *testing.T) {
	root := t.TempDir()
	writeDesktopIdentity(t, root, "3.2.0", "owner")
	oldToken := testJWT(t, time.Now().Add(48*time.Hour).Unix())
	path := writeLocalOwner(t, root, oldToken, 1)
	loads, webLoads := 0, 0
	p := &authProvider{
		loadDesktop: func() (desktopSource, error) {
			loads++
			return loadDesktopFrom([]string{root})
		},
		loadWeb: func() (authState, error) {
			webLoads++
			return authState{}, nil
		},
	}
	for i := 0; i < 3; i++ {
		state, err := p.get()
		if err != nil || state.Token != oldToken {
			t.Fatal(err)
		}
	}
	if loads != 1 || webLoads != 0 {
		t.Fatalf("cache did not reuse desktop: loads=%d web=%d", loads, webLoads)
	}
	newToken := testJWT(t, time.Now().Add(72*time.Hour).Unix())
	if err := persistRenewedToken(path, oldToken, newToken, time.Now(), time.Now().Add(time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	state, err := p.get()
	if err != nil || state.Token != newToken || loads != 2 || webLoads != 0 {
		t.Fatalf("rotation did not invalidate cache: loads=%d web=%d err=%v", loads, webLoads, err)
	}
}

func TestAuthProviderRetriesFailedFingerprint(t *testing.T) {
	root := t.TempDir()
	writeDesktopIdentity(t, root, "3.2.0", "owner")
	path := writeLocalOwner(t, root, testJWT(t, time.Now().Add(time.Hour).Unix()), 1)
	loads := 0
	p := &authProvider{loadDesktop: func() (desktopSource, error) {
		loads++
		return loadDesktopFrom([]string{root})
	}}
	if _, err := p.get(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := p.get(); err == nil || loads != 2 {
		t.Fatalf("removed credential remained cached: loads=%d err=%v", loads, err)
	}
}

func TestAuthProviderSerializesReload(t *testing.T) {
	root := t.TempDir()
	writeDesktopIdentity(t, root, "3.2.0", "owner")
	writeLocalOwner(t, root, testJWT(t, time.Now().Add(time.Hour).Unix()), 1)
	loads := 0
	p := &authProvider{loadDesktop: func() (desktopSource, error) {
		loads++
		return loadDesktopFrom([]string{root})
	}}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := p.get(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if loads != 1 {
		t.Fatalf("concurrent callers caused %d decryptions", loads)
	}
}

func TestReplaceFileOverwritesDestination(t *testing.T) {
	dir := t.TempDir()
	source, destination := filepath.Join(dir, "new"), filepath.Join(dir, "current")
	if err := os.WriteFile(source, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(source, destination); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(destination)
	if err != nil || string(got) != "new" {
		t.Fatalf("destination not replaced: %q %v", got, err)
	}
}

func writeDesktopIdentity(t *testing.T, root, version, owner string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "app-auth"), 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"updater.json":              `{"lastVersion":"` + version + `"}`,
		"current-owner.json":        `{"ownerDir":"` + owner + `"}`,
		"app-auth/device-meta.json": `{"installId":"install","deviceId":"device"}`,
	}
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAuthProviderRechecksAccountPeriodically(t *testing.T) {
	root := t.TempDir()
	writeDesktopIdentity(t, root, "3.2.0", "old")
	oldToken := testJWT(t, time.Now().Add(48*time.Hour).Unix())
	newToken := testJWT(t, time.Now().Add(24*time.Hour).Unix())
	writeFixtureOwner(t, root, "old", oldToken)
	writeFixtureOwner(t, root, "new", newToken)
	p := &authProvider{loadDesktop: func() (desktopSource, error) {
		return loadDesktopFrom([]string{root})
	}}
	if _, err := p.get(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "current-owner.json"), []byte(`{"ownerDir":"new"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p.lastFullCheck = time.Now().Add(-6 * time.Minute)
	state, err := p.get()
	if err != nil || state.Token != newToken {
		t.Fatalf("current-owner change not reloaded: %v", err)
	}
}

func BenchmarkAuthProviderCached(b *testing.B) {
	b.Setenv("TELEAGENT_AUTH_STATE_FILE", "")
	b.Setenv("TELEAGENT_SESSION_KEY", "")
	b.Setenv(webTokenFileEnv, "")
	p, err := newAuthProvider("", "")
	if err != nil {
		b.Skip("no local desktop login")
	}
	b.Logf("desktop cached=%t fingerprint bytes=%d", p.desktop != nil, len(p.fingerprint))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := p.get(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLoadDesktopState(b *testing.B) {
	if _, err := loadDesktopState(); err != nil {
		b.Skip("no local desktop login")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := loadDesktopState(); err != nil {
			b.Fatal(err)
		}
	}
}

func writeFixtureOwner(t *testing.T, root, owner, token string) {
	t.Helper()
	path := writeLocalOwner(t, root, token, 1)
	destination := filepath.Join(root, "users", owner)
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Dir(filepath.Dir(path)), destination); err != nil {
		t.Fatal(err)
	}
}
