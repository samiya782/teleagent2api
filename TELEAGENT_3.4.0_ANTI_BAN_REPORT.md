# TeleAgent 3.4.0-rc.1 逆向、抓包与反代防封优化报告

测试日期：2026-12-27  
测试对象：Windows TeleAgent 3.4.0-rc.1、WSL TeleAgent 3.3.0、teleagent2api 当前源码  
工具：Burp Suite / Proxifier 配置核对、Wireshark `dumpcap` + TShark 4.2.2、客户端 `llm_tap`、Go pclntab 符号恢复、`objdump`、PowerShell UI 自动化、GitHub 开源项目源码审阅

---

## 一、结论摘要

1. Windows TeleAgent 已升级到 **3.4.0-rc.1**。`TeleAgent.exe` 仍由 **Go 1.26.5** 构建，`ais.exe` 仍为 Go 1.26.0；两者 `DefaultGODEBUG` 与 3.3.0 一致。
2. 3.4.0-rc.1 的模型请求头集合与 3.3.0 **完全一致**（34 个头上报），唯一变化是版本字段变为 `3.4.0-rc.1`；签名算法、UA、设备/安装 ID、路由与转发头均未变化。
3. 3.4.0-rc.1 的请求 ID 已经通过真实 `llm_tap` 确认：
   - `X-Request-Id`、`X-Superagent-Forward-Task-Id`：UUIDv7；
   - `X-Message-Id`：`msg_` + UUIDv7；
   - `X-Teleai-Query-Id`：`q_` + UUIDv7；
   - `X-Nonce` / `X-Superagent-Nonce`：UUIDv4；
   - `X-Session-Id` / `X-Teleai-Root-Session-Id`：`ses_` + 12 位 hex + 14 位 base62（共 30 字符）。
   - 之前反代使用的 26 字符 ULID 和 22 字符会话 ID 均与官方不一致。
4. 官方请求体经过 `openai.ChatCompletionRequest` 序列化后再由 `jsonpatch.MergePatch` 合并 extra fields（含 `tool_stream`），最终 JSON 对象键是**递归按字典序排序**的；之前反代的嵌套对象没有统一排序。
5. 官方 3.4.0 模型运行时与 Windows 反代的 TLS ClientHello **实测完全一致**：
   - JA3：`20b279993ae2e137e62b9647c6d768fb`
   - JA4：`t13d131100_f57a46bbacb6_ab7e3b40a677`
   - ALPN：无
6. 旧账号封禁前后，反代存在以下高风险差异：`desktopAppVersion` 无法解析 `3.4.0-rc.1` 而回退为 `3.3.0`；ID 使用 ULID；会话 ID 长度错误；嵌套字段未排序；模型目录/令牌续期额外走 Go 默认控制面；缺少 429/5xx 退避和熔断。
7. 本轮已完成修复并加固：动态版本识别（含预发布）、UUIDv7/会话格式、递归 JSON 排序、本地 `model-catalog.json`、上游并发/RPM 限流、指数退避 + `Retry-After`、401 凭据重载、封禁不重试、刷新 UA/HTTP2 对齐、健康检查版本诊断。
8. 新账号 `2136790929750724608` 在 WSL 与 Windows 上分别实测通过：
   - WSL `/health`：`client_version=3.3.0`，`client_os=linux`；
   - Windows exe `/health`：`client_version=3.4.0-rc.1`，`client_os=windows`；
   - 两端各成功返回一次 `PONG`，未出现封禁。

---

## 二、3.4.0-rc.1 客户端拆解与抓包

### 2.1 构建信息

Windows 运行目录：

```text
C:\Users\HP\.local\share\TeleAgent\runtimes\super-agent-code\bin\TeleAgent.exe
C:\Users\HP\.local\share\TeleAgent\runtimes\ais\bin\ais.exe
```

构建与版本信息：

| 项 | 3.4.0-rc.1 Windows |
|---|---|
| Electron | 43.1.0 |
| Chromium | 150.0.7871.47 |
| `super-agent-code` | `v3.4.0-rc.1-release-v3-4-0-20261223181221` |
| `TeleAgent.exe` 编译器 | Go 1.26.5（2026-07-07） |
| `TeleAgent.exe` DefaultGODEBUG | `cryptocustomrand=1,tlssecpmlkem=0,urlstrictcolons=0` |
| `ais.exe` 编译器 | Go 1.26.0 |
| `ais.exe` DefaultGODEBUG | `cryptocustomrand=1,tlssecpmlkem=0,urlstrictcolons=0` |
| 应用版本 | `3.4.0-rc.1`（来自 Electron `app.getVersion()` / `SUPER_AGENT_APP_VERSION`） |

3.3.0 与 3.4.0 的 `NewSuperAgentTransport`、`GatewaySigner.Sign`、`SuperAgentTransport.RoundTrip`、`modelheaders.Build` 函数规模与关键常量一致；`modelheaders.Build` 仍只在非 Anthropic provider 上补 `User-Agent: super-agent/1.0`，并设置 `X-Session-ID`、`X-Message-ID`。

### 2.2 真实请求（Windows 3.4.0-rc.1）

抓包方式：在 3.4.0 实际读取的用户数据目录写入 `debug.conf`：

```text
C:\Users\HP\.local\share\TeleAgent\users\v1_public_2136790929750724608\debug.conf
llm_tap_switch=on
llm_tap_path=C:\Users\HP\teleagent-tap
```

重启客户端后，在 GUI 发送：

```text
Reply with PONG only. Do not use tools.
```

得到 `req_01a2b796-01d6-7908-97ee-05af476f4e79`，内含标题生成与 `agent_loop` 两个模型请求。`agent_loop` 请求（`20261227-205951.357_00002`）关键结果：

```text
POST /superCowork/sapi/api/v1/chat/completions
Accept: text/event-stream
Authorization: Bearer sk-qvp4m6h9g20uM6PgYP7E
Cache-Control: no-cache
Connection: keep-alive
Content-Type: application/json
User-Agent: super-agent/1.0
X-App-Version: 3.4.0-rc.1
X-Device-Os: Windows
X-Device-Os-Version: 10.0.26200
X-Route-Target: ops-gateway
X-Teleai-Client-Type: desktop
X-Teleai-Run-Unit-Type: agent_loop
X-Teleai-Upstream-Request-Id: <uuid-v4>
X-Superagent-Sign-Version: v1
X-Superagent-Forward-Control-Client-Type: desktop
X-Superagent-Forward-Control-Client-Version: 3.4.0-rc.1
X-Superagent-Forward-Control-Device-Os: windows
X-Superagent-Forward-Experience-Improvement: true
```

请求体（`llm_tap` 重新序列化后的键序）为字典序：

```json
{"messages":[...],"model":"chat-pro","stream":true,"stream_options":{"include_usage":true},"tool_choice":"auto","tool_stream":true,"tools":[...]}
```

其中 `messages` 为 2 条（system + user），`tools` 为 91 个官方工具；实际响应为 `chat-pro` 的 PONG SSE，包含 `:T` 心跳注释、`usage` 和 `[DONE]`。

同一批请求中的 `title_generation` 请求使用 `model: chat-nano`，请求体只有 `messages/model/temperature/tool_stream`，没有 `stream`/`stream_options`/`tool_choice`；说明官方客户端按调用类型发送不同头/体，反代应继续以 `agent_loop` 为主画像。

### 2.3 3.4.0 与 3.3.0 差异对照

| 维度 | Windows 3.3.0 | Windows 3.4.0-rc.1 | 结论 |
|---|---|---|---|
| Go 编译器 | 1.26.5 | 1.26.5 | 相同 |
| DefaultGODEBUG | 三项 | 三项 | 相同 |
| 请求头集合 | 34 个 | 34 个 | 相同 |
| `X-App-Version` | `3.3.0` | `3.4.0-rc.1` | **必须动态读取** |
| `X-Superagent-Forward-Control-Client-Version` | `3.3.0` | `3.4.0-rc.1` | **必须动态读取** |
| `X-Request-Id` | UUIDv7 | UUIDv7 | 相同 |
| `X-Message-Id` | `msg_` + UUIDv7 | `msg_` + UUIDv7 | 相同 |
| `X-Teleai-Query-Id` | `q_` + UUIDv7 | `q_` + UUIDv7 | 相同 |
| `X-Session-Id` | `ses_` + 26 字符 | `ses_` + 26 字符 | 相同 |
| `agent_loop` 请求体 | 字典序、91 tools | 字典序、91 tools | 相同 |

### 2.4 TLS 指纹实测

使用 Windows `dumpcap.exe` 在 Npcap Loopback 抓取 `127.0.0.1:7890`，TShark 4.2.2 解析（完整输出见 `evidence/win340_tls_fingerprint.txt`）：

| 流量 | SNI | JA3 | JA4 | ALPN |
|---|---|---|---|---|
| 官方 3.4.0 Go 运行时模型请求（frame 372） | `agent.teleai.com.cn` | `20b279993ae2e137e62b9647c6d768fb` | `t13d131100_f57a46bbacb6_ab7e3b40a677` | 无 |
| Windows teleagent2api 模型请求（frame 159） | `agent.teleai.com.cn` | `20b279993ae2e137e62b9647c6d768fb` | `t13d131100_f57a46bbacb6_ab7e3b40a677` | 无 |
| 官方 Electron/Chromium 控制面（frame 304） | `agent.teleai.com.cn` | `e69402f870ecf542b4f017b0ed32936a` | `t13d1312h2_f57a46bbacb6_ab7e3b40a677` | `h2,http/1.1` |

说明：

- Windows Go 运行时的 JA4 尾段是 `ab7e3b40a677`；WSL/Linux 3.3.0 样本的尾段为 `e5728521abd4`。JA3 两者相同，差异来自平台签名算法列表；反代只需按平台编译同一 Go 版本即可对齐。
- Electron 控制面与 Go 业务面指纹明显不同；模型目录、令牌续期等控制面请求不应冒充 Go 业务面，反之亦然。

---

## 三、旧账号封禁原因分析

旧账号 `2136001155675639808` 在 2026-12-25 22:20–22:23 的对话请求中已出现：

```json
{"code":40109,"message":"current user is banned"}
```

22:45 用 3.4.0-rc.1 新客户端重试时，`ais` 在 `SendMessage` 阶段直接返回 `ACCOUNT_BANNED`，会话创建后立即删除，模型请求未发出。因此本次必须换新账号才能重新抓包。

结合代码与真实抓包，旧反代存在以下会暴露“非官方客户端”的高风险差异：

1. **版本回退（最高风险）**：原 `desktopAppVersion` 用 `strings.Split(version, ".")` 且要求每段纯数字，`3.4.0-rc.1` 会被判定为 4 段/含非数字，直接回退到 `appVersion = "3.3.0"`。在 3.4.0-rc.1 客户端登录态下，反代实际发送 `X-App-Version: 3.3.0`、`X-Superagent-Forward-Control-Client-Version: 3.3.0`，签名版本也使用 `3.3.0`，与客户端真实版本不一致。
2. **请求 ID 格式错误**：官方 3.3.0/3.4.0 均使用 UUIDv7；旧反代使用 26 字符 ULID，且 `X-Message-Id`/`X-Teleai-Query-Id` 前缀拼接在 ULID 上。
3. **会话 ID 长度错误**：官方 `ses_` 后为 26 字符（12 hex + 14 base62，总长 30）；旧反代为 22 字符。
4. **嵌套 JSON 字段顺序不一致**：官方使用 `jsonpatch.MergePatch` 合并 extra fields，合并结果递归按键排序；旧反代只有顶层 map 排序，`content` 数组、`tool_calls`、`tools` 等嵌套 struct/raw 字段顺序可能与官方不同。
5. **控制面 UA/传输不匹配**：模型目录原本每次都打上游 `model-options`，且使用 Go 默认 `Go-http-client/1.1` 或错误的 HTTP 版本；令牌续期由 Electron/Chromium 负责，旧反代却用 Go 默认客户端（UA `Go-http-client/1.1`）直接续期。
6. **缺少限流、退避与封禁判定**：旧反代无全局并发/RPM 限制，无 429/5xx 重试退避，401 不重读凭据，且可能把带封禁语义的 401 当成可重试错误，增加上游压力。
7. **会话未按账号隔离**：旧 `sessionIDForBody` 只按 prompt 内容哈希，未带账号/设备维度，同一 prompt 在多账号/多设备上会碰撞。

> 注：现有证据可以确认上述差异存在，但无法把封禁归因到单一检查点。按防封优先级，版本、TLS、头集合、ID/会话和请求体形态应首先保持一致，其次才是节奏与重试。

---

## 四、开源反代项目防封策略调研

本轮实际拉取并审阅了以下项目的源码/文档：

| 项目 | 参考实现 | 本轮借鉴 |
|---|---|---|
| CLIProxyAPI | `router-for-me/CLIProxyAPI`：Antigravity 平台/版本 UA 对齐、模型配额与冷却注册表、按账号/模型 suspend | 平台 profile 与版本一致；配额/冷却状态化 |
| claude-oauth-proxy | `kobie3717/claude-oauth-proxy`：`anti-ban.mjs` 的人类节奏、分钟/小时/日配额、突发会话、熔断器、错误后延迟、流式常开 | 可配置 RPM/并发/最小间隔；连续失败熔断 |
| codex-proxy | `icebear0828/codex-proxy`：每账号独立 `x-codex-installation-id`、session affinity、`rate_limit_backoff_seconds`、流式 idle watchdog、`policy_guard`（内容策略拒绝不重试，避免重试升级封号） | 每账号沿用本机设备/安装 ID；会话亲和；封禁/策略错误不重试 |
| 9router | `decolua/9router`：按账号+模型的冷却锁、backoff level、`Retry-After`/`resetAt` 精确冷却、quota 耗尽跳过 | 429 全局短冷却与 `Retry-After` 处理 |

参考链接：

- https://github.com/router-for-me/CLIProxyAPI
- https://github.com/kobie3717/claude-oauth-proxy/blob/main/anti-ban.mjs
- https://github.com/icebear0828/codex-proxy
- https://github.com/decolua/9router

迁移到 TeleAgent 时做了取舍：TeleAgent 官方客户端本身就是高频 agent loop，因此没有采用 claude-oauth-proxy 的秒级随机等待作为默认值，而是保留可配置的 `TELEAGENT_MIN_INTERVAL_MS`，默认以并发/RPM 平滑突发；同时吸收 codex-proxy 的“政策/封禁不重试”和 9router 的 `Retry-After` 冷却。

---

## 五、本轮代码优化

| 文件 | 变更 |
|---|---|
| `appversion.go` | 新增版本识别：支持 `3.4.0-rc.1` 等预发布/构建后缀；按 `TELEAGENT_APP_VERSION` / `SUPER_AGENT_APP_VERSION` → `runtimes/.version.json` → `instance-marker.json` → `updater.json` 顺序解析 |
| `credentials.go` | 每个桌面登录态记录 `DataDir`；`desktopAppVersion` 改为调用统一版本检测 |
| `main.go` | 请求/消息/任务 ID 改用 UUIDv7；会话 ID 改为 `ses_`+26 字符并按账号/设备作用域派生；`buildUpstreamBody` 递归排序 JSON 并强制 `stream_options.include_usage=true`；`X-Route-Target` 可由环境配置读取；`/health` 返回客户端版本/OS/类型；接入上游重试/限流 |
| `antiban.go` | 新增上游保护：全局并发信号量、RPM 令牌桶、可选最小间隔、429/5xx/网络错误指数退避、`Retry-After`、连续失败熔断、401 重载凭据、封禁 40109/banned 不重试 |
| `api.go` / `catalog.go` | `/v1/models` 优先读取官方客户端 `model-catalog.json`，避免额外上游模型目录请求；保留 `model-options` 回退；错误响应透传 `Retry-After` |
| `completion.go` / `media.go` | 模型/兼容接口与媒体接口接入统一的 `load` 重载与上游重试/限流；媒体请求改用 UUIDv7/30 字符会话 |
| `refresh.go` | 续期客户端启用 HTTP/2 + Chromium 风格 UA（Chrome 150.0.0.0）与 `Accept: */*`；保持每日一次续期日程 |
| `compat_test.go` / `antiban_test.go` / `catalog_test.go` / `auth_provider_test.go` | 新增版本解析、UUIDv7/会话格式、34 头集合、递归 JSON 顺序、429 重试、封禁不重试、401 重载、并发上限、本地目录等回归测试 |

默认防封参数（均可用环境变量覆盖）：

```text
TELEAGENT_MAX_CONCURRENCY=24
TELEAGENT_RPM=180
TELEAGENT_RPM_BURST=60
TELEAGENT_MIN_INTERVAL_MS=0
TELEAGENT_RETRY_MAX=2
TELEAGENT_RETRY_BASE_MS=400
TELEAGENT_RETRY_MAX_MS=8000
TELEAGENT_RETRY_AFTER_MAX_MS=60000
TELEAGENT_CIRCUIT_THRESHOLD=5
TELEAGENT_CIRCUIT_COOLDOWN_MS=3000
```

---

## 六、验证结果

### 6.1 自动检查

```text
go test -count=1 ./...        PASS
go test -race -count=1 ./...  PASS
go vet ./...                  PASS
```

### 6.2 真实账号联调

新账号：`2136790929750724608`，Windows 与 WSL 均已登录。

WSL 网关：

```json
{"client_os":"linux","client_type":"desktop","client_version":"3.3.0","status":"ok"}
```

- `GET /v1/models` 返回 9 个模型（7 个对话 + `image-generation-pro`/`video-generation-pro`），来自本地 `model-catalog.json`。
- `POST /v1/chat/completions`（`chat-pro`，非流式）返回 `PONG`，`finish_reason=stop`。

Windows `teleagent2api.exe`（用 `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 GOTOOLCHAIN=go1.26.5` 交叉编译）：

```json
{"client_os":"windows","client_type":"desktop","client_version":"3.4.0-rc.1","status":"ok"}
```

- 成功用当前 Windows 用户 DPAPI 解开新账号 `safe_storage` 令牌；
- 本地模型目录返回 9 个模型；
- `POST /v1/chat/completions` 返回 `PONG`，验证 3.4.0-rc.1 版本号、签名与上游兼容。

### 6.3 TLS 复验

- 官方 Windows 3.4.0 模型请求与 Windows 网关的 JA3/JA4/ALPN **完全一致**（见 2.4 表）。
- 证据留存：`evidence/win340-official-tls.pcapng`、`evidence/win340-gateway-tls.pcapng`、`evidence/win340_tls_fingerprint.txt`。

### 6.4 构建产物

```text
teleagent2api      SHA-256: f264cf071bd945e0291a870f89274826edfadd99c4f8283b62c959ec3f3085f1
teleagent2api.exe  SHA-256: bbaad757c78225552fef17ceb0da806767eca4d4e46c51d9408b6fcf42623d9b
```

---

## 七、残留风险与建议

1. **官方 91 工具/系统提示词仍是差异**：官方 `agent_loop` 请求带 91 个内置工具和官方 system prompt；反代只使用外部客户端传入的 tools/messages。若后续上游把工具定义也纳入账号行为指纹，建议增加“注入官方工具/系统提示”的可选 `TELEAGENT_OFFICIAL_PROFILE=1` 模式。
2. **令牌续期仍非 Chromium TLS**：官方续期在 Electron 侧完成，Chromium JA3 与 Go TLS 天然不同。当前策略是共享 `renewal-schedule.json`，官方客户端当天已续期时网关跳过；只有无桌面客户端时才由网关续期。可继续通过 `TELEAGENT_REFRESH=0` 让官方客户端独占续期，或用 `TELEAGENT_WEB_USER_AGENT` 覆盖 UA。
3. **本地模型目录可能过时**：网关优先使用 `model-catalog.json`，减少控制面请求；如官方新增模型而客户端未刷新，可删除/重命名该文件让网关回退到 `model-options`。
4. **多账号/多出口**：当前默认读取 `current-owner.json` 对应当前账号；建议一个账号绑定一个稳定出口 IP 与设备目录，不要在多个账号间共享 `installId`/`deviceId`。
5. **风控更严格的阶段**：可降低 `TELEAGENT_RPM`（例如 90–120）、并发（例如 12）并打开 `TELEAGENT_MIN_INTERVAL_MS=80`；正常 3 任务并发仍可保持。
6. **媒体接口**：本轮完成了 3.4.0 版本传递与 ID/会话格式修正，未重新消耗积分验证生图/生视频；如后续上游媒体协议变化，按 3.3.0 的报告方法重新抓 `images/generations` 与 `video/generations`。

---

## 八、证据索引

- `evidence/win340_request.sanitized.json`：3.4.0-rc.1 `agent_loop` 完整请求（token/签名/installId 脱敏）
- `evidence/win340_tls_fingerprint.txt`：官方 Go、Electron、反代三方 TLS 指纹对照
- `evidence/win340-official-tls.pcapng`：官方 Windows 3.4.0 客户端 loopback 抓包
- `evidence/win340-gateway-tls.pcapng`：Windows teleagent2api loopback 抓包
- `evidence/win330_request.sanitized.json`、`evidence/win330_observed_headers.txt`：3.3.0 基线
- `TELEAGENT_3.3.0_ANTI_BAN_REPORT.md`：3.3.0 逆向与历史防封基线
- `TRAFFIC_COMPARISON_REPORT.md`：早期双平台流量对照
