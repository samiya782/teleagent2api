package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	imageModelDefault     = "image-generation-pro"
	videoModelDefault     = "video-generation-pro"
	imageGenerationsPath  = apiPrefix + "/api/v1/images/generations"
	videoGenerationsPath  = apiPrefix + "/api/v1/video/generations"
	videoTasksPath        = apiPrefix + "/api/v1/video/tasks/"
	maxMediaBody          = 32 << 20
	maxImageReferenceSize = 20 << 20
	maxImageReferences    = 10
	maxVideoImages        = 30
)

func mediaModels() []fields {
	return []fields{
		{
			"id": imageModelDefault, "object": "model", "created": 0, "owned_by": "teleagent",
			"type": "image", "capabilities": fields{"image_generation": true},
		},
		{
			"id": videoModelDefault, "object": "model", "created": 0, "owned_by": "teleagent",
			"type": "video", "capabilities": fields{"video_generation": true},
		},
	}
}

func registerMediaAPI(mux *http.ServeMux, load func() (authState, error)) {
	mux.HandleFunc("POST /v1/images/generations", func(w http.ResponseWriter, r *http.Request) {
		handleImageGeneration(w, r, load, false)
	})
	mux.HandleFunc("POST /v1/images/edits", func(w http.ResponseWriter, r *http.Request) {
		handleImageGeneration(w, r, load, true)
	})
	mux.HandleFunc("POST /v1/video/generations", func(w http.ResponseWriter, r *http.Request) {
		handleNativeVideoGeneration(w, r, load)
	})
	mux.HandleFunc("GET /v1/video/tasks/{task_id}", func(w http.ResponseWriter, r *http.Request) {
		handleNativeVideoTask(w, r, load)
	})
	mux.HandleFunc("POST /v1/videos", func(w http.ResponseWriter, r *http.Request) {
		handleOpenAIVideoCreate(w, r, load)
	})
	mux.HandleFunc("GET /v1/videos", func(w http.ResponseWriter, r *http.Request) {
		videoTaskStore.list(w)
	})
	mux.HandleFunc("GET /v1/videos/{video_id}", func(w http.ResponseWriter, r *http.Request) {
		handleOpenAIVideoGet(w, r, load)
	})
	mux.HandleFunc("GET /v1/videos/{video_id}/content", func(w http.ResponseWriter, r *http.Request) {
		handleOpenAIVideoContent(w, r, load)
	})
}

// mediaRequest mirrors the official Go runtime's signed transport for non-chat endpoints.
func mediaRequest(r *http.Request, state authState, method, path string, body []byte, load func() (authState, error)) (*http.Response, error) {
	return doUpstream(r.Context(), state, func(current authState) (*http.Request, error) {
		return buildMediaRequest(r.Context(), current, method, path, body)
	}, load)
}

func buildMediaRequest(ctx context.Context, state authState, method, path string, body []byte) (*http.Request, error) {
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	nonce := newUUID()
	headers := sign(state, method, path, body, timestamp, nonce, state.AppVersion)
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, upstreamHost+path, reader)
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	req.Header.Set("X-Timestamp", timestamp)
	req.Header.Set("X-Nonce", nonce)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", "super-agent-go/1.0")
	osType, deviceOS, client := state.OSType, state.DeviceOS, state.ClientType
	if osType == "" {
		osType, deviceOS, client = "Linux", "linux", "desktop"
		if runtime.GOOS == "windows" {
			osType, deviceOS, client = "Windows", "windows", "desktop"
		}
	}
	req.Header.Set("X-OS-Type", osType)
	req.Header.Set("X-Device-Os", deviceOS)
	req.Header.Set("X-Teleai-Client-Type", client)
	req.Header.Set("X-TeleAI-Upstream-Request-ID", newUUID())
	req.Header.Set("X-Request-ID", newUUIDv7())
	if strings.HasPrefix(path, apiPrefix+"/api/v1/video/") {
		sessionID := newSessionID()
		req.Header.Set("X-Session-ID", sessionID)
		req.Header.Set("X-TeleAI-Root-Session-ID", sessionID)
		req.Header.Set("X-TeleAI-Query-ID", "q_"+newUUIDv7())
	}
	return req, nil
}

func resolveImageModel(model string) string {
	model = strings.TrimPrefix(strings.TrimSpace(model), anthropicModelPrefix)
	if strings.HasPrefix(model, "image-generation") {
		return model
	}
	return imageModelDefault
}

func resolveVideoModel(model string) string {
	if model = strings.TrimSpace(model); model != "" {
		return model
	}
	return videoModelDefault
}

// ---------------------------------------------------------------------------
// Images

type imageRequest struct {
	Model          string
	Prompt         string
	Size           string
	Seed           *int
	GuidanceScale  *float64
	ResponseFormat string
	Stream         bool
	Watermark      bool
	N              int
	Images         []string
	HasReference   bool
}

type imageJSONRequest struct {
	Model          string          `json:"model"`
	Prompt         string          `json:"prompt"`
	Size           string          `json:"size"`
	Seed           *int            `json:"seed"`
	GuidanceScale  *float64        `json:"guidance_scale"`
	ResponseFormat string          `json:"response_format"`
	Stream         *bool           `json:"stream"`
	Watermark      *bool           `json:"watermark"`
	N              *int            `json:"n"`
	Image          json.RawMessage `json:"image"`
	Images         json.RawMessage `json:"images"`
	ImageURL       json.RawMessage `json:"image_url"`
	ImageURLs      json.RawMessage `json:"image_urls"`
	InputReference json.RawMessage `json:"input_reference"`
	Mask           json.RawMessage `json:"mask"`
}

type imageResponse struct {
	Created int64             `json:"created,omitempty"`
	Data    []json.RawMessage `json:"data"`
	Model   string            `json:"model,omitempty"`
	Usage   map[string]any    `json:"usage,omitempty"`
	Error   json.RawMessage   `json:"error,omitempty"`
	Partial bool              `json:"partial,omitempty"`
	Errors  []string          `json:"errors,omitempty"`
}

func handleImageGeneration(w http.ResponseWriter, r *http.Request, load func() (authState, error), edits bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMediaBody)
	req, err := decodeImageRequest(r)
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeAPIError(w, chatAPI, http.StatusBadRequest, "prompt is required")
		return
	}
	if edits && len(req.Images) == 0 {
		writeAPIError(w, chatAPI, http.StatusBadRequest, "image is required")
		return
	}
	state, err := load()
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusUnauthorized, "auth state unavailable")
		return
	}
	n := req.N
	if n <= 0 {
		n = 1
	}
	if n > 10 {
		writeAPIError(w, chatAPI, http.StatusBadRequest, "n must be between 1 and 10")
		return
	}
	baseSeed := -1
	if req.Seed != nil {
		baseSeed = *req.Seed
	}
	if req.Stream && n == 1 {
		payload, err := buildImagePayload(req, edits, baseSeed, true)
		if err != nil {
			writeAPIError(w, chatAPI, http.StatusBadRequest, err.Error())
			return
		}
		resp, err := mediaRequest(r, state, http.MethodPost, imageGenerationsPath, payload, load)
		if err != nil {
			writeAPIError(w, chatAPI, http.StatusBadGateway, "image service unavailable")
			return
		}
		defer resp.Body.Close()
		contentType := resp.Header.Get("Content-Type")
		if contentType == "" {
			contentType = "text/event-stream"
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		return
	}

	var merged imageResponse
	var failures []string
	for i := 0; i < n; i++ {
		seed := baseSeed
		if seed >= 0 {
			seed += i
		}
		payload, err := buildImagePayload(req, edits, seed, false)
		if err != nil {
			writeAPIError(w, chatAPI, http.StatusBadRequest, err.Error())
			return
		}
		resp, err := mediaRequest(r, state, http.MethodPost, imageGenerationsPath, payload, load)
		if err != nil {
			if i == 0 {
				writeAPIError(w, chatAPI, http.StatusBadGateway, "image service unavailable")
				return
			}
			failures = append(failures, "upstream unavailable")
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		if readErr != nil {
			if i == 0 {
				writeAPIError(w, chatAPI, http.StatusBadGateway, "failed to read image response")
				return
			}
			failures = append(failures, "failed to read image response")
			continue
		}
		if resp.StatusCode != http.StatusOK {
			if i == 0 && n == 1 {
				writeRawResponse(w, resp.StatusCode, resp.Header.Get("Content-Type"), body)
				return
			}
			if i == 0 && len(merged.Data) == 0 {
				writeRawResponse(w, resp.StatusCode, resp.Header.Get("Content-Type"), body)
				return
			}
			failures = append(failures, imageErrorMessage(resp.StatusCode, body))
			continue
		}
		var part imageResponse
		if err := json.Unmarshal(body, &part); err != nil {
			if i == 0 && n == 1 {
				writeRawResponse(w, http.StatusOK, resp.Header.Get("Content-Type"), body)
				return
			}
			failures = append(failures, "invalid upstream image response")
			continue
		}
		if len(part.Error) > 0 && !bytes.Equal(bytes.TrimSpace(part.Error), []byte("null")) && len(part.Data) == 0 {
			if i == 0 && n == 1 {
				writeRawResponse(w, resp.StatusCode, resp.Header.Get("Content-Type"), body)
				return
			}
			failures = append(failures, imageErrorMessage(resp.StatusCode, body))
			continue
		}
		mergeImageResponse(&merged, part)
		if len(part.Data) == 0 {
			failures = append(failures, "upstream returned no image data")
		}
	}
	if len(merged.Data) == 0 {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "image generation failed")
		return
	}
	if len(failures) > 0 {
		merged.Partial = true
		merged.Errors = failures
	}
	writeJSON(w, http.StatusOK, merged)
}

func decodeImageRequest(r *http.Request) (imageRequest, error) {
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		return decodeMultipartImageRequest(r)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return imageRequest{}, errors.New("invalid body or body exceeds 32 MiB")
	}
	var raw imageJSONRequest
	if err := json.Unmarshal(body, &raw); err != nil {
		return imageRequest{}, errors.New("invalid JSON body")
	}
	req := imageRequest{
		Model: raw.Model, Prompt: raw.Prompt, Size: raw.Size, Seed: raw.Seed,
		GuidanceScale: raw.GuidanceScale, ResponseFormat: raw.ResponseFormat,
		N: 1,
	}
	if raw.Stream != nil {
		req.Stream = *raw.Stream
	}
	if raw.Watermark != nil {
		req.Watermark = *raw.Watermark
	}
	if raw.N != nil {
		req.N = *raw.N
	}
	for _, part := range []json.RawMessage{raw.Image, raw.Images, raw.ImageURL, raw.ImageURLs, raw.InputReference, raw.Mask} {
		refs, err := decodeImageRefs(part)
		if err != nil {
			return imageRequest{}, err
		}
		req.Images = append(req.Images, refs...)
	}
	if len(req.Images) > maxImageReferences {
		return imageRequest{}, fmt.Errorf("too many reference images (max %d)", maxImageReferences)
	}
	for i, ref := range req.Images {
		normalized, err := normalizeImageRef(ref)
		if err != nil {
			return imageRequest{}, fmt.Errorf("image[%d]: %w", i, err)
		}
		req.Images[i] = normalized
	}
	req.HasReference = len(req.Images) > 0
	return req, nil
}

func decodeMultipartImageRequest(r *http.Request) (imageRequest, error) {
	if err := r.ParseMultipartForm(maxMediaBody); err != nil {
		return imageRequest{}, errors.New("invalid multipart body or body exceeds 32 MiB")
	}
	form := r.MultipartForm
	first := func(key string) string {
		if values := form.Value[key]; len(values) > 0 {
			return values[0]
		}
		return ""
	}
	req := imageRequest{Model: first("model"), Prompt: first("prompt"), Size: first("size"), ResponseFormat: first("response_format"), N: 1}
	if value := first("seed"); value != "" {
		seed, err := strconv.Atoi(value)
		if err != nil {
			return imageRequest{}, errors.New("invalid seed")
		}
		req.Seed = &seed
	}
	if value := first("n"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil {
			return imageRequest{}, errors.New("invalid n")
		}
		req.N = n
	}
	if value := first("guidance_scale"); value != "" {
		scale, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return imageRequest{}, errors.New("invalid guidance_scale")
		}
		req.GuidanceScale = &scale
	}
	if value := first("watermark"); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return imageRequest{}, errors.New("invalid watermark")
		}
		req.Watermark = parsed
	}
	if value := first("stream"); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return imageRequest{}, errors.New("invalid stream")
		}
		req.Stream = parsed
	}
	var fileKeys []string
	for key := range form.File {
		if key == "image" || key == "image[]" || key == "images" || key == "images[]" || key == "input_reference" || key == "mask" || strings.HasPrefix(key, "image[") || strings.HasPrefix(key, "image_") {
			fileKeys = append(fileKeys, key)
		}
	}
	slices.Sort(fileKeys)
	for _, key := range fileKeys {
		for _, file := range form.File[key] {
			ref, err := multipartImageRef(file)
			if err != nil {
				return imageRequest{}, err
			}
			req.Images = append(req.Images, ref)
		}
	}
	if len(req.Images) > maxImageReferences {
		return imageRequest{}, fmt.Errorf("too many reference images (max %d)", maxImageReferences)
	}
	req.HasReference = len(req.Images) > 0
	return req, nil
}

func multipartImageRef(file *multipart.FileHeader) (string, error) {
	handle, err := file.Open()
	if err != nil {
		return "", fmt.Errorf("open image: %w", err)
	}
	defer handle.Close()
	data, err := io.ReadAll(io.LimitReader(handle, maxImageReferenceSize+1))
	if err != nil {
		return "", fmt.Errorf("read image: %w", err)
	}
	if len(data) > maxImageReferenceSize {
		return "", fmt.Errorf("image %q exceeds %d MiB", file.Filename, maxImageReferenceSize>>20)
	}
	mime := detectImageMIME(data)
	if mime == "" {
		return "", fmt.Errorf("image %q is not a supported image format", file.Filename)
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func decodeImageRefs(raw json.RawMessage) ([]string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		if strings.TrimSpace(single) == "" {
			return nil, nil
		}
		return []string{single}, nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		var out []string
		for _, item := range list {
			values, err := decodeImageRefItem(item)
			if err != nil {
				return nil, err
			}
			out = append(out, values...)
		}
		return out, nil
	}
	return decodeImageRefItem(raw)
}

func decodeImageRefItem(raw json.RawMessage) ([]string, error) {
	var single string
	if json.Unmarshal(raw, &single) == nil {
		if strings.TrimSpace(single) != "" {
			return []string{single}, nil
		}
		return nil, nil
	}
	var object struct {
		URL      string          `json:"url"`
		ImageURL string          `json:"image_url"`
		Path     string          `json:"path"`
		Image    json.RawMessage `json:"image"`
		Data     string          `json:"data"`
		B64JSON  string          `json:"b64_json"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, errors.New("invalid image reference")
	}
	for _, value := range []string{object.URL, object.ImageURL, object.Path} {
		if strings.TrimSpace(value) != "" {
			return []string{value}, nil
		}
	}
	if len(object.Image) > 0 {
		return decodeImageRefs(object.Image)
	}
	if object.Data != "" {
		return []string{object.Data}, nil
	}
	if object.B64JSON != "" {
		return []string{"data:image/png;base64," + object.B64JSON}, nil
	}
	return nil, nil
}

func buildImagePayload(req imageRequest, edits bool, seed int, stream bool) ([]byte, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, errors.New("prompt is required")
	}
	size, err := normalizeImageSize(req.Size)
	if err != nil {
		return nil, err
	}
	if size == "" && !edits && len(req.Images) == 0 {
		size = "2048x2048"
	}
	responseFormat := strings.ToLower(strings.TrimSpace(req.ResponseFormat))
	if responseFormat == "" {
		responseFormat = "b64_json"
	}
	if responseFormat != "b64_json" && responseFormat != "url" {
		return nil, errors.New("response_format must be b64_json or url")
	}
	payload := map[string]any{
		"model":           resolveImageModel(req.Model),
		"prompt":          prompt,
		"seed":            seed,
		"response_format": responseFormat,
		"stream":          stream,
		"watermark":       req.Watermark,
	}
	if size != "" {
		payload["size"] = size
	}
	if len(req.Images) > 0 {
		payload["image"] = req.Images
	}
	if req.GuidanceScale != nil {
		payload["guidance_scale"] = *req.GuidanceScale
	}
	return json.Marshal(payload)
}

func normalizeImageSize(raw string) (string, error) {
	size := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "×", "x")
	switch size {
	case "", "auto":
		return "", nil
	case "1k":
		return "1024x1024", nil
	case "1.5k":
		return "1536x1536", nil
	case "2k":
		return "2048x2048", nil
	}
	parts := strings.Split(size, "x")
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid size %q: use 1K, 1.5K, 2K or WIDTHxHEIGHT", raw)
	}
	width, widthErr := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, heightErr := strconv.Atoi(strings.TrimSpace(parts[1]))
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return "", fmt.Errorf("invalid size %q: use 1K, 1.5K, 2K or WIDTHxHEIGHT", raw)
	}
	pixels := int64(width) * int64(height)
	if pixels < 921600 || pixels > 4624220 {
		return "", fmt.Errorf("invalid size %q: image area must be between 921600 and 4624220 pixels", raw)
	}
	ratio := float64(width) / float64(height)
	if ratio < 1.0/16 || ratio > 16 {
		return "", fmt.Errorf("invalid size %q: aspect ratio must be between 1:16 and 16:1", raw)
	}
	return fmt.Sprintf("%dx%d", width, height), nil
}

func normalizeImageRef(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", errors.New("empty image reference")
	}
	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "data:image/") {
		return ref, nil
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if dataURL, err := downloadImageDataURL(ref); err == nil {
			return dataURL, nil
		}
		return ref, nil
	}
	if strings.HasPrefix(lower, "file://") {
		parsed, err := url.Parse(ref)
		if err != nil {
			return "", fmt.Errorf("invalid file URL: %w", err)
		}
		path := parsed.Path
		if runtime.GOOS == "windows" && len(path) > 2 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}
		return readImageFileDataURL(path)
	}
	if path, err := filepath.Abs(ref); err == nil {
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() {
			return readImageFileDataURL(path)
		}
	}
	if strings.HasPrefix(ref, "./") || strings.HasPrefix(ref, "../") || hasWindowsDrivePrefix(ref) {
		return "", fmt.Errorf("image file not found: %s", ref)
	}
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, ref)
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		data, err := encoding.DecodeString(cleaned)
		if err != nil || len(data) == 0 {
			continue
		}
		if mime := detectImageMIME(data); mime != "" {
			return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
		}
	}
	return "", errors.New("unsupported image reference (use data URL, HTTP URL, file path or base64)")
}

func readImageFileDataURL(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open image file: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxImageReferenceSize+1))
	if err != nil {
		return "", fmt.Errorf("read image file: %w", err)
	}
	if len(data) > maxImageReferenceSize {
		return "", fmt.Errorf("image file exceeds %d MiB", maxImageReferenceSize>>20)
	}
	mime := detectImageMIME(data)
	if mime == "" {
		return "", fmt.Errorf("unsupported image format in %s", path)
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func downloadImageDataURL(rawURL string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := mediaDownloadClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("image download status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageReferenceSize+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxImageReferenceSize {
		return "", fmt.Errorf("image exceeds %d MiB", maxImageReferenceSize>>20)
	}
	mime := detectImageMIME(data)
	if mime == "" {
		return "", errors.New("downloaded file is not a supported image")
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func detectImageMIME(data []byte) string {
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return "image/png"
	}
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg"
	}
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "image/webp"
	}
	if len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))) {
		return "image/gif"
	}
	if len(data) >= 2 && bytes.Equal(data[:2], []byte("BM")) {
		return "image/bmp"
	}
	if len(data) >= 4 && (bytes.Equal(data[:4], []byte("II*\x00")) || bytes.Equal(data[:4], []byte("MM\x00*"))) {
		return "image/tiff"
	}
	if len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")) {
		brand := string(data[8:12])
		if strings.HasPrefix(brand, "hei") || strings.HasPrefix(brand, "mif") || brand == "heic" || brand == "heix" {
			return "image/heic"
		}
	}
	if detected := http.DetectContentType(data); strings.HasPrefix(detected, "image/") {
		return detected
	}
	return ""
}

func mergeImageResponse(dst *imageResponse, src imageResponse) {
	if dst.Created == 0 && src.Created != 0 {
		dst.Created = src.Created
	}
	if dst.Model == "" {
		dst.Model = src.Model
	}
	dst.Data = append(dst.Data, src.Data...)
	if len(src.Usage) > 0 {
		if dst.Usage == nil {
			dst.Usage = map[string]any{}
		}
		for key, value := range src.Usage {
			if number, ok := value.(float64); ok {
				if current, ok := dst.Usage[key].(float64); ok {
					dst.Usage[key] = current + number
				} else {
					dst.Usage[key] = number
				}
			} else {
				dst.Usage[key] = value
			}
		}
	}
}

func imageErrorMessage(status int, body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		if parsed.Error.Message != "" {
			return parsed.Error.Message
		}
		if parsed.Message != "" {
			return parsed.Message
		}
	}
	if message := strings.TrimSpace(string(body)); message != "" {
		if len(message) > 300 {
			message = message[:300]
		}
		return message
	}
	return fmt.Sprintf("image request failed with status %d", status)
}

func writeRawResponse(w http.ResponseWriter, status int, contentType string, body []byte) {
	if contentType == "" {
		contentType = "application/json"
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

var mediaDownloadClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	},
	Timeout: 15 * time.Minute,
}

// ---------------------------------------------------------------------------
// Video

type videoImageInput struct {
	Ref  string
	Role string
}

type videoPlan struct {
	Model         string
	Prompt        string
	TaskType      string
	Duration      int
	Ratio         string
	Resolution    string
	GenerateAudio bool
	Watermark     bool
	Images        []string
	Videos        []string
	Audios        []string
	ShortTitle    string
	RequestedSize string
}

type videoMaterialsJSON struct {
	Images json.RawMessage `json:"images"`
	Videos json.RawMessage `json:"videos"`
	Audios json.RawMessage `json:"audios"`
}

type videoJSONRequest struct {
	Model               string              `json:"model"`
	Prompt              string              `json:"prompt"`
	TaskType            string              `json:"task_type"`
	TaskTypeCamel       string              `json:"taskType"`
	Duration            *int                `json:"duration"`
	Ratio               string              `json:"ratio"`
	Resolution          string              `json:"resolution"`
	GenerateAudio       *bool               `json:"generate_audio"`
	GenerateAudioCamel  *bool               `json:"generateAudio"`
	Watermark           *bool               `json:"watermark"`
	Materials           *videoMaterialsJSON `json:"materials"`
	ImageMaterials      json.RawMessage     `json:"image_materials"`
	ImageMaterialsCamel json.RawMessage     `json:"imageMaterials"`
	VideoMaterials      json.RawMessage     `json:"video_materials"`
	VideoMaterialsCamel json.RawMessage     `json:"videoMaterials"`
	AudioMaterials      json.RawMessage     `json:"audio_materials"`
	AudioMaterialsCamel json.RawMessage     `json:"audioMaterials"`
	Images              json.RawMessage     `json:"images"`
	Image               json.RawMessage     `json:"image"`
	ImageURL            json.RawMessage     `json:"image_url"`
	ImageURLs           json.RawMessage     `json:"image_urls"`
	ReferenceImages     json.RawMessage     `json:"reference_images"`
	FirstFrame          json.RawMessage     `json:"first_frame"`
	LastFrame           json.RawMessage     `json:"last_frame"`
	InputReference      json.RawMessage     `json:"input_reference"`
	Seconds             json.RawMessage     `json:"seconds"`
	Size                string              `json:"size"`
	ShortTitle          string              `json:"short_title"`
	ShortTitleCamel     string              `json:"shortTitle"`
}

type videoUpstreamMaterials struct {
	Images []string `json:"images,omitempty"`
	Videos []string `json:"videos,omitempty"`
	Audios []string `json:"audios,omitempty"`
}

type videoUpstreamRequest struct {
	Prompt     string                  `json:"prompt"`
	TaskType   string                  `json:"task_type"`
	Materials  *videoUpstreamMaterials `json:"materials,omitempty"`
	Duration   int                     `json:"duration"`
	Ratio      string                  `json:"ratio"`
	Resolution string                  `json:"resolution"`
	Audio      bool                    `json:"generate_audio"`
	Watermark  bool                    `json:"watermark"`
}

type videoTaskUsage struct {
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
	Resolution       string `json:"resolution"`
	Ratio            string `json:"ratio"`
	Duration         int    `json:"duration"`
	FramesPerSecond  int    `json:"framespersecond"`
}

type videoTaskResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		TaskID     string          `json:"task_id"`
		Status     string          `json:"status"`
		CreatedAt  string          `json:"created_at"`
		VideoURL   string          `json:"video_url"`
		ReasonCode json.RawMessage `json:"reason_code"`
		Error      json.RawMessage `json:"error"`
		Usage      json.RawMessage `json:"usage"`
	} `json:"data"`
}

func buildVideoPlan(body []byte) (videoPlan, error) {
	var raw videoJSONRequest
	if err := json.Unmarshal(body, &raw); err != nil {
		return videoPlan{}, errors.New("invalid JSON body")
	}
	prompt := strings.TrimSpace(raw.Prompt)
	if prompt == "" {
		return videoPlan{}, errors.New("prompt is required")
	}
	if len(prompt) > 16000 {
		return videoPlan{}, errors.New("prompt must not exceed 16000 bytes")
	}
	plan := videoPlan{
		Model: resolveVideoModel(raw.Model), Prompt: prompt,
		GenerateAudio: true,
	}
	if raw.ShortTitle != "" {
		plan.ShortTitle = raw.ShortTitle
	} else {
		plan.ShortTitle = raw.ShortTitleCamel
	}

	var imageInputs []videoImageInput
	appendImages := func(value json.RawMessage, forcedRole string) error {
		inputs, err := decodeVideoImageInputs(value)
		if err != nil {
			return err
		}
		for i := range inputs {
			if inputs[i].Role == "" {
				inputs[i].Role = forcedRole
			}
		}
		imageInputs = append(imageInputs, inputs...)
		return nil
	}
	if raw.Materials != nil {
		if err := appendImages(raw.Materials.Images, ""); err != nil {
			return videoPlan{}, err
		}
	}
	for _, value := range []json.RawMessage{raw.ImageMaterials, raw.ImageMaterialsCamel, raw.Images, raw.Image, raw.ImageURL, raw.ImageURLs, raw.ReferenceImages} {
		if err := appendImages(value, ""); err != nil {
			return videoPlan{}, err
		}
	}
	if err := appendImages(raw.FirstFrame, "first_frame"); err != nil {
		return videoPlan{}, err
	}
	if err := appendImages(raw.LastFrame, "last_frame"); err != nil {
		return videoPlan{}, err
	}
	if err := appendImages(raw.InputReference, ""); err != nil {
		return videoPlan{}, err
	}

	var videoRefs []string
	appendMaterials := func(value json.RawMessage, target *[]string) error {
		refs, err := decodeVideoMaterialRefs(value)
		if err != nil {
			return err
		}
		*target = append(*target, refs...)
		return nil
	}
	if raw.Materials != nil {
		if err := appendMaterials(raw.Materials.Videos, &videoRefs); err != nil {
			return videoPlan{}, err
		}
		if err := appendMaterials(raw.Materials.Audios, &plan.Audios); err != nil {
			return videoPlan{}, err
		}
	}
	for _, value := range []json.RawMessage{raw.VideoMaterials, raw.VideoMaterialsCamel} {
		if err := appendMaterials(value, &videoRefs); err != nil {
			return videoPlan{}, err
		}
	}
	for _, value := range []json.RawMessage{raw.AudioMaterials, raw.AudioMaterialsCamel} {
		if err := appendMaterials(value, &plan.Audios); err != nil {
			return videoPlan{}, err
		}
	}
	plan.Videos = videoRefs

	taskType := raw.TaskType
	if taskType == "" {
		taskType = raw.TaskTypeCamel
	}
	var err error
	if taskType == "" {
		taskType = inferVideoTaskType(len(imageInputs), len(plan.Videos), len(plan.Audios))
	} else {
		taskType, err = normalizeVideoTaskType(taskType)
		if err != nil {
			return videoPlan{}, err
		}
	}
	if (len(plan.Videos) > 0 || len(plan.Audios) > 0) && taskType != "omni_reference" {
		return videoPlan{}, errors.New("video or audio materials require task_type omni_reference")
	}
	if err := assignVideoImageRoles(taskType, imageInputs); err != nil {
		return videoPlan{}, err
	}
	if len(imageInputs) > maxVideoImages {
		return videoPlan{}, fmt.Errorf("too many images (max %d)", maxVideoImages)
	}
	if len(plan.Audios) > 10 {
		return videoPlan{}, errors.New("too many audio materials (max 10)")
	}
	plan.Images = make([]string, len(imageInputs))
	for i, input := range imageInputs {
		normalized, err := normalizeImageRef(input.Ref)
		if err != nil {
			return videoPlan{}, fmt.Errorf("image[%d]: %w", i, err)
		}
		plan.Images[i] = normalized
	}
	plan.Images = append([]string(nil), plan.Images...)

	plan.TaskType = taskType
	if taskType == "omni_reference" && len(imageInputs) == 0 && len(plan.Videos) == 0 && len(plan.Audios) == 0 {
		return videoPlan{}, errors.New("task_type omni_reference requires at least one image, video or audio material")
	}

	duration := 5
	if raw.Duration != nil && *raw.Duration > 0 {
		duration = *raw.Duration
	} else if seconds, ok, err := intFromJSON(raw.Seconds); err != nil {
		return videoPlan{}, errors.New("invalid seconds")
	} else if ok && seconds > 0 {
		duration = seconds
	}
	if duration < 4 || duration > 30 {
		return videoPlan{}, errors.New("duration must be between 4 and 30 seconds")
	}
	plan.Duration = duration

	sizeWidth, sizeHeight, hasSize, sizeErr := parseWxH(raw.Size)
	if sizeErr != nil {
		return videoPlan{}, sizeErr
	}
	if hasSize {
		plan.RequestedSize = fmt.Sprintf("%dx%d", sizeWidth, sizeHeight)
	}

	resolution := strings.ToLower(strings.TrimSpace(raw.Resolution))
	if resolution == "" && hasSize {
		resolution = resolutionFromSize(sizeWidth, sizeHeight)
	}
	if resolution == "" {
		resolution = "720p"
	}
	plan.Resolution = resolution

	ratioRaw := strings.TrimSpace(raw.Ratio)
	if ratioRaw == "" {
		switch {
		case hasSize:
			plan.Ratio = ratioFromSize(sizeWidth, sizeHeight)
		case taskType == "i2v_first" || taskType == "i2v_first_last":
			plan.Ratio = "adaptive"
		default:
			plan.Ratio = "9:16"
		}
	} else {
		ratio, err := normalizeVideoRatio(ratioRaw)
		if err != nil {
			return videoPlan{}, err
		}
		plan.Ratio = ratio
	}

	if raw.GenerateAudio != nil {
		plan.GenerateAudio = *raw.GenerateAudio
	} else if raw.GenerateAudioCamel != nil {
		plan.GenerateAudio = *raw.GenerateAudioCamel
	}
	if raw.Watermark != nil {
		plan.Watermark = *raw.Watermark
	}
	return plan, nil
}

func readVideoRequest(r *http.Request) ([]byte, error) {
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if !strings.HasPrefix(contentType, "multipart/form-data") {
		return io.ReadAll(r.Body)
	}
	if err := r.ParseMultipartForm(maxMediaBody); err != nil {
		return nil, errors.New("invalid multipart body or body exceeds 32 MiB")
	}
	form := r.MultipartForm
	fields := map[string]any{}
	for _, key := range []string{
		"model", "prompt", "task_type", "taskType", "duration", "ratio", "resolution",
		"generate_audio", "generateAudio", "watermark", "seconds", "size", "short_title", "shortTitle",
	} {
		values := form.Value[key]
		if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
			continue
		}
		value := values[0]
		switch key {
		case "duration":
			if parsed, err := strconv.Atoi(value); err == nil {
				fields[key] = parsed
			} else {
				fields[key] = value
			}
		case "generate_audio", "generateAudio", "watermark":
			if parsed, err := strconv.ParseBool(value); err == nil {
				fields[key] = parsed
			} else {
				fields[key] = value
			}
		default:
			fields[key] = value
		}
	}
	for _, roleKey := range []string{"first_frame", "last_frame"} {
		if value := form.Value[roleKey]; len(value) > 0 && strings.TrimSpace(value[0]) != "" {
			fields[roleKey] = value[0]
		}
		if files := form.File[roleKey]; len(files) > 0 {
			ref, err := multipartImageRef(files[0])
			if err != nil {
				return nil, err
			}
			fields[roleKey] = ref
		}
	}
	var fileKeys []string
	for key := range form.File {
		if key == "first_frame" || key == "last_frame" {
			continue
		}
		if key == "input_reference" || key == "image" || key == "image[]" || key == "images" || key == "images[]" || strings.HasPrefix(key, "image[") || strings.HasPrefix(key, "image_") {
			fileKeys = append(fileKeys, key)
		}
	}
	slices.Sort(fileKeys)
	var refs []string
	for _, key := range fileKeys {
		for _, file := range form.File[key] {
			ref, err := multipartImageRef(file)
			if err != nil {
				return nil, err
			}
			refs = append(refs, ref)
		}
	}
	if len(refs) > 0 {
		fields["input_reference"] = refs
	}
	return json.Marshal(fields)
}

func inferVideoTaskType(images, videos, audios int) string {
	if videos > 0 || audios > 0 {
		return "omni_reference"
	}
	switch {
	case images == 0:
		return "t2v"
	case images == 1:
		return "i2v_first"
	case images == 2:
		return "i2v_first_last"
	default:
		return "omni_reference"
	}
}

func normalizeVideoTaskType(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "", "t2v", "text2video", "text-to-video":
		return "t2v", nil
	case "i2v", "i2v_first", "image2video", "image-to-video":
		return "i2v_first", nil
	case "i2v_first_last", "first_last", "first-last":
		return "i2v_first_last", nil
	case "omni_reference", "reference", "omni-reference":
		return "omni_reference", nil
	}
	return "", fmt.Errorf("invalid task_type %q (use t2v, i2v_first, i2v_first_last or omni_reference)", raw)
}

func assignVideoImageRoles(taskType string, images []videoImageInput) error {
	switch taskType {
	case "t2v":
		if len(images) != 0 {
			return errors.New("task_type t2v does not accept images")
		}
	case "i2v_first":
		if len(images) != 1 {
			return errors.New("task_type i2v_first requires exactly 1 image")
		}
		if images[0].Role != "" && images[0].Role != "first_frame" {
			return errors.New("i2v_first image role must be first_frame")
		}
		images[0].Role = "first_frame"
	case "i2v_first_last":
		if len(images) != 2 {
			return errors.New("task_type i2v_first_last requires exactly 2 images (first_frame, last_frame)")
		}
		if images[0].Role == "" && images[1].Role == "" {
			images[0].Role, images[1].Role = "first_frame", "last_frame"
			return nil
		}
		firstIndex, lastIndex := -1, -1
		for i := range images {
			switch images[i].Role {
			case "first_frame":
				if firstIndex >= 0 {
					return errors.New("duplicate first_frame image")
				}
				firstIndex = i
			case "last_frame":
				if lastIndex >= 0 {
					return errors.New("duplicate last_frame image")
				}
				lastIndex = i
			case "":
				// assigned below
			default:
				return errors.New("i2v_first_last image role must be first_frame or last_frame")
			}
		}
		if firstIndex < 0 && lastIndex < 0 {
			images[0].Role, images[1].Role = "first_frame", "last_frame"
			return nil
		}
		if firstIndex < 0 && lastIndex >= 0 {
			for i := range images {
				if i != lastIndex {
					firstIndex = i
					images[i].Role = "first_frame"
					break
				}
			}
		}
		if lastIndex < 0 && firstIndex >= 0 {
			for i := range images {
				if i != firstIndex {
					lastIndex = i
					images[i].Role = "last_frame"
					break
				}
			}
		}
		if firstIndex < 0 || lastIndex < 0 || firstIndex == lastIndex {
			return errors.New("task_type i2v_first_last requires first_frame and last_frame roles")
		}
		if firstIndex != 0 || lastIndex != 1 {
			first, last := images[firstIndex], images[lastIndex]
			images[0], images[1] = first, last
		}
	case "omni_reference":
		if len(images) == 0 {
			return nil
		}
		for i := range images {
			if images[i].Role != "" && images[i].Role != "reference_image" {
				return errors.New("omni_reference image role must be reference_image")
			}
			images[i].Role = "reference_image"
		}
	}
	return nil
}

func decodeVideoImageInputs(raw json.RawMessage) ([]videoImageInput, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		if strings.TrimSpace(single) == "" {
			return nil, nil
		}
		return []videoImageInput{{Ref: single}}, nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		var out []videoImageInput
		for _, item := range list {
			inputs, err := decodeVideoImageInputs(item)
			if err != nil {
				return nil, err
			}
			out = append(out, inputs...)
		}
		return out, nil
	}
	var object struct {
		URL        string          `json:"url"`
		ImageURL   string          `json:"image_url"`
		Path       string          `json:"path"`
		Image      json.RawMessage `json:"image"`
		Data       string          `json:"data"`
		B64JSON    string          `json:"b64_json"`
		Role       string          `json:"role"`
		MaterialID string          `json:"material_id"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, errors.New("invalid image material")
	}
	role := strings.TrimSpace(object.Role)
	for _, value := range []string{object.URL, object.ImageURL, object.Path} {
		if strings.TrimSpace(value) != "" {
			return []videoImageInput{{Ref: value, Role: role}}, nil
		}
	}
	if len(object.Image) > 0 {
		inputs, err := decodeVideoImageInputs(object.Image)
		if err != nil {
			return nil, err
		}
		for i := range inputs {
			if inputs[i].Role == "" {
				inputs[i].Role = role
			}
		}
		return inputs, nil
	}
	if object.Data != "" {
		return []videoImageInput{{Ref: object.Data, Role: role}}, nil
	}
	if object.B64JSON != "" {
		return []videoImageInput{{Ref: "data:image/png;base64," + object.B64JSON, Role: role}}, nil
	}
	if object.MaterialID != "" {
		return []videoImageInput{{Ref: "material://" + strings.TrimPrefix(object.MaterialID, "material://"), Role: role}}, nil
	}
	return nil, nil
}

func decodeVideoMaterialRefs(raw json.RawMessage) ([]string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		if strings.TrimSpace(single) == "" {
			return nil, nil
		}
		return []string{normalizeVideoMaterialRef(single)}, nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		var out []string
		for _, item := range list {
			refs, err := decodeVideoMaterialRefs(item)
			if err != nil {
				return nil, err
			}
			out = append(out, refs...)
		}
		return out, nil
	}
	var object struct {
		MaterialID string `json:"material_id"`
		ID         string `json:"id"`
		URL        string `json:"url"`
		Path       string `json:"path"`
	}
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, errors.New("invalid material reference")
	}
	for _, value := range []string{object.MaterialID, object.ID} {
		if strings.TrimSpace(value) != "" {
			return []string{normalizeVideoMaterialRef(value)}, nil
		}
	}
	for _, value := range []string{object.URL, object.Path} {
		if strings.TrimSpace(value) != "" {
			return []string{strings.TrimSpace(value)}, nil
		}
	}
	return nil, nil
}

func normalizeVideoMaterialRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.HasPrefix(ref, "material://") {
		return ref
	}
	if !strings.Contains(ref, "://") && !strings.ContainsAny(ref, "/\\") {
		return "material://" + ref
	}
	return ref
}

func intFromJSON(raw json.RawMessage) (int, bool, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return 0, false, nil
	}
	var number int
	if json.Unmarshal(raw, &number) == nil {
		return number, true, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		text = strings.TrimSpace(text)
		if text == "" {
			return 0, false, nil
		}
		if parsed, err := strconv.Atoi(text); err == nil {
			return parsed, true, nil
		}
		if parsed, err := strconv.ParseFloat(text, 64); err == nil {
			return int(math.Round(parsed)), true, nil
		}
		return 0, false, errors.New("invalid number")
	}
	var floatValue float64
	if json.Unmarshal(raw, &floatValue) == nil {
		return int(math.Round(floatValue)), true, nil
	}
	return 0, false, errors.New("invalid number")
}

func normalizeVideoRatio(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.ReplaceAll(value, "×", ":")
	value = strings.ReplaceAll(value, "x", ":")
	switch value {
	case "auto", "adaptive":
		return "adaptive", nil
	case "16:9", "4:3", "1:1", "3:4", "9:16", "21:9":
		return value, nil
	}
	return "", fmt.Errorf("unsupported ratio %q (use 16:9, 4:3, 1:1, 3:4, 9:16, 21:9 or adaptive)", raw)
}

func parseWxH(raw string) (int, int, bool, error) {
	value := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "×", "x")
	if value == "" || value == "auto" || value == "adaptive" {
		return 0, 0, false, nil
	}
	parts := strings.Split(value, "x")
	if len(parts) != 2 {
		return 0, 0, false, fmt.Errorf("invalid size %q: use WIDTHxHEIGHT", raw)
	}
	width, widthErr := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, heightErr := strconv.Atoi(strings.TrimSpace(parts[1]))
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return 0, 0, false, fmt.Errorf("invalid size %q: use WIDTHxHEIGHT", raw)
	}
	return width, height, true, nil
}

func ratioFromSize(width, height int) string {
	ratio := float64(width) / float64(height)
	type candidate struct {
		name  string
		value float64
	}
	candidates := []candidate{
		{"16:9", 16.0 / 9.0}, {"4:3", 4.0 / 3.0}, {"1:1", 1}, {"3:4", 3.0 / 4.0},
		{"9:16", 9.0 / 16.0}, {"21:9", 21.0 / 9.0},
	}
	best := candidates[0]
	bestDiff := math.Abs(ratio - best.value)
	for _, c := range candidates[1:] {
		if diff := math.Abs(ratio - c.value); diff < bestDiff {
			best, bestDiff = c, diff
		}
	}
	if bestDiff <= 0.08 {
		return best.name
	}
	switch {
	case ratio >= 1.9:
		return "21:9"
	case ratio >= 1.5:
		return "16:9"
	case ratio >= 1.1:
		return "4:3"
	case ratio >= 0.9:
		return "1:1"
	case ratio >= 0.65:
		return "3:4"
	default:
		return "9:16"
	}
}

func resolutionFromSize(width, height int) string {
	short := width
	if height < short {
		short = height
	}
	switch {
	case short >= 1000:
		return "1080p"
	case short >= 700:
		return "720p"
	default:
		return "480p"
	}
}

func videoSize(ratio, resolution string) string {
	if ratio == "" || ratio == "adaptive" {
		return ""
	}
	parts := strings.Split(ratio, ":")
	if len(parts) != 2 {
		return ""
	}
	ratioWidth, err1 := strconv.Atoi(parts[0])
	ratioHeight, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || ratioWidth <= 0 || ratioHeight <= 0 {
		return ""
	}
	base, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(resolution)), "p"))
	if err != nil || base <= 0 {
		base = 720
	}
	even := func(value float64) int {
		return int(math.Round(value/2.0)) * 2
	}
	var width, height int
	if ratioWidth >= ratioHeight {
		height = base
		width = even(float64(base) * float64(ratioWidth) / float64(ratioHeight))
	} else {
		width = base
		height = even(float64(base) * float64(ratioHeight) / float64(ratioWidth))
	}
	return fmt.Sprintf("%dx%d", width, height)
}

func buildVideoUpstreamPayload(plan videoPlan) ([]byte, error) {
	req := videoUpstreamRequest{
		Prompt: plan.Prompt, TaskType: plan.TaskType, Duration: plan.Duration,
		Ratio: plan.Ratio, Resolution: plan.Resolution, Audio: plan.GenerateAudio,
		Watermark: plan.Watermark,
	}
	materials := &videoUpstreamMaterials{}
	hasMaterials := false
	if len(plan.Images) > 0 {
		materials.Images = plan.Images
		hasMaterials = true
	}
	if len(plan.Videos) > 0 {
		materials.Videos = plan.Videos
		hasMaterials = true
	}
	if len(plan.Audios) > 0 {
		materials.Audios = plan.Audios
		hasMaterials = true
	}
	if hasMaterials {
		req.Materials = materials
	}
	return json.Marshal(req)
}

func postVideoGeneration(r *http.Request, state authState, payload []byte, load func() (authState, error)) (int, []byte, error) {
	resp, err := mediaRequest(r, state, http.MethodPost, videoGenerationsPath, payload, load)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, body, err
}

func getVideoTask(r *http.Request, state authState, taskID string, load func() (authState, error)) (int, []byte, error) {
	path := videoTasksPath + url.PathEscape(taskID)
	resp, err := mediaRequest(r, state, http.MethodGet, path, nil, load)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, body, err
}

func handleNativeVideoGeneration(w http.ResponseWriter, r *http.Request, load func() (authState, error)) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMediaBody)
	body, err := readVideoRequest(r)
	if err != nil {
		writeVideoNativeError(w, http.StatusBadRequest, "invalid body or body exceeds 32 MiB")
		return
	}
	plan, err := buildVideoPlan(body)
	if err != nil {
		writeVideoNativeError(w, http.StatusBadRequest, err.Error())
		return
	}
	state, err := load()
	if err != nil {
		writeVideoNativeError(w, http.StatusUnauthorized, "auth state unavailable")
		return
	}
	payload, err := buildVideoUpstreamPayload(plan)
	if err != nil {
		writeVideoNativeError(w, http.StatusBadRequest, err.Error())
		return
	}
	status, responseBody, err := postVideoGeneration(r, state, payload, load)
	if err != nil {
		writeVideoNativeError(w, http.StatusBadGateway, "video service unavailable")
		return
	}
	var parsed videoTaskResponse
	if status == http.StatusOK && json.Unmarshal(responseBody, &parsed) == nil && parsed.Code == 0 && parsed.Data.TaskID != "" {
		obj := videoObjectFromTask(parsed, &plan)
		videoTaskStore.put(parsed.Data.TaskID, obj)
	}
	writeRawResponse(w, status, "application/json", responseBody)
}

func handleNativeVideoTask(w http.ResponseWriter, r *http.Request, load func() (authState, error)) {
	taskID := r.PathValue("task_id")
	if taskID == "" {
		writeVideoNativeError(w, http.StatusBadRequest, "task_id is required")
		return
	}
	state, err := load()
	if err != nil {
		writeVideoNativeError(w, http.StatusUnauthorized, "auth state unavailable")
		return
	}
	status, body, err := getVideoTask(r, state, taskID, load)
	if err != nil {
		writeVideoNativeError(w, http.StatusBadGateway, "video service unavailable")
		return
	}
	var parsed videoTaskResponse
	if status == http.StatusOK && json.Unmarshal(body, &parsed) == nil && parsed.Code == 0 && parsed.Data.TaskID != "" {
		if stored, ok := videoTaskStore.get(taskID); ok {
			updateVideoObject(stored, parsed)
			videoTaskStore.put(taskID, stored)
		} else {
			videoTaskStore.put(taskID, videoObjectFromTask(parsed, nil))
		}
	}
	writeRawResponse(w, status, "application/json", body)
}

func handleOpenAIVideoCreate(w http.ResponseWriter, r *http.Request, load func() (authState, error)) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMediaBody)
	body, err := readVideoRequest(r)
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusBadRequest, "invalid body or body exceeds 32 MiB")
		return
	}
	plan, err := buildVideoPlan(body)
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusBadRequest, err.Error())
		return
	}
	state, err := load()
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusUnauthorized, "auth state unavailable")
		return
	}
	payload, err := buildVideoUpstreamPayload(plan)
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusBadRequest, err.Error())
		return
	}
	status, responseBody, err := postVideoGeneration(r, state, payload, load)
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "video service unavailable")
		return
	}
	var parsed videoTaskResponse
	if err := json.Unmarshal(responseBody, &parsed); err != nil {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "invalid video service response")
		return
	}
	if status != http.StatusOK || parsed.Code != 0 {
		writeVideoUpstreamError(w, status, parsed, responseBody)
		return
	}
	if parsed.Data.TaskID == "" {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "video service returned no task id")
		return
	}
	obj := videoObjectFromTask(parsed, &plan)
	if created, ok := obj["created_at"].(int64); ok && created == 0 {
		obj["created_at"] = time.Now().Unix()
	}
	videoTaskStore.put(parsed.Data.TaskID, obj)
	writeJSON(w, http.StatusOK, obj)
}

func handleOpenAIVideoGet(w http.ResponseWriter, r *http.Request, load func() (authState, error)) {
	taskID := r.PathValue("video_id")
	if taskID == "" {
		writeAPIError(w, chatAPI, http.StatusBadRequest, "video id is required")
		return
	}
	state, err := load()
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusUnauthorized, "auth state unavailable")
		return
	}
	status, body, err := getVideoTask(r, state, taskID, load)
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "video service unavailable")
		return
	}
	var parsed videoTaskResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "invalid video service response")
		return
	}
	if status != http.StatusOK || parsed.Code != 0 {
		writeVideoUpstreamError(w, status, parsed, body)
		return
	}
	if parsed.Data.TaskID == "" {
		parsed.Data.TaskID = taskID
	}
	obj := videoObjectFromTask(parsed, nil)
	if stored, ok := videoTaskStore.get(taskID); ok {
		obj = mergeVideoObject(stored, obj, parsed)
	}
	videoTaskStore.put(taskID, obj)
	writeJSON(w, http.StatusOK, obj)
}

func handleOpenAIVideoContent(w http.ResponseWriter, r *http.Request, load func() (authState, error)) {
	taskID := r.PathValue("video_id")
	if taskID == "" {
		writeAPIError(w, chatAPI, http.StatusBadRequest, "video id is required")
		return
	}
	state, err := load()
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusUnauthorized, "auth state unavailable")
		return
	}
	status, body, err := getVideoTask(r, state, taskID, load)
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "video service unavailable")
		return
	}
	var parsed videoTaskResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "invalid video service response")
		return
	}
	if status != http.StatusOK || parsed.Code != 0 {
		writeVideoUpstreamError(w, status, parsed, body)
		return
	}
	if parsed.Data.Status != "succeeded" {
		writeAPIError(w, chatAPI, http.StatusConflict, fmt.Sprintf("video is not ready (status: %s)", parsed.Data.Status))
		return
	}
	videoURL := parsed.Data.VideoURL
	if videoURL == "" {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "video URL is unavailable")
		return
	}
	if r.URL.Query().Get("redirect") == "1" {
		http.Redirect(w, r, videoURL, http.StatusFound)
		return
	}
	method := http.MethodGet
	if r.Method == http.MethodHead {
		method = http.MethodHead
	}
	req, err := http.NewRequestWithContext(r.Context(), method, videoURL, nil)
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "video URL is invalid")
		return
	}
	if rangeHeader := r.Header.Get("Range"); rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := mediaDownloadClient.Do(req)
	if err != nil {
		writeAPIError(w, chatAPI, http.StatusBadGateway, "video download failed")
		return
	}
	defer resp.Body.Close()
	for _, key := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified", "Cache-Control"} {
		if value := resp.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "video/mp4")
	}
	w.WriteHeader(resp.StatusCode)
	if method != http.MethodHead {
		_, _ = io.Copy(w, resp.Body)
	}
}

func writeVideoNativeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, fields{"code": status, "message": message})
}

func writeVideoUpstreamError(w http.ResponseWriter, status int, parsed videoTaskResponse, raw []byte) {
	if status == 0 {
		status = http.StatusBadGateway
	}
	message := strings.TrimSpace(parsed.Message)
	if message == "" {
		var fallback struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &fallback) == nil {
			message = fallback.Message
		}
	}
	if message == "" {
		message = fmt.Sprintf("video request failed with status %d", status)
	}
	if status == http.StatusOK || status >= 500 {
		lower := strings.ToLower(message)
		switch {
		case strings.Contains(lower, "quota"), strings.Contains(lower, "insufficient"), strings.Contains(lower, "points"), strings.Contains(lower, "积分"):
			status = http.StatusPaymentRequired
		case strings.Contains(lower, "rate"), strings.Contains(lower, "too many"):
			status = http.StatusTooManyRequests
		case strings.Contains(lower, "auth"), strings.Contains(lower, "token"), strings.Contains(lower, "unauthorized"), strings.Contains(lower, "401"):
			status = http.StatusUnauthorized
		default:
			if status != http.StatusOK {
				status = http.StatusBadGateway
			} else {
				status = http.StatusBadRequest
			}
		}
	}
	writeAPIError(w, chatAPI, status, message)
}

func videoObjectFromTask(parsed videoTaskResponse, plan *videoPlan) fields {
	statusRaw := strings.ToLower(strings.TrimSpace(parsed.Data.Status))
	obj := fields{
		"id": parsed.Data.TaskID, "object": "video",
		"created_at": createdUnix(parsed.Data.CreatedAt),
		"status":     openAIVideoStatus(statusRaw), "progress": videoProgress(statusRaw),
	}
	if plan != nil {
		obj["model"] = plan.Model
		obj["seconds"] = strconv.Itoa(plan.Duration)
		obj["ratio"] = plan.Ratio
		obj["resolution"] = plan.Resolution
		if size := plan.RequestedSize; size != "" {
			obj["size"] = size
		} else if size := videoSize(plan.Ratio, plan.Resolution); size != "" {
			obj["size"] = size
		}
	} else {
		obj["model"] = videoModelDefault
	}
	applyVideoUsage(obj, parsed.Data.Usage)
	if parsed.Data.VideoURL != "" {
		obj["video_url"] = parsed.Data.VideoURL
	}
	if statusRaw != "" {
		obj["teleagent_status"] = statusRaw
	}
	if obj["status"] == "failed" || obj["status"] == "cancelled" {
		obj["error"] = videoTaskError(parsed, statusRaw)
	} else {
		obj["error"] = nil
	}
	return obj
}

func updateVideoObject(obj fields, parsed videoTaskResponse) {
	statusRaw := strings.ToLower(strings.TrimSpace(parsed.Data.Status))
	obj["status"] = openAIVideoStatus(statusRaw)
	obj["progress"] = videoProgress(statusRaw)
	if created := createdUnix(parsed.Data.CreatedAt); created != 0 {
		obj["created_at"] = created
	}
	if parsed.Data.TaskID != "" {
		obj["id"] = parsed.Data.TaskID
	}
	if parsed.Data.VideoURL != "" {
		obj["video_url"] = parsed.Data.VideoURL
	}
	if statusRaw != "" {
		obj["teleagent_status"] = statusRaw
	}
	applyVideoUsage(obj, parsed.Data.Usage)
	if obj["status"] == "failed" || obj["status"] == "cancelled" {
		obj["error"] = videoTaskError(parsed, statusRaw)
	} else {
		obj["error"] = nil
	}
}

func mergeVideoObject(stored, fresh fields, parsed videoTaskResponse) fields {
	merged := cloneFields(stored)
	for key, value := range fresh {
		if value == nil {
			continue
		}
		if key == "created_at" {
			if created, ok := value.(int64); ok && created == 0 {
				continue
			}
		}
		switch key {
		case "model", "size", "seconds", "ratio", "resolution":
			if _, exists := merged[key]; exists {
				continue
			}
		}
		merged[key] = value
	}
	updateVideoObject(merged, parsed)
	return merged
}

func applyVideoUsage(obj fields, rawUsage json.RawMessage) {
	rawUsage = bytes.TrimSpace(rawUsage)
	if len(rawUsage) == 0 || bytes.Equal(rawUsage, []byte("null")) {
		return
	}
	var usage videoTaskUsage
	if json.Unmarshal(rawUsage, &usage) != nil {
		return
	}
	obj["usage"] = rawUsage
	if usage.Duration > 0 {
		obj["seconds"] = strconv.Itoa(usage.Duration)
	}
	if usage.Ratio != "" {
		obj["ratio"] = usage.Ratio
	}
	if usage.Resolution != "" {
		obj["resolution"] = usage.Resolution
	}
	if ratio, _ := obj["ratio"].(string); ratio != "" {
		if resolution, _ := obj["resolution"].(string); resolution != "" {
			if size := videoSize(ratio, resolution); size != "" {
				obj["size"] = size
			}
		}
	}
}

func openAIVideoStatus(status string) string {
	switch strings.ToLower(status) {
	case "queued", "preparing", "submitted":
		return "queued"
	case "running", "checking":
		return "in_progress"
	case "succeeded":
		return "completed"
	case "failed", "blocked", "expired", "delivery_failed":
		return "failed"
	case "cancelled":
		return "cancelled"
	default:
		return "in_progress"
	}
}

func videoProgress(status string) int {
	switch strings.ToLower(status) {
	case "submitted":
		return 5
	case "preparing":
		return 10
	case "running":
		return 50
	case "checking":
		return 90
	case "succeeded":
		return 100
	default:
		return 0
	}
}

func createdUnix(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if unix, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return unix
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if value, err := time.Parse(layout, raw); err == nil {
			return value.Unix()
		}
	}
	return 0
}

func videoTaskError(parsed videoTaskResponse, statusRaw string) fields {
	message := "video generation " + statusRaw
	if parsed.Message != "" && parsed.Message != "ok" {
		message = parsed.Message
	}
	code := statusRaw
	if code == "" {
		code = "video_generation_failed"
	}
	raw := bytes.TrimSpace(parsed.Data.Error)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		raw = bytes.TrimSpace(parsed.Data.ReasonCode)
	}
	if len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			if text != "" {
				code, message = text, text
			}
		} else {
			var object struct {
				Code    any    `json:"code"`
				Message string `json:"message"`
				Reason  string `json:"reason"`
			}
			if json.Unmarshal(raw, &object) == nil {
				if object.Code != nil && fmt.Sprint(object.Code) != "" {
					code = fmt.Sprint(object.Code)
				}
				if object.Message != "" {
					message = object.Message
				} else if object.Reason != "" {
					message = object.Reason
				}
			}
		}
	}
	return fields{"code": code, "message": message}
}

type videoTaskRegistry struct {
	mu    sync.Mutex
	order []string
	items map[string]fields
}

var videoTaskStore = &videoTaskRegistry{items: map[string]fields{}}

func (r *videoTaskRegistry) put(id string, obj fields) {
	if id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.items[id]; !exists {
		r.order = append(r.order, id)
	}
	r.items[id] = cloneFields(obj)
	for len(r.order) > 256 {
		delete(r.items, r.order[0])
		r.order = r.order[1:]
	}
}

func (r *videoTaskRegistry) get(id string) (fields, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	obj, ok := r.items[id]
	if !ok {
		return nil, false
	}
	return cloneFields(obj), true
}

func (r *videoTaskRegistry) list(w http.ResponseWriter) {
	r.mu.Lock()
	items := make([]fields, 0, len(r.order))
	for i := len(r.order) - 1; i >= 0; i-- {
		if obj, ok := r.items[r.order[i]]; ok {
			items = append(items, cloneFields(obj))
		}
	}
	r.mu.Unlock()
	writeJSON(w, http.StatusOK, fields{"object": "list", "data": items})
}

func cloneFields(src fields) fields {
	dst := make(fields, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

func hasWindowsDrivePrefix(ref string) bool {
	return len(ref) >= 3 && ((ref[0] >= 'A' && ref[0] <= 'Z') || (ref[0] >= 'a' && ref[0] <= 'z')) && ref[1] == ':' && (ref[2] == '\\' || ref[2] == '/')
}
