package main

import (
	"os"
	"strings"
)

func setProxyEnvFromServer(proxyEnable bool, proxyServer string) {
	if !proxyEnable || strings.TrimSpace(proxyServer) == "" {
		return
	}
	httpProxy, httpsProxy := parseWindowsProxyServer(proxyServer)
	if os.Getenv("HTTP_PROXY") == "" && os.Getenv("http_proxy") == "" && httpProxy != "" {
		_ = os.Setenv("HTTP_PROXY", httpProxy)
	}
	if os.Getenv("HTTPS_PROXY") == "" && os.Getenv("https_proxy") == "" && httpsProxy != "" {
		_ = os.Setenv("HTTPS_PROXY", httpsProxy)
	}
	if os.Getenv("NO_PROXY") == "" && os.Getenv("no_proxy") == "" {
		_ = os.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	}
}

func parseWindowsProxyServer(server string) (httpProxy, httpsProxy string) {
	server = strings.TrimSpace(server)
	if server == "" {
		return "", ""
	}
	if strings.Contains(server, "=") {
		for _, part := range strings.Split(server, ";") {
			key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
			if !ok || value == "" {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "http":
				httpProxy = proxyURL(value)
			case "https":
				httpsProxy = proxyURL(value)
			}
		}
		if httpsProxy == "" {
			httpsProxy = httpProxy
		}
		return httpProxy, httpsProxy
	}
	proxy := proxyURL(server)
	return proxy, proxy
}

func proxyURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if strings.Contains(value, "://") {
		return value
	}
	return "http://" + value
}
