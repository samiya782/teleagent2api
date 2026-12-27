package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectAppVersion(t *testing.T) {
	t.Setenv("TELEAGENT_APP_VERSION", "")
	t.Setenv("SUPER_AGENT_APP_VERSION", "")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "runtimes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "runtimes", ".version.json"), []byte(`{"superAgentCode":"v3.4.0-rc.1-release-v3-4-0-20261223181221"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "updater.json"), []byte(`{"lastVersion":"3.3.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := desktopAppVersion(root); got != "3.4.0-rc.1" {
		t.Fatalf("version=%q", got)
	}
	t.Setenv("TELEAGENT_APP_VERSION", "3.4.0")
	if got := desktopAppVersion(root); got != "3.4.0" {
		t.Fatalf("env version=%q", got)
	}
}

func TestLocalCatalogModels(t *testing.T) {
	root := t.TempDir()
	raw := `{"state":{"catalog":{"groups":[{"models":[{"modelID":"chat-pro","displayName":"智能","description":"d"},{"modelID":"chat-flash","displayName":"极速"}]}]}}}`
	if err := os.WriteFile(filepath.Join(root, "model-catalog.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	models, ok := localCatalogModels(root)
	if !ok || len(models) != 2 || models[0].Model != "chat-pro" {
		t.Fatalf("models=%+v ok=%v", models, ok)
	}
	if _, ok := localCatalogModels(filepath.Join(root, "missing")); ok {
		t.Fatal("missing catalog accepted")
	}
}
