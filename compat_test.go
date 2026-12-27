package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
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
	id := newUUIDv7()
	if len(id) != 36 || id[14] != '7' || !strings.ContainsRune("89ab", rune(id[19])) {
		t.Fatalf("invalid uuidv7 %q", id)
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
	if got := sessionIDForBody(first); len(got) != 30 || !strings.HasPrefix(got, "ses_") {
		t.Fatalf("unexpected session id %q", got)
	}
	scopeA := authState{DeviceID: "device-a"}
	scopeB := authState{DeviceID: "device-b"}
	if sessionIDForState(scopeA, first) == sessionIDForState(scopeB, first) {
		t.Fatal("different devices share a session")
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
	for _, key := range []string{"X-Request-Id", "X-Superagent-Forward-Task-Id"} {
		value := req.Header.Get(key)
		if len(value) != 36 || value[14] != '7' || !strings.ContainsRune("89ab", rune(value[19])) {
			t.Errorf("%s is not UUIDv7: %q", key, value)
		}
	}
	if id := req.Header.Get("X-Message-Id"); !strings.HasPrefix(id, "msg_") || len(id) != 40 {
		t.Errorf("unexpected X-Message-Id %q", id)
	}
	if id := req.Header.Get("X-Teleai-Query-Id"); !strings.HasPrefix(id, "q_") || len(id) != 38 {
		t.Errorf("unexpected X-Teleai-Query-Id %q", id)
	}
	if id := req.Header.Get("X-Session-Id"); len(id) != 30 || !strings.HasPrefix(id, "ses_") {
		t.Errorf("unexpected X-Session-Id %q", id)
	}
}

func TestOfficialChatHeaderSet(t *testing.T) {
	state := authState{
		Token:    "tenant:eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOiIxIn0.sig",
		DeviceID: "device", InstallID: "install", OSType: "Windows", DeviceOS: "windows",
		ClientType: "desktop", AppVersion: "3.4.0-rc.1", OSVersion: "10.0.26200",
	}
	body := []byte(`{"model":"chat-pro","messages":[{"role":"user","content":"hi"}],"stream":true,"tools":[{"type":"function"}],"tool_choice":"auto","tool_stream":true,"stream_options":{"include_usage":true}}`)
	req, err := buildSignedRequest(context.Background(), state, http.MethodPost, chatPath, body)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for key, values := range req.Header {
		if len(values) == 0 || values[0] == "" {
			t.Errorf("empty header %s", key)
		}
		got = append(got, key)
	}
	sort.Strings(got)
	want := []string{
		"Accept", "Authorization", "Cache-Control", "Connection", "Content-Type", "User-Agent",
		"X-App-Version", "X-Device-Os", "X-Device-Os-Version", "X-Message-Id", "X-Nonce", "X-Request-Id",
		"X-Route-Target", "X-Session-Id", "X-Superagent-Device-Id",
		"X-Superagent-Forward-Control-Client-Type", "X-Superagent-Forward-Control-Client-Version",
		"X-Superagent-Forward-Control-Device-Id", "X-Superagent-Forward-Control-Device-Os",
		"X-Superagent-Forward-Control-Device-Os-Version", "X-Superagent-Forward-Experience-Improvement",
		"X-Superagent-Forward-Task-Id", "X-Superagent-Install-Id", "X-Superagent-Nonce",
		"X-Superagent-Sign-Version", "X-Superagent-Signature", "X-Superagent-Timestamp",
		"X-Teleai-Client-Type", "X-Teleai-Query-Id", "X-Teleai-Root-Session-Id", "X-Teleai-Run-Unit-Type",
		"X-Teleai-Upstream-Request-Id", "X-Timestamp", "X-Token",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("header set mismatch:\n got: %v\nwant: %v", got, want)
	}
	if req.Header.Get("X-App-Version") != "3.4.0-rc.1" || req.Header.Get("X-Superagent-Forward-Control-Client-Version") != "3.4.0-rc.1" {
		t.Fatal("client version header mismatch")
	}
}

func TestOfficialBodyCanonicalOrder(t *testing.T) {
	req := chatRequest{
		Model: "chat-pro",
		Messages: []message{
			{Role: "system", Content: json.RawMessage(`"sys"`)},
			{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"hi"}]`)},
		},
		Tools:         json.RawMessage(`[{"type":"function","function":{"name":"read"}}]`),
		StreamOptions: json.RawMessage(`{"include_usage":false}`),
	}
	raw, err := buildUpstreamBody(req)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.HasPrefix(text, `{"messages":`) {
		t.Fatalf("top-level keys are not sorted: %s", text)
	}
	if strings.Index(text, `"messages"`) > strings.Index(text, `"model"`) || strings.Index(text, `"model"`) > strings.Index(text, `"stream"`) {
		t.Fatalf("unexpected top-level order: %s", text)
	}
	if !strings.Contains(text, `"stream_options":{"include_usage":true}`) {
		t.Fatalf("include_usage not forced: %s", text)
	}
	if !strings.Contains(text, `{"content":[{"text":"hi","type":"text"}],"role":"user"}`) {
		t.Fatalf("nested content keys are not sorted: %s", text)
	}
	if !strings.Contains(text, `{"function":{"name":"read"},"type":"function"}`) {
		t.Fatalf("nested tool keys are not sorted: %s", text)
	}
}
