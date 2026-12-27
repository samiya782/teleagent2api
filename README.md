# teleagent2api

把本机已经登录的 TeleAgent 3.3.0 / 3.4.0-rc.1 转成只监听本机的 OpenAI 和 Anthropic 兼容网关。

它不实现天翼账号登录，也不接收手机号或验证码。程序只读取当前平台上 TeleAgent 已保存的登录状态，并代发官方模型请求。

## 当前状态

| 平台 | 零配置 | 实测 |
|---|---|---|
| Linux / WSL | 可以。读取 `local-key` 与 `token.json` | 3.3.0 模型目录、流式/非流式对话、Anthropic Messages、Responses、工具调用、生图、图生图、视频任务提交/查询/成片下载通过 |
| Windows | 可以。`scheme=safe_storage` 用当前用户的 DPAPI 解开 `Local State` 里的 `os_crypt` 密钥，再解 `v10` 密文 | 3.3.0 / 3.4.0-rc.1 原生进程实测 `health`、模型目录、Chat Completions、Anthropic Messages、Responses 与工具调用通过；无环境变量时自动继承 Windows 系统代理；图片/视频接口与平台无关 |
| 网页 | 桌面 `token.json` 不存在或已过期时，读取 TeleAgent 与 Chrome / Edge 里的 `operationToken` 或 `x-token` | 桌面程序里的这枚 Cookie 与桌面 JWT 是同一枚。浏览器里过期的 Cookie 不会拿来签名 |

## 运行

### 客户端流量对齐

网关按 TeleAgent 3.3.0 / 3.4.0-rc.1 运行时的真实请求构造上游请求：

- 使用官方 Go 运行时的 HTTP/1.1 出站（无 ALPN），以 Go 1.26.5 构建并设置 `tlsmlkem=1`、`tlssecpmlkem=0`；Windows 3.4.0-rc.1 官方运行时与 Windows 网关实测 JA3 均为 `20b279993ae2e137e62b9647c6d768fb`，无 ALPN。
- 按账号所在数据根目录动态识别版本：优先读取 `runtimes/.version.json`，再读 `instance-marker.json`、`updater.json`，最后才使用默认版本；支持 `3.4.0-rc.1` 等预发布版本。`TELEAGENT_APP_VERSION` 可显式覆盖。
- 补齐 `User-Agent: super-agent/1.0`、内置占位 `Authorization`、`X-Route-Target`、`X-Device-Os-Version`、`X-Teleai-*`、`X-Superagent-Forward-*`；请求/消息/任务 ID 使用官方 UUIDv7（`X-Request-Id`、`msg_`+UUIDv7、`q_`+UUIDv7、`X-Superagent-Forward-Task-Id`），会话 ID 为 `ses_`+12 hex+14 base62（共 30 字符）。
- 请求体与官方 `jsonpatch.MergePatch` 结果一致，递归按键排序；文本消息保持字符串，并发送 `tool_stream: true`、`stream_options.include_usage: true` 和默认 `tool_choice: auto`。
- `GET /v1/models` 优先读取官方客户端缓存的 `model-catalog.json`，避免额外触发模型目录上游请求；本地目录不可用时才回退到 `model-options` 接口。
- Windows 未显式设置代理环境变量时，读取当前用户的系统代理配置，使反代与官方客户端走同一出口。
- 本机 API 监听同时支持 HTTP/1.1 与 h2c（HTTP/2 明文多路复用）；认证缓存走无锁读快路径，上游连接池按并发流式请求放大。

### 防封与退避

官方 3.4.0-rc.1 实测与反代审计发现，版本号回退、ULID/会话 ID 格式、嵌套字段顺序和 Go 默认 UA 是最容易暴露代理的差异。网关已修正这些差异，并加入上游请求保护：

| 环境变量 | 默认值 | 作用 |
|---|---|---|
| `TELEAGENT_MAX_CONCURRENCY` | `24` | 全局上游并发上限（3 个任务、每任务 2–3 并发仍有充足余量） |
| `TELEAGENT_RPM` | `180` | 每分钟上游请求令牌桶速率；`0` 关闭 |
| `TELEAGENT_RPM_BURST` | `60` | 令牌桶突发容量 |
| `TELEAGENT_MIN_INTERVAL_MS` | `0` | 可选最小请求间隔；高风险账号可设 `50`–`150` |
| `TELEAGENT_RETRY_MAX` | `2` | 429/5xx/网络错误重试次数（仅在写出响应前） |
| `TELEAGENT_RETRY_BASE_MS` / `TELEAGENT_RETRY_MAX_MS` | `400` / `8000` | 指数退避基数与上限 |
| `TELEAGENT_RETRY_AFTER_MAX_MS` | `60000` | `Retry-After` 等待上限 |
| `TELEAGENT_CIRCUIT_THRESHOLD` / `TELEAGENT_CIRCUIT_COOLDOWN_MS` | `5` / `3000` | 连续失败后的冷却熔断 |

收到 `401` 时，网关会尝试重新读取本机登录态并重试一次；若响应包含 `40109` / `banned` 等封禁信号，则不重试，避免重复请求放大封禁。上游 429 会触发 0.5–5 秒冷却并遵守 `Retry-After`。

### 启动

要求本机 TeleAgent 已登录。只允许监听回环地址。

Windows 可直接运行仓库中的 `teleagent2api.exe`，不需要安装 Go、Python 或 PowerShell：

```powershell
$env:TELEAGENT_REFRESH = '0'  # 手动测试时关闭自动续期
.\teleagent2api.exe -addr 127.0.0.1:8787
```

Windows 版本使用当前用户的 DPAPI 原生解密登录态，按 `current-owner.json` 选择当前账号，并缓存已解密的凭据。Token 文件变化后立即重载；账号和客户端版本每 5 分钟复查。客户端版本按 `runtimes/.version.json` → `instance-marker.json` → `updater.json` 顺序读取，支持 `3.4.0-rc.1` 等预发布版本。续期写回使用 Windows 原生替换操作。

从源码构建（建议 Go 1.26.5，以保持与官方运行时的 TLS 指纹一致）：

```bash
GOTOOLCHAIN=go1.26.5 go build -o teleagent2api .
GOOS=windows GOARCH=amd64 GOTOOLCHAIN=go1.26.5 go build -o teleagent2api.exe .
```

Windows PowerShell：

```powershell
$env:CGO_ENABLED = '0'
go build -trimpath -ldflags='-s -w' -o teleagent2api.exe .
```

```powershell
$env:TELEAGENT_REFRESH = '0'
.\teleagent2api.exe -addr 127.0.0.1:8787
```

Linux 自动搜索：

```text
~/.local/share/TeleAgent/app-auth/device-meta.json
~/.local/share/TeleAgent/users/*/app-auth/token.json
~/.local/share/TeleAgent/users/*/app-auth/local-key
```

Windows 自动搜索：

```text
%USERPROFILE%\.local\share\TeleAgent\app-auth\device-meta.json
%USERPROFILE%\.local\share\TeleAgent\users\*\app-auth\token.json
%USERPROFILE%\.local\share\TeleAgent\Local State
%APPDATA%\TeleAgent\app-auth\device-meta.json
```

Windows 的 `scheme=safe_storage` 不使用 Linux 的 `local-key`。密文以 `v10` 开头，密钥放在同一用户目录的 `Local State`，并且只由这个 Windows 用户的 DPAPI 保护。在 Windows 上直接调用 `CryptUnprotectData`。从 WSL 启动时，如果当前系统没有可用的桌面登录态，会通过 `powershell.exe` 解开同一位 Windows 用户的登录态。

网页端不另做登录。网关读取已经写在本机的 Cookie：

```text
TeleAgent/Partitions/*/Cookies
TeleAgent/Network/Cookies
Chrome、Edge 的 Network/Cookies
```

仅检查 `agent.teleai.com.cn` 及其父域 `teleai.com.cn` 上的 `operationToken` 或 `x-token`。自动读取时优先用桌面登录态，并跳过过期的 Cookie。

遇到浏览器 App-Bound Encryption（`v20`）时，可以直接使用已登录的 TeleAgent 桌面客户端。如果手头有通过授权获得的 TeleAgent 网页会话 JWT，也可通过 `TELEAGENT_WEB_TOKEN_FILE` 显式指定一个只含该 JWT、仅当前用户可读的本地文件。网关每次请求读取这个文件，因此换发令牌后可更新文件。[Chrome App-Bound Encryption](https://security.googleblog.com/2024/07/improving-security-of-chrome-cookies-on.html)

Linux / WSL：

```bash
TELEAGENT_WEB_TOKEN_FILE=/path/to/private-token-file ./teleagent2api
```

Windows PowerShell：

```powershell
$env:TELEAGENT_WEB_TOKEN_FILE = 'C:\path\to\private-token-file'
.\teleagent2api.exe
```

## 令牌续期

桌面 JWT 会过期。官方客户端在进程运行期间，每个本地日最多请求一次 `POST /cowork/auth/token-refresh`，成功后把新的 accessToken 写回 `token.json` 和同文件里的 `encryptedMeta`。会话还有一个大约 90 天的绝对期限，过了这个期限必须重新登录。

网关使用同一条规则。启动时以及之后每 6 小时检查 `users/*/app-auth/renewal-schedule.json`。如果今天还没有尝试过，就续期并写回原来的 `token.json`。桌面客户端当天已经写过这个日期时，网关不再请求，避免把正在使用的令牌轮换掉。网页 Cookie 不会被续期，也不会被改写。显式指定调试登录态或 `TELEAGENT_WEB_TOKEN_FILE` 时会关闭桌面续期。令牌和续期日期使用同目录临时文件替换，替换失败时保留原文件。

```bash
TELEAGENT_REFRESH=0 ./teleagent2api -addr 127.0.0.1:8787
```

可选的显式输入只用于调试：

```bash
TELEAGENT_SESSION_KEY='本机会话密钥' \
  ./teleagent2api -auth-state /path/to/encrypted-auth-state.json
```

不要把 token、会话密钥、installId 或 deviceId 发到日志、对话或远程服务。

## 接口

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/health` | 网关存活；能读取登录态时附带 `client_version`、`client_os`、`client_type` |
| GET | `/v1/models` | OpenAI 模型目录。带 `anthropic-version` 请求头时返回 Anthropic 模型目录 |
| GET | `/v1/models?format=codex` | Codex 可加载的模型目录 |
| POST | `/v1/chat/completions` | OpenAI Chat Completions |
| POST | `/v1/responses` | OpenAI Responses |
| POST | `/v1/messages` | Anthropic Messages |
| POST | `/v1/messages/count_tokens` | 估算 Anthropic 请求的输入 token 数 |
| POST | `/v1/images/generations` | OpenAI 生图（JSON） |
| POST | `/v1/images/edits` | OpenAI 图生图（JSON 或 multipart） |
| POST | `/v1/videos` | OpenAI Sora 风格创建视频任务（JSON 或 multipart） |
| GET | `/v1/videos/{id}` | 查询视频任务（OpenAI 状态映射） |
| GET | `/v1/videos/{id}/content` | 下载成片（支持 Range；`?redirect=1` 返回 302） |
| GET | `/v1/videos` | 列出本进程创建或查询过的视频任务 |
| POST | `/v1/video/generations` | TeleAgent 原生视频提交透传 |
| GET | `/v1/video/tasks/{id}` | TeleAgent 原生任务查询透传 |

对话示例：

```bash
curl http://127.0.0.1:8787/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"chat-pro","stream":true,"messages":[{"role":"user","content":"Reply with pong only."}]}'
```

支持 `messages`、文本数组、`tools`、`tool_choice`、`tool_calls` 和工具结果回传。`chat-pro` 实测不支持温度、推理和附件，但支持工具调用。可用模型为 `chat-pro`、`chat-flagship`、`chat-flash`。

三种对话入口均支持 JSON 和 SSE 响应，以及客户端工具定义、调用参数和结果回传。Responses 支持 Codex 的命名空间 MCP 函数，客户端负责执行工具，并在下一次请求的 `input` 中发回完整历史和工具结果。令牌估算用于 Claude Code 的上下文管理，实际用量来自上游。

## 图片与视频

TeleAgent 3.3.0 / 3.4.0-rc.1 的模型目录只列出对话模型，但客户端内部还提供生图和生视频能力。网关额外暴露两个模型，并反代官方客户端使用的上游接口：

| 模型 | 上游接口 | 说明 |
|---|---|---|
| `image-generation-pro` | `POST /superCowork/sapi/api/v1/images/generations` | 文生图、图生图，默认模型；`gpt-image-1`、`dall-e-3` 等 OpenAI 模型名会自动映射到它 |
| `video-generation-pro` | `POST /superCowork/sapi/api/v1/video/generations`、`GET /superCowork/sapi/api/v1/video/tasks/{id}` | 视频任务提交与查询；当前服务端实际使用 `doubao-seedance-2-5` |

标准 OpenAI `/v1/models` 会额外返回这两个模型；Anthropic 与 Codex 模型目录保持纯对话模型。两个模型与对话请求使用同一套 `superagent-auth-v1` 签名头，并补齐官方 Go 运行时的 `X-Request-ID`、`X-TeleAI-Upstream-Request-ID` 与 UA。

### 生图

`POST /v1/images/generations` 接受 OpenAI 常见字段，并映射为 TeleAgent 官方请求：

| 字段 | 说明 |
|---|---|
| `prompt` | 必填，图片描述或编辑指令 |
| `model` | 默认 `image-generation-pro`；非 `image-generation*` 名称（如 `gpt-image-1`）自动映射 |
| `size` | `1K`/`1.5K`/`2K`（对应 1024/1536/2048 方形）或 `WxH`；默认 `2048x2048`；总像素 921600–4624220，宽高比 1/16–16 |
| `seed` | 默认 `-1`（随机）；`n > 1` 且 `seed >= 0` 时逐张递增 |
| `response_format` | `b64_json`（默认）或 `url` |
| `n` | 1–10，默认 1；网关逐次调用上游并合并 `data` 与 `usage` |
| `watermark` | 默认 `false` |
| `image` / `images` / `image_url` / `input_reference` | 参考图 1–10 张；支持 data URL、HTTP URL、本地文件路径和裸 base64 |
| `guidance_scale` | 可选，原样透传 |
| `stream` | 默认 `false`；为 `true` 且 `n=1` 时透传上游响应 |

`POST /v1/images/edits` 与生图共享字段，必须提供参考图：JSON 使用 `image` 数组，或使用 `multipart/form-data` 的 `image` 文件字段。参考图会转换为 `data:image/...;base64,...` 发送；不传 `size` 时由上游按参考图推导。

```bash
curl http://127.0.0.1:8787/v1/images/generations \
  -H 'Content-Type: application/json' \
  -d '{"model":"image-generation-pro","prompt":"A red apple on a white table","size":"1024x1024"}'

curl http://127.0.0.1:8787/v1/images/edits \
  -F 'prompt=Change the background to a starry night' \
  -F 'image=@input.png' \
  -F 'size=1024x1024'
```

### 视频

`POST /v1/videos` 同时接受 OpenAI Sora 风格字段和 TeleAgent 原生字段：

| 字段 | 说明 |
|---|---|
| `prompt` | 必填，最多 16000 字节 |
| `model` | 响应中回显；默认 `video-generation-pro`（不改变上游模型） |
| `seconds` / `duration` | 4–30 秒，默认 5；`seconds` 支持字符串或数字 |
| `size` | 例如 `1280x720`、`720x1280`、`1024x1024`；用于推导 `ratio` 与 `resolution` |
| `ratio` | `16:9`、`4:3`、`1:1`、`3:4`、`9:16`、`21:9`、`adaptive`；未传时由 `size` 推导，首尾帧任务默认 `adaptive`，其余默认 `9:16` |
| `resolution` | `480p`、`720p`（默认）、`1080p`；未传时由 `size` 推导 |
| `task_type` | `t2v`、`i2v_first`、`i2v_first_last`、`omni_reference`；省略时按图片数量自动推断 |
| `generate_audio` | 默认 `true`（有声） |
| `watermark` | 默认 `false` |
| `image_materials` / `images` / `image_url` / `input_reference` | 图片素材；元素可以是 data URL、HTTP URL、本地路径、裸 base64，或 `{url/path, role}` 对象 |
| `first_frame` / `last_frame` | 首帧 / 尾帧快捷字段（也支持 multipart 文件） |
| `materials` | 原生结构：`{images, videos, audios}`；视频/音频素材为 `material://<id>` 或裸 ID |

图片数量上限 30，音频素材上限 10。`omni_reference` 至少需要一项参考素材；`t2v` 不接受图片。`POST /v1/videos` 的 multipart 支持 `input_reference`、`image` 等文件字段。

任务状态映射：上游 `queued/preparing/submitted` → OpenAI `queued`，`running/checking` → `in_progress`，`succeeded` → `completed`，`failed/blocked/expired/delivery_failed` → `failed`，`cancelled` → `cancelled`。响应同时保留 `teleagent_status`、`video_url`、`usage`；失败时给出 `error`。

```bash
curl http://127.0.0.1:8787/v1/videos \
  -H 'Content-Type: application/json' \
  -d '{"model":"video-generation-pro","prompt":"A sunflower field in a gentle breeze","seconds":"5","size":"1280x720"}'

curl http://127.0.0.1:8787/v1/videos/<task_id>
curl -o video.mp4 http://127.0.0.1:8787/v1/videos/<task_id>/content
```

需要完全透传 TeleAgent 原生结构时可使用 `POST /v1/video/generations` 与 `GET /v1/video/tasks/{id}`，返回值与上游网关一致（`{code, message, data}`）。视频成片下载支持 `Range`；添加 `?redirect=1` 可直接 302 到带签名的临时地址。

## Claude Code

网关启动后，在希望使用 Claude Code 的目录运行：

```bash
claude --settings '{"env":{"ANTHROPIC_BASE_URL":"http://127.0.0.1:8787","ANTHROPIC_AUTH_TOKEN":"local","CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY":"1"}}' \
  --model teleagent-anthropic/chat-pro
```

`/model` 会从网关发现模型。Anthropic 目录为模型加上 `teleagent-anthropic/` 前缀，以匹配 Claude Code 的发现规则。网关把这些 ID 映射到原始 TeleAgent 模型。也可以直接用 `--model chat-pro`。[`/model` 发现规则](https://code.claude.com/docs/en/llm-gateway-protocol#model-discovery)

## Codex

获取模型目录，并在启动时将它交给 Codex 的 `model_catalog_json`。[Codex 配置参考](https://learn.chatgpt.com/docs/config-file/config-reference)

```bash
catalog="$HOME/.codex/teleagent-models.json"
mkdir -p "$(dirname "$catalog")"
curl -fsS 'http://127.0.0.1:8787/v1/models?format=codex' -o "$catalog" &&
  TELEAGENT_API_KEY=local codex -m chat-pro \
    -c "model_catalog_json=\"$catalog\"" \
    -c 'model_provider="teleagent"' \
    -c 'model_providers.teleagent.name="TeleAgent"' \
    -c 'model_providers.teleagent.base_url="http://127.0.0.1:8787/v1"' \
    -c 'model_providers.teleagent.wire_api="responses"' \
    -c 'model_providers.teleagent.env_key="TELEAGENT_API_KEY"'
```

Claude Code 和 Codex 示例中的 `local` 是客户端占位值。上游认证由网关读取本机 TeleAgent 登录态完成。

## 上游

```text
POST https://agent.teleai.com.cn/superCowork/sapi/api/v1/chat/completions
Accept: text/event-stream
Content-Type: application/json
```

模型目录：

```text
GET /superCowork/sapi/api/v1/model-options?language=zh-CN
```

上游成功响应是 SSE。Chat Completions 流式请求直接转发 `data:` 和 `[DONE]`。其他请求由网关读取 SSE，按索引合并工具调用增量，并生成对应协议的事件或 JSON。

## 安全边界

- 只监听 `127.0.0.1` 或 `localhost`。
- 不代发短信、不复现 `open.e.189.cn` 登录。
- 内置占位 Bearer 是客户端公共占位值，不是账号令牌；真实账号凭据仍只来自本机登录态。
- 凭据只留在用户本机。
- 对话请求体上限为 8 MiB；图片/视频请求体上限为 32 MiB。

协议和验证细节见 `ANALYSIS.md`；TeleAgent 3.4.0-rc.1 抓包与防封优化见 `TELEAGENT_3.4.0_ANTI_BAN_REPORT.md`；3.3.0 基线见 `TELEAGENT_3.3.0_ANTI_BAN_REPORT.md`。
