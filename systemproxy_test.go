package main

import "testing"

func TestParseWindowsProxyServer(t *testing.T) {
	for input, want := range map[string][2]string{
		"127.0.0.1:7890": {"http://127.0.0.1:7890", "http://127.0.0.1:7890"},
		"http=127.0.0.1:7890;https=127.0.0.1:7891": {"http://127.0.0.1:7890", "http://127.0.0.1:7891"},
		"https=127.0.0.1:7891":                     {"", "http://127.0.0.1:7891"},
	} {
		httpProxy, httpsProxy := parseWindowsProxyServer(input)
		if httpProxy != want[0] || httpsProxy != want[1] {
			t.Errorf("%q = %q,%q want %q,%q", input, httpProxy, httpsProxy, want[0], want[1])
		}
	}
}
