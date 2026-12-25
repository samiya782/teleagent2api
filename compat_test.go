package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestOfficialRequestShape(t *testing.T) {
	req := chatRequest{
		Model: "chat-pro",
		Messages: []message{
			{Role: "system", Content: json.RawMessage(`"sys"`)},
			{Role: "user", Content: json.RawMessage(`"hi"`)},
		},
		Tools: json.RawMessage(`[{"type":"function","function":{"name":"read"}}]`),
	}
	raw, err := buildUpstreamBody(req)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body["tool_stream"] != true || body["tool_choice"] != "auto" {
		t.Fatalf("missing official flags: %s", raw)
	}
	options, _ := body["stream_options"].(map[string]any)
	if options["include_usage"] != true {
		t.Fatalf("missing usage option: %s", raw)
	}
	messages := body["messages"].([]any)
	first := messages[0].(map[string]any)
	if _, ok := first["content"].(string); !ok {
		t.Fatalf("text content was not preserved as string: %s", raw)
	}
}

func TestRequestIDsAndSessionStability(t *testing.T) {
	id := newULID()
	if len(id) != 26 {
		t.Fatalf("ulid length %d", len(id))
	}
	for _, r := range id {
		if !strings.ContainsRune(ulidAlphabet, r) {
			t.Fatalf("illegal ulid character %q", r)
		}
	}
	first := []byte(`{"messages":[{"role":"system","content":"s"},{"role":"user","content":"one"}]}`)
	second := []byte(`{"messages":[{"role":"system","content":"s"},{"role":"user","content":"one"},{"role":"assistant","content":"a"},{"role":"user","content":"two"}]}`)
	other := []byte(`{"messages":[{"role":"system","content":"s"},{"role":"user","content":"other"}]}`)
	if sessionIDForBody(first) != sessionIDForBody(second) {
		t.Fatal("session changed across turns")
	}
	if sessionIDForBody(first) == sessionIDForBody(other) {
		t.Fatal("different conversations share a session")
	}
}

func TestOfficialChatHeaders(t *testing.T) {
	req, _ := http.NewRequest("POST", "https://agent.teleai.com.cn/superCowork/sapi/api/v1/chat/completions", nil)
	state := authState{
		DeviceID: "device", InstallID: "install", OSType: "Windows", DeviceOS: "windows",
		ClientType: "desktop", AppVersion: "3.3.0", OSVersion: "10.0.26200",
	}
	body := []byte(`{"messages":[{"role":"system","content":"s"},{"role":"user","content":"u"}]}`)
	setOfficialChatHeaders(req, state, body, "1798101946", "nonce")
	for key, want := range map[string]string{
		"User-Agent": "super-agent/1.0", "Authorization": "Bearer " + clientBearer,
		"X-Route-Target": "ops-gateway", "X-Device-Os": "Windows",
		"X-Device-Os-Version": "10.0.26200", "X-App-Version": "3.3.0",
		"X-Superagent-Forward-Control-Device-Os":      "windows",
		"X-Superagent-Forward-Control-Client-Version": "3.3.0",
		"X-Teleai-Run-Unit-Type":                      "agent_loop", "X-Timestamp": "1798101946",
		"X-Nonce": "nonce",
	} {
		if got := req.Header.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	for _, key := range []string{"X-Request-Id", "X-Message-Id", "X-Teleai-Query-Id", "X-Teleai-Upstream-Request-Id", "X-Superagent-Forward-Task-Id"} {
		if req.Header.Get(key) == "" {
			t.Errorf("missing %s", key)
		}
	}
}
