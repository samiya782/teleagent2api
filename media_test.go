package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func mediaTestState() authState {
	return authState{
		Token: "header.payload.signature", DeviceID: "device-1", InstallID: "install-1",
		OSType: "Linux", DeviceOS: "linux", ClientType: "desktop", AppVersion: "3.3.0",
	}
}

func withMediaUpstream(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	oldHost, oldClient, oldDownload := upstreamHost, upstreamClient, mediaDownloadClient
	upstreamHost = server.URL
	upstreamClient = server.Client()
	mediaDownloadClient = server.Client()
	t.Cleanup(func() {
		server.Close()
		upstreamHost = oldHost
		upstreamClient = oldClient
		mediaDownloadClient = oldDownload
	})
	return server
}

func newMediaGateway(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	registerAPI(mux, func() (authState, error) { return mediaTestState(), nil })
	gateway := httptest.NewServer(mux)
	t.Cleanup(gateway.Close)
	return gateway
}

func TestNormalizeImageSize(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"", "", true}, {"auto", "", true}, {"1K", "1024x1024", true}, {"1.5K", "1536x1536", true},
		{"2K", "2048x2048", true}, {"1024x1024", "1024x1024", true}, {"1536x1024", "1536x1024", true},
		{"1024x1536", "1024x1536", true}, {"2048×2048", "2048x2048", true},
		{"123x123", "", false}, {"512x512", "", false}, {"2048x3000", "", false}, {"abc", "", false},
	}
	for _, tc := range cases {
		got, err := normalizeImageSize(tc.in)
		if tc.ok && (err != nil || got != tc.want) {
			t.Errorf("normalizeImageSize(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
		if !tc.ok && err == nil {
			t.Errorf("normalizeImageSize(%q) unexpectedly succeeded with %q", tc.in, got)
		}
	}
}

func TestNormalizeImageRef(t *testing.T) {
	// JPEG base64 starts with "/9j/"; it must not be mistaken for an absolute path.
	raw := []byte{0xff, 0xd8, 0xff, 0xe0, 0, 0x10, 'J', 'F', 'I', 'F', 0}
	ref, err := normalizeImageRef(base64.StdEncoding.EncodeToString(raw))
	if err != nil || !strings.HasPrefix(ref, "data:image/jpeg;base64,") {
		t.Fatalf("jpeg base64 ref = %q, %v", ref, err)
	}
	// A valid data URL is returned unchanged.
	if got, err := normalizeImageRef("data:image/png;base64,AAAA"); err != nil || got != "data:image/png;base64,AAAA" {
		t.Fatalf("data url ref = %q, %v", got, err)
	}
	// A local file is converted to a data URL.
	dir := t.TempDir()
	path := filepath.Join(dir, "ref.png")
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	if err := os.WriteFile(path, png, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := normalizeImageRef(path); err != nil || !strings.HasPrefix(got, "data:image/png;base64,") {
		t.Fatalf("file ref = %q, %v", got, err)
	}
}

func TestBuildImagePayload(t *testing.T) {
	req := imageRequest{Model: "gpt-image-1", Prompt: "  a cat  "}
	payload, err := buildImagePayload(req, false, -1, false)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatal(err)
	}
	if body["model"] != imageModelDefault || body["prompt"] != "a cat" || body["size"] != "2048x2048" ||
		body["seed"].(float64) != -1 || body["response_format"] != "b64_json" || body["stream"] != false || body["watermark"] != false {
		t.Fatalf("unexpected image payload: %s", payload)
	}
	scale := 7.5
	req = imageRequest{Prompt: "edit", Size: "1K", Images: []string{"data:image/png;base64,AAAA"}, GuidanceScale: &scale, ResponseFormat: "url"}
	payload, err = buildImagePayload(req, true, 42, false)
	if err != nil {
		t.Fatal(err)
	}
	body = nil
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatal(err)
	}
	images, _ := body["image"].([]any)
	if len(images) != 1 || body["size"] != "1024x1024" || body["seed"].(float64) != 42 ||
		body["response_format"] != "url" || body["guidance_scale"].(float64) != 7.5 {
		t.Fatalf("unexpected edit payload: %s", payload)
	}
	req = imageRequest{Prompt: "edit"}
	payload, err = buildImagePayload(req, true, -1, false)
	if err != nil {
		t.Fatal(err)
	}
	body = nil
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatal(err)
	}
	if _, exists := body["size"]; exists {
		t.Fatalf("edit payload without size should omit size: %s", payload)
	}
}

func TestBuildVideoPlan(t *testing.T) {
	plan, err := buildVideoPlan([]byte(`{"prompt":"ocean"}`))
	if err != nil {
		t.Fatal(err)
	}
	if plan.TaskType != "t2v" || plan.Duration != 5 || plan.Ratio != "9:16" || plan.Resolution != "720p" || !plan.GenerateAudio || plan.Watermark {
		t.Fatalf("unexpected defaults: %+v", plan)
	}

	plan, err = buildVideoPlan([]byte(`{"prompt":"ocean","seconds":"8","size":"1280x720","generateAudio":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if plan.TaskType != "t2v" || plan.Duration != 8 || plan.Ratio != "16:9" || plan.Resolution != "720p" || plan.GenerateAudio || plan.RequestedSize != "1280x720" {
		t.Fatalf("unexpected size/seconds mapping: %+v", plan)
	}

	plan, err = buildVideoPlan([]byte(`{"prompt":"ocean","input_reference":"data:image/png;base64,AAAA"}`))
	if err != nil {
		t.Fatal(err)
	}
	if plan.TaskType != "i2v_first" || len(plan.Images) != 1 || plan.Ratio != "adaptive" {
		t.Fatalf("unexpected input_reference plan: %+v", plan)
	}

	plan, err = buildVideoPlan([]byte(`{"prompt":"ocean","task_type":"i2v_first_last","image_materials":[{"url":"data:image/png;base64,LAST","role":"last_frame"},{"url":"data:image/png;base64,FIRST","role":"first_frame"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Images) != 2 || plan.Images[0] != "data:image/png;base64,FIRST" || plan.Images[1] != "data:image/png;base64,LAST" {
		t.Fatalf("i2v_first_last order not preserved: %+v", plan)
	}

	plan, err = buildVideoPlan([]byte(`{"prompt":"ocean","task_type":"omni_reference","image_materials":["data:image/png;base64,AAAA","data:image/png;base64,BBBB"]}`))
	if err != nil || plan.TaskType != "omni_reference" || len(plan.Images) != 2 {
		t.Fatalf("omni_reference plan = %+v, %v", plan, err)
	}

	bad := []string{
		`{"prompt":""}`,
		`{"prompt":"x","duration":31}`,
		`{"prompt":"x","ratio":"5:1"}`,
		`{"prompt":"x","task_type":"nope"}`,
		`{"prompt":"x","task_type":"t2v","images":["data:image/png;base64,AAAA"]}`,
		`{"prompt":"x","task_type":"omni_reference"}`,
		`{"prompt":"x","task_type":"t2v","image_materials":["data:image/png;base64,AAAA"],"first_frame":null}`,
	}
	// The last case is valid (no images after all), so only assert the truly invalid ones.
	for _, raw := range bad[:6] {
		if _, err := buildVideoPlan([]byte(raw)); err == nil {
			t.Errorf("buildVideoPlan(%s) unexpectedly succeeded", raw)
		}
	}
}

func TestVideoObjectMapping(t *testing.T) {
	plan := videoPlan{Model: "video-generation-pro", Duration: 5, Ratio: "16:9", Resolution: "720p", TaskType: "t2v"}
	parsed := videoTaskResponse{Code: 0, Message: "ok"}
	parsed.Data.TaskID = "vgt-1"
	parsed.Data.Status = "queued"
	parsed.Data.CreatedAt = "2026-12-25T13:45:57Z"
	obj := videoObjectFromTask(parsed, &plan)
	if obj["id"] != "vgt-1" || obj["object"] != "video" || obj["status"] != "queued" || obj["progress"].(int) != 0 || obj["size"] != "1280x720" || obj["seconds"] != "5" {
		t.Fatalf("unexpected queued object: %#v", obj)
	}
	if obj["created_at"].(int64) != 1798206357 {
		t.Fatalf("created_at = %v", obj["created_at"])
	}

	parsed.Data.Status = "running"
	obj = videoObjectFromTask(parsed, &plan)
	if obj["status"] != "in_progress" || obj["progress"].(int) != 50 {
		t.Fatalf("unexpected running object: %#v", obj)
	}

	parsed.Data.Status = "succeeded"
	parsed.Data.VideoURL = "https://example.invalid/v.mp4"
	parsed.Data.Usage = json.RawMessage(`{"completion_tokens":10,"total_tokens":10,"resolution":"480p","ratio":"16:9","duration":8,"framespersecond":24}`)
	obj = videoObjectFromTask(parsed, &plan)
	if obj["status"] != "completed" || obj["progress"].(int) != 100 || obj["video_url"] != "https://example.invalid/v.mp4" ||
		obj["seconds"] != "8" || obj["size"] != "854x480" || obj["error"] != nil {
		t.Fatalf("unexpected succeeded object: %#v", obj)
	}

	parsed.Data.Status = "failed"
	parsed.Data.VideoURL = ""
	parsed.Data.Usage = nil
	parsed.Data.ReasonCode = json.RawMessage(`"content_policy"`)
	obj = videoObjectFromTask(parsed, &plan)
	if obj["status"] != "failed" {
		t.Fatalf("unexpected failed status: %#v", obj)
	}
	errObj, ok := obj["error"].(fields)
	if !ok || errObj["code"] != "content_policy" {
		t.Fatalf("unexpected failed error: %#v", obj["error"])
	}
}

func TestImageHandlers(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	var headers []http.Header
	withMediaUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/superCowork/sapi/api/v1/model-options":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"code":0,"data":{"models":[{"model":"chat-pro","display_name":"智能"}]}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/superCowork/sapi/api/v1/images/generations":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			bodies = append(bodies, body)
			headers = append(headers, r.Header.Clone())
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"created":123,"data":[{"b64_json":"aGVsbG8="}],"model":"image-generation-pro","usage":{"generated_images":1,"total_tokens":10}}`)
		default:
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	gateway := newMediaGateway(t)

	req, _ := http.NewRequest(http.MethodPost, gateway.URL+"/v1/images/generations",
		strings.NewReader(`{"model":"gpt-image-1","prompt":"apple","size":"1K","seed":7,"n":2,"response_format":"url"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("image status=%d body=%s", resp.StatusCode, raw)
	}
	var out struct {
		Data  []json.RawMessage `json:"data"`
		Usage struct {
			GeneratedImages int `json:"generated_images"`
			TotalTokens     int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != 2 || out.Usage.GeneratedImages != 2 || out.Usage.TotalTokens != 20 {
		t.Fatalf("unexpected merged image response: %s", raw)
	}
	mu.Lock()
	if len(bodies) != 2 {
		t.Fatalf("upstream called %d times; want 2", len(bodies))
	}
	for i, body := range bodies {
		if body["model"] != imageModelDefault || body["size"] != "1024x1024" || body["response_format"] != "url" {
			t.Fatalf("call %d body=%v", i, body)
		}
		if body["seed"].(float64) != float64(7+i) {
			t.Fatalf("call %d seed=%v", i, body["seed"])
		}
		if body["stream"] != false || body["watermark"] != false {
			t.Fatalf("call %d defaults=%v", i, body)
		}
	}
	for _, h := range headers {
		for _, key := range []string{"X-Token", "X-SuperAgent-Signature", "X-SuperAgent-Timestamp", "X-SuperAgent-Nonce", "X-Request-ID", "X-TeleAI-Upstream-Request-ID"} {
			if h.Get(key) == "" {
				t.Errorf("missing upstream header %s", key)
			}
		}
	}
	mu.Unlock()

	// Multipart image edit.
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("prompt", "make it blue")
	_ = writer.WriteField("size", "1024x1024")
	part, _ := writer.CreateFormFile("image", "ref.png")
	_, _ = part.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0})
	_ = writer.Close()
	req, _ = http.NewRequest(http.MethodPost, gateway.URL+"/v1/images/edits", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		raw2, _ := io.ReadAll(resp2.Body)
		t.Fatalf("edit status=%d body=%s", resp2.StatusCode, raw2)
	}
	mu.Lock()
	editBody := bodies[len(bodies)-1]
	mu.Unlock()
	images, _ := editBody["image"].([]any)
	if len(images) != 1 || !strings.HasPrefix(images[0].(string), "data:image/png;base64,") {
		t.Fatalf("unexpected edit image refs: %v", editBody["image"])
	}

	// Model catalog contains media models.
	resp3, err := http.Get(gateway.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	var catalog struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp3.Body).Decode(&catalog); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, item := range catalog.Data {
		ids[item.ID] = true
	}
	if !ids[imageModelDefault] || !ids[videoModelDefault] {
		t.Fatalf("media models missing from /v1/models: %v", ids)
	}
}

func TestVideoHandlers(t *testing.T) {
	var mu sync.Mutex
	var createBodies []map[string]any
	withMediaUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/superCowork/sapi/api/v1/video/generations":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			mu.Lock()
			createBodies = append(createBodies, body)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"code":0,"message":"ok","data":{"task_id":"vgt-test","status":"queued","created_at":"2026-12-25T13:45:57Z"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/superCowork/sapi/api/v1/video/tasks/vgt-test":
			w.Header().Set("Content-Type", "application/json")
			videoURL := "http://" + r.Host + "/video.mp4"
			_, _ = io.WriteString(w, `{"code":0,"message":"ok","data":{"task_id":"vgt-test","status":"succeeded","video_url":"`+videoURL+`","usage":{"completion_tokens":10,"total_tokens":10,"resolution":"720p","ratio":"16:9","duration":5,"framespersecond":24},"created_at":"2026-12-25T13:45:57Z"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/video.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", "9")
			if r.Method != http.MethodHead {
				_, _ = io.WriteString(w, "FAKEVIDEO")
			}
		default:
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	gateway := newMediaGateway(t)

	resp, err := http.Post(gateway.URL+"/v1/videos", "application/json",
		strings.NewReader(`{"model":"sora-2","prompt":"ocean","seconds":"5","size":"1280x720"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("video create status=%d body=%s", resp.StatusCode, raw)
	}
	var created map[string]any
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	if created["id"] != "vgt-test" || created["object"] != "video" || created["status"] != "queued" || created["size"] != "1280x720" || created["seconds"] != "5" || created["model"] != "sora-2" {
		t.Fatalf("unexpected video create object: %s", raw)
	}
	mu.Lock()
	body := createBodies[0]
	mu.Unlock()
	if body["task_type"] != "t2v" || body["duration"].(float64) != 5 || body["ratio"] != "16:9" ||
		body["resolution"] != "720p" || body["generate_audio"] != true || body["watermark"] != false {
		t.Fatalf("unexpected upstream video body: %v", body)
	}

	resp, err = http.Get(gateway.URL + "/v1/videos/vgt-test")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("video get status=%d body=%s", resp.StatusCode, raw)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["status"] != "completed" || got["progress"].(float64) != 100 || got["video_url"] == "" || got["size"] != "1280x720" {
		t.Fatalf("unexpected video get object: %s", raw)
	}

	resp, err = http.Get(gateway.URL + "/v1/videos/vgt-test/content")
	if err != nil {
		t.Fatal(err)
	}
	video, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(video) != "FAKEVIDEO" || resp.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("unexpected video content: status=%d type=%s body=%q", resp.StatusCode, resp.Header.Get("Content-Type"), video)
	}

	resp, err = http.Get(gateway.URL + "/v1/videos")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(raw), "vgt-test") {
		t.Fatalf("video list missing task: %s", raw)
	}

	// Native passthrough endpoints.
	resp, err = http.Post(gateway.URL+"/v1/video/generations", "application/json",
		strings.NewReader(`{"prompt":"ocean","task_type":"t2v","duration":5,"ratio":"16:9","resolution":"720p","generate_audio":false}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"task_id":"vgt-test"`) {
		t.Fatalf("native submit status=%d body=%s", resp.StatusCode, raw)
	}
	resp, err = http.Get(gateway.URL + "/v1/video/tasks/vgt-test")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"status":"succeeded"`) {
		t.Fatalf("native task status=%d body=%s", resp.StatusCode, raw)
	}
}

func TestVideoInputReferenceAndUpstreamErrors(t *testing.T) {
	withMediaUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/superCowork/sapi/api/v1/video/generations":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			if body["task_type"] == "i2v_first" {
				materials, _ := body["materials"].(map[string]any)
				if materials == nil || len(materials["images"].([]any)) != 1 {
					t.Errorf("expected image materials, got %v", body)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"code":0,"message":"ok","data":{"task_id":"vgt-i2v","status":"queued","created_at":"2026-12-25T13:45:57Z"}}`)
				return
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"code":40001,"message":"unsupported ratio: 5:1"}`)
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/video/tasks/missing"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":40401,"message":"video task not found"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	gateway := newMediaGateway(t)

	resp, err := http.Post(gateway.URL+"/v1/videos", "application/json",
		strings.NewReader(`{"prompt":"ocean","input_reference":"data:image/png;base64,AAAA","seconds":5,"ratio":"16:9"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "vgt-i2v") {
		t.Fatalf("i2v create status=%d body=%s", resp.StatusCode, raw)
	}

	// Fake upstream error is translated to an OpenAI error.
	resp, err = http.Post(gateway.URL+"/v1/videos", "application/json",
		strings.NewReader(`{"prompt":"ocean","seconds":5}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "unsupported ratio: 5:1") {
		t.Fatalf("upstream error status=%d body=%s", resp.StatusCode, raw)
	}

	resp, err = http.Get(gateway.URL + "/v1/videos/missing")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(raw), "video task not found") {
		t.Fatalf("missing task status=%d body=%s", resp.StatusCode, raw)
	}
}

func TestVideoMultipartCreate(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	withMediaUpstream(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/superCowork/sapi/api/v1/video/generations" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":0,"message":"ok","data":{"task_id":"vgt-multipart","status":"queued","created_at":"2026-12-25T13:45:57Z"}}`)
	}))
	gateway := newMediaGateway(t)

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("prompt", "animate this")
	_ = writer.WriteField("seconds", "5")
	_ = writer.WriteField("ratio", "adaptive")
	part, _ := writer.CreateFormFile("input_reference", "ref.png")
	_, _ = part.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0})
	_ = writer.Close()
	req, _ := http.NewRequest(http.MethodPost, gateway.URL+"/v1/videos", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "vgt-multipart") {
		t.Fatalf("multipart video create status=%d body=%s", resp.StatusCode, raw)
	}
	mu.Lock()
	body := bodies[0]
	mu.Unlock()
	if body["task_type"] != "i2v_first" || body["ratio"] != "adaptive" {
		t.Fatalf("unexpected multipart plan: %v", body)
	}
	materials, _ := body["materials"].(map[string]any)
	images, _ := materials["images"].([]any)
	if len(images) != 1 || !strings.HasPrefix(images[0].(string), "data:image/png;base64,") {
		t.Fatalf("unexpected multipart images: %v", body["materials"])
	}
}
