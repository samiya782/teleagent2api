# teleagent2api

把本机已经登录的 TeleAgent 3.3.0 转成只监听本机的 OpenAI 和 Anthropic 兼容网关。

它不实现天翼账号登录，也不接收手机号或验证码。程序只读取当前平台上 TeleAgent 已保存的登录状态，并代发官方模型请求。

## 当前状态

| 平台 | 零配置 | 实测 |
|---|---|---|
| Linux / WSL | 可以。读取 `local-key` 与 `token.json` | 3.3.0 模型目录、流式/非流式对话、Anthropic Messages、Responses、工具调用及工具结果回传通过 |
| Windows | 可以。`scheme=safe_storage` 用当前用户的 DPAPI 解开 `Local State` 里的 `os_crypt` 密钥，再解 `v10` 密文 | 3.3.0 原生进程实测 `health`、模型目录、Chat Completions、Anthropic Messages、Responses 与工具调用通过；无环境变量时自动继承 Windows 系统代理 |
| 网页 | 桌面 `token.json` 不存在或已过期时，读取 TeleAgent 与 Chrome / Edge 里的 `operationToken` 或 `x-token` | 桌面程序里的这枚 Cookie 与桌面 JWT 是同一枚。浏览器里过期的 Cookie 不会拿来签名 |

## 运行

### 客户端流量对齐

网关按 TeleAgent 3.3.0 运行时的真实请求构造上游请求：

- 使用官方 Go 运行时的 HTTP/1.1 出站（无 ALPN），以 Go 1.26.5 构建并设置 `tlsmlkem=1`、`tlssecpmlkem=0`，ClientHello JA3 与官方任务运行时一致。
- 动态读取 `updater.json` 的稳定版本号作为 `X-App-Version` 和转发控制版本，不再固定为旧版本。
- 补齐 `User-Agent: super-agent/1.0`、内置占位 `Authorization`、`X-Route-Target: ops-gateway`、`X-Device-Os-Version`、`X-Teleai-*`、`X-Superagent-Forward-*`、ULID 请求/消息/任务 ID、会话 ID 和同一枚 UUID nonce/timestamp。
- 请求体保留文本消息为字符串，并按官方格式发送 `tool_stream: true`、`stream_options.include_usage` 和默认 `tool_choice: auto`。
- Windows 未显式设置代理环境变量时，读取当前用户的系统代理配置，使反代与官方客户端走同一出口。
- 本机 API 监听同时支持 HTTP/1.1 与 h2c（HTTP/2 明文多路复用）；认证缓存走无锁读快路径，上游连接池按并发流式请求放大。

### 启动

要求本机 TeleAgent 已登录。只允许监听回环地址。

Windows 可直接运行仓库中的 `teleagent2api.exe`，不需要安装 Go、Python 或 PowerShell：

```powershell
$env:TELEAGENT_REFRESH = '0'  # 手动测试时关闭自动续期
.\teleagent2api.exe -addr 127.0.0.1:8787
```

Windows 版本使用当前用户的 DPAPI 原生解密登录态，按 `current-owner.json` 选择当前账号，并缓存已解密的凭据。Token 文件变化后立即重载；账号和客户端版本每 5 分钟复查。`updater.json` 中有稳定版本号时，用它作为请求签名中的客户端版本。续期写回使用 Windows 原生替换操作。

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
| GET | `/health` | 网关存活 |
| GET | `/v1/models` | OpenAI 模型目录。带 `anthropic-version` 请求头时返回 Anthropic 模型目录 |
| GET | `/v1/models?format=codex` | Codex 可加载的模型目录 |
| POST | `/v1/chat/completions` | OpenAI Chat Completions |
| POST | `/v1/responses` | OpenAI Responses |
| POST | `/v1/messages` | Anthropic Messages |
| POST | `/v1/messages/count_tokens` | 估算 Anthropic 请求的输入 token 数 |

对话示例：

```bash
curl http://127.0.0.1:8787/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"chat-pro","stream":true,"messages":[{"role":"user","content":"Reply with pong only."}]}'
```

支持 `messages`、文本数组、`tools`、`tool_choice`、`tool_calls` 和工具结果回传。`chat-pro` 实测不支持温度、推理和附件，但支持工具调用。可用模型为 `chat-pro`、`chat-flagship`、`chat-flash`。

三种对话入口均支持 JSON 和 SSE 响应，以及客户端工具定义、调用参数和结果回传。Responses 支持 Codex 的命名空间 MCP 函数，客户端负责执行工具，并在下一次请求的 `input` 中发回完整历史和工具结果。令牌估算用于 Claude Code 的上下文管理，实际用量来自上游。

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
- 请求体上限为 8 MiB。

协议和验证细节见 `ANALYSIS.md`。
