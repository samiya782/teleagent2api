package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var exactAppVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z][0-9A-Za-z.-]*)?(?:\+[0-9A-Za-z][0-9A-Za-z.-]*)?$`)

func detectAppVersion(root string) string {
	for _, key := range []string{"TELEAGENT_APP_VERSION", "SUPER_AGENT_APP_VERSION"} {
		if version, ok := normalizeAppVersion(os.Getenv(key)); ok {
			return version
		}
	}
	if root == "" {
		for _, key := range []string{"TELEAGENT_DATA_DIR", "SUPER_AGENT_APP_DATA_DIR"} {
			if value := strings.TrimSpace(os.Getenv(key)); value != "" {
				root = value
				break
			}
		}
	}
	if root != "" {
		if version := runtimeAppVersion(root); version != "" {
			return version
		}
		if version := jsonAppVersion(filepath.Join(root, "instance-marker.json"), "version"); version != "" {
			return version
		}
		if version := jsonAppVersion(filepath.Join(root, "updater.json"), "lastVersion"); version != "" {
			return version
		}
	}
	if version, ok := normalizeAppVersion(appVersion); ok {
		return version
	}
	return appVersion
}

func runtimeAppVersion(root string) string {
	raw, err := os.ReadFile(filepath.Join(root, "runtimes", ".version.json"))
	if err != nil {
		return ""
	}
	var info struct {
		SuperAgentCode string `json:"superAgentCode"`
	}
	if json.Unmarshal(raw, &info) != nil || strings.TrimSpace(info.SuperAgentCode) == "" {
		return ""
	}
	value := officialVersionPrefix(info.SuperAgentCode)
	if version, ok := normalizeAppVersion(value); ok {
		return version
	}
	return ""
}

func jsonAppVersion(path, key string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var object map[string]any
	if json.Unmarshal(raw, &object) != nil {
		return ""
	}
	value, _ := object[key].(string)
	if version, ok := normalizeAppVersion(value); ok {
		return version
	}
	return ""
}

func officialVersionPrefix(raw string) string {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "-release-"); i > 0 {
		return raw[:i]
	}
	return raw
}

func normalizeAppVersion(raw string) (string, bool) {
	value := strings.TrimSpace(raw)
	value = strings.TrimPrefix(strings.TrimPrefix(value, "v"), "V")
	if value == "" || strings.ContainsAny(value, `/\`) || strings.ContainsAny(value, " \t\r\n") {
		return "", false
	}
	if !exactAppVersionPattern.MatchString(value) {
		return "", false
	}
	return value, true
}
