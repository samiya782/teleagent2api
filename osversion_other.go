//go:build !windows

package main

import (
	"os"
	"strings"
)

func hostOSVersion() string {
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		return strings.TrimSpace(string(b))
	}
	return ""
}
