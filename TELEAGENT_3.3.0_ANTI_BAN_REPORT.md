# TeleAgent 3.3.0 实测、反代流量对照与防封优化报告

测试日期：2026-12-25（Windows 11 10.0.26200 / WSL2 Ubuntu 24.04）  
测试对象：Windows TeleAgent 3.3.0、Linux/WSL TeleAgent 3.3.0、teleagent2api 当前源码  
抓包/逆向工具：Burp Suite Professional 2026.11.1、Proxifier 4.14、Wireshark 5.0.1 / TShark 4.2.2、客户端内置 `llm_tap`、`objdump`、`GoReSym`、Go pclntab 符号恢复、Go 1.26.5 工具链

---

## 一、结论摘要

1. Windows 侧已确认运行 TeleAgent **3.3.0**，模型运行时为 `super-agent-code`，构建自 **Go 1.26.5**；`ais` 为 Go 1.26.0。客户端真实请求已经完整记录，包括官方 91 个工具定义、请求头、SSE 响应和时序。
2. 3.3.0 的模型请求已经与 3.0.0-rc.1 有显著差异：`X-App-Version` 为 `3.3.0`，正文包含 `tool_stream: true`、`stream_options.include_usage`、`tool_choice: auto`，文本 `content` 为字符串，并且新增了一组路由、会话、任务和设备转发头。
3. 官方 Go 运行时的模型请求链路是 **HTTP/1.1、无 ALPN**：静态拆解 `NewSuperAgentTransport` 可见 `TLSNextProto` 被设为空 map，`ForceAttemptHTTP2=false`，并显式保留 `Connection: keep-alive`。Electron/Chromium 后台流量则是 HTTP/2 + ALPN `h2,http/1.1`。
4. 修正前，反代默认 Go Transport 会协商 HTTP/2，ClientHello 与官方任务运行时不一致；修正后，以 Go 1.26.5 构建、关闭 HTTP/2、设置 `tlsmlkem=1` 与 `tlssecpmlkem=0`，反代 ClientHello 的 JA3 为 `20b279993ae2e137e62b9647c6d768fb`，与既有官方 Linux/WSL 运行时样本完全一致；JA4 为 `t13d131100_f57a46bbacb6_e5728521abd4`，与官方 WSL 样本一致。
5. 反代已按官方运行时补齐请求头、路由头、会话/任务/消息 ID、Bearer 占位值、请求体字段和文本消息序列化方式；Windows 下还会自动继承系统代理，避免反代与官方客户端走不同出口。
6. 反代仍保留协议转换器的本质差异：官方请求带有 TeleAgent 自己的系统提示词、91 个工具和任务状态；反代转发的是外部 OpenAI/Anthropic/Responses 客户端提供的内容。这是业务层差异，不可能被完全消除，但协议层和传输层差异已大幅缩小。
7. Exa 调研显示，Antigravity、Claude、Codex 等客户端的防封重点已经从“只改 User-Agent”升级为多层一致性：TLS/JA3、请求头顺序、正文字段顺序、版本一致性、设备/会话稳定、OAuth 与业务阶段一致、请求节奏、出口 IP、配额与重试。

---

## 二、环境、操作与证据链

### 2.1 测试环境

| 项 | 实测值 |
|---|---|
| Windows | Windows 11 专业版，`10.0.26200` |
| Windows TeleAgent | 3.3.0，安装目录 `D:\Program Files\TeleAgent` |
| Windows 模型运行时 | `super-agent-code/bin/TeleAgent.exe`，Go 1.26.5 |
| Windows ais | `runtimes/ais/bin/ais.exe`，Go 1.26.0 |
| WSL | Ubuntu 24.04.5，内核 `6.18.58.1-microsoft-standard-WSL2` |
| Linux TeleAgent | `/opt/TeleAgent/teleagent`，3.3.0；`super-agent-code` 同为 Go 1.26.5 |
| 反代 | 当前工作区源码，`teleagent2api` / `teleagent2api.exe` |
| 系统代理 | Windows 系统代理 `127.0.0.1:7890`（Clash/Mihomo） |

### 2.2 操作链路

1. 启动 Windows TeleAgent 3.3.0，在 GUI 中新建任务并发送 `Reply with PONG only. Do not use tools.`，确认界面收到 `PONG`，任务完成，用量扣减正常。
2. 启用客户端自带 `llm_tap`：
   - 配置文件位于 `%XDG_DATA_HOME%\debug.conf`，即 `C:\Users\HP\.local\share\TeleAgent\users\v1_public_2136001155675639808\debug.conf`。
   - 内容为：

     ```ini
     llm_tap_switch=on
     llm_tap_path=C:\Users\HP\teleagent-tap
     ```

   - 每个模型请求写入 `req_<ULID>/<timestamp>_<序号>/`，包含 `request.json`、`response.json`、`response.sse`、`timing.json`。
3. 使用 Proxifier 4.14 加载独立配置 `teleagent-burp.ppx`：`TeleAgent.exe`、`ais.exe` 经 `127.0.0.1:8080` 转发，`localhost/127.0.0.1` 直连。
4. Burp 监听 `127.0.0.1:8080`，上游代理为 `127.0.0.1:7890`；使用系统代理方式捕获到完整 HTTP 请求行、请求头和响应头。
5. 使用 Windows `dumpcap` 在 Npcap Loopback 抓取 7890 流量；使用 TShark 读取 SNI、ALPN、ClientHello/JA3/JA4/ServerHello。另抓取了反代在 Windows 下经 7890 访问真实 `agent.teleai.com.cn` 的 ClientHello。
6. 使用 Go pclntab 恢复 3.3.0 运行时符号，对 `GatewaySigner.Sign`、`NewSuperAgentTransport`、`SuperAgentTransport.RoundTrip`、`tapTransport` 进行反汇编核对。
7. 反代在 Linux/WSL 与 Windows 上分别运行真实请求：流式/非流式 Chat Completions、Anthropic Messages、Responses、工具调用和系统代理自动继承均通过。

### 2.3 留存证据

| 文件 | 内容 | SHA-256（前 16 位） |
|---|---|---|
| `evidence/win330_request.sanitized.json` | 3.3.0 完整请求（脱敏 token/签名/设备 ID） | `ea2f00f33f511bd6` |
| `evidence/win330_response.sse` | 3.3.0 真实 SSE 响应 | `5f78ef3e3fff838b` |
| `evidence/win330_timing.json` | 3.3.0 真实请求时序 | `1466365c9101c1b6` |
| `evidence/win330_observed_headers.txt` | Burp/真实请求观察到的完整协议头 | `ad4bd83e83c9a134` |
| `evidence/proxifier-teleagent-burp.ppx` | Proxifier 路由配置 | `d7fe0b35d908b6d8` |
| `evidence/windows-proxy-tls.pcapng` | Windows 反代经 7890 的真实 TLS 抓包 | `bfebfab59c64b871` |
| `evidence/proxy_tls_fingerprint.txt` | TShark 解析出的 JA3/JA4/ALPN/密码套件 | `f4d916c46886bff6` |

Windows 端其他原始抓包（不纳入仓库，现场保留）：

- `C:\Users\HP\win-330-full.pcapng`：30 MB，启动到真实请求窗口；
- `C:\Users\HP\win-model2.pcapng`、`C:\Users\HP\win-model5.pcapng`：模型请求窗口；
- `C:\Users\HP\win-proxy.pcapng`：反代真实 TLS；
- `C:\Users\HP\keylog.txt`：Windows Electron 连接 key log（Go runtime 环境被 ais 清洗，未包含 runtime TLS key，故模型请求正文以 `llm_tap` 为准）。

---

## 三、TeleAgent 3.3.0 逆向结论

### 3.1 运行时构建与版本

Go build info：

```text
super-agent-code: go1.26.5
  path code.srdcloud.cn/AI-Cloud/super-agent-code/cmd/server
  build DefaultGODEBUG=cryptocustomrand=1,tlssecpmlkem=0,urlstrictcolons=0
ais: go1.26.0
  path code.srdcloud.cn/AI-Cloud/AI-Agent/teleagent-ais/cmd/ais
```

Windows 系统上 `updater.json` 提供 `lastVersion: "3.3.0"`，实际请求中的 `X-App-Version`、转发控制版本均为 `3.3.0`。

### 3.2 签名：5 段 payload + 7 段最终签名

3.3.0 的 `GatewaySigner.Sign` 仍沿用既有算法：

```text
jwtThird = 若 token 为 a.b.c，则取 c；否则取整个 token

payloadHash = HMAC_SHA256(jwtThird,
    join([
      "superagent-auth-v1",
      token,
      installId,
      timestamp,
      nonce
    ], "/"))

signature = HMAC_SHA256(payloadHash,
    join([
      "superagent-auth-v1",
      upper(method),
      requestURI,
      timestamp,
      nonce,
      appVersion,
      hex(SHA-256(rawBody))
    ], "\n"))
```

反汇编证据：

- 第一次 `strings.Join` 的 `ebx=5`，分隔符为 `/`；
- 第二次 `strings.Join` 的 `ebx=7`，分隔符为 `\n`；
- `GatewaySigner.Sign` 写入的 header 名仍为 `X-Token`、`X-SuperAgent-Timestamp`、`X-SuperAgent-Nonce`、`X-SuperAgent-Device-Id`、`X-SuperAgent-Install-Id`、`X-SuperAgent-Sign-Version: v1`、`X-SuperAgent-Signature`、`X-App-Version`。

说明：`llm_tap` 记录的 `request.json` 会重新序列化请求体，无法从它得到原始字节顺序；因此本报告没有用该样本直接重算官方签名。实际反代使用同一算法，以真实登录态、真实 3.3.0 版本和真实请求体调用上游，Chat Completions、Messages、Responses 均返回 HTTP 200，说明签名链路与上游校验兼容。

### 3.3 出站 Transport

`NewSuperAgentTransport` 构造自定义 `http.Transport`，关键点：

- `Proxy` 使用环境代理函数；
- `DialContext` 为自定义函数；
- `TLSNextProto` 设置为空 map（`runtime.makemap_small`），从而 **关闭 HTTP/2、无 ALPN**；
- `ForceAttemptHTTP2 = false`；
- `MaxIdleConns = 100`；
- `MaxIdleConnsPerHost = 20`；
- `MaxConnsPerHost = 100`；
- `IdleConnTimeout = 20s`；
- `TLSHandshakeTimeout = 10s`；
- `ExpectContinueTimeout = 1s`；
- 请求显式带 `Connection: keep-alive`、`Accept: text/event-stream`。

这与 Burp 捕获到的模型请求行 `POST ... HTTP/1.1` 一致。Electron/Chromium 自身访问 `agent.teleai.com.cn` 时仍使用 `h2,http/1.1`；二者必须区分。

### 3.4 模型请求体结构

`llm_tap` 捕获的主 agent 请求（`chat-pro`）顶层字段为：

```json
{
  "messages": [
    {"role": "system", "content": "..."},
    {"role": "user", "content": "..."}
  ],
  "model": "chat-pro",
  "stream": true,
  "stream_options": {"include_usage": true},
  "tool_choice": "auto",
  "tool_stream": true,
  "tools": [
    {"type": "function", "function": {"name": "...", "description": "...", "parameters": {}}}
  ]
}
```

实测样本包含 **91 个工具定义**，系统提示约 53 KB，完整请求约 166 KB；普通文本消息的 `content` 是 **字符串**，不是 `[{"type":"text"}]` 数组。

同一任务还会产生辅助请求：

| 阶段 | 模型 | 流式 | temperature | tools | 其他 |
|---|---|---:|---:|---:|---|
| 辅助/标题生成 | `chat-lite` | true | 0.2 | 0 | `stream_options.include_usage` |
| 标题生成 | `chat-nano` | 非流式 | 0.5 | 0 | 无 `stream_options`，仍带 `tool_stream` |
| 主 agent loop | `chat-pro` | true | 未发送 | 91 | `tool_choice:auto`，`stream_options.include_usage` |

这说明“`tool_stream` 是 3.3.0 的通用字段”，而 `stream_options` 随流式请求出现。

### 3.5 3.3.0 请求头（主 agent 请求）

Burp 与 `llm_tap` 交叉确认，完整主请求头如下（敏感值脱敏）：

```http
POST /superCowork/sapi/api/v1/chat/completions HTTP/1.1
Host: agent.teleai.com.cn
User-Agent: super-agent/1.0
Accept: text/event-stream
Authorization: Bearer <内置占位值>
Cache-Control: no-cache
Connection: keep-alive
Content-Type: application/json
X-App-Version: 3.3.0
X-Device-Os: Windows
X-Device-Os-Version: 10.0.26200
X-Message-Id: msg_<ULID>
X-Nonce: <uuid>
X-Request-Id: <ULID>
X-Route-Target: ops-gateway
X-Session-Id: ses_<id>
X-Superagent-Device-Id: <device-id>
X-Superagent-Forward-Control-Client-Type: desktop
X-Superagent-Forward-Control-Client-Version: 3.3.0
X-Superagent-Forward-Control-Device-Id: <device-id>
X-Superagent-Forward-Control-Device-Os: windows
X-Superagent-Forward-Control-Device-Os-Version: 10.0.26200
X-Superagent-Forward-Experience-Improvement: true
X-Superagent-Forward-Task-Id: <ULID>
X-Superagent-Install-Id: <install-id>
X-Superagent-Nonce: <same uuid>
X-Superagent-Sign-Version: v1
X-Superagent-Signature: <64-hex>
X-Superagent-Timestamp: <unix>
X-Teleai-Client-Type: desktop
X-Teleai-Query-Id: q_<ULID>
X-Teleai-Root-Session-Id: ses_<id>
X-Teleai-Run-Unit-Type: agent_loop
X-Teleai-Upstream-Request-Id: <uuid>
X-Timestamp: <unix>
X-Token: <tenant>:<redacted JWT>
```

其中：

- `X-Nonce` 与 `X-Superagent-Nonce` 同值，为 UUIDv4；
- `X-Timestamp` 与 `X-Superagent-Timestamp` 同值；
- `X-Session-Id` 与 `X-Teleai-Root-Session-Id` 同值；
- `X-Request-Id`、`X-Message-Id`、`X-Teleai-Query-Id`、`X-Superagent-Forward-Task-Id` 使用 ULID 风格 ID；
- `X-Teleai-Upstream-Request-Id` 使用 UUIDv4；
- `X-Route-Target: ops-gateway` 是 3.3.0 新增的重要路由头；
- `User-Agent`、`X-Device-Os-Version`、`Authorization` 是旧反代此前缺失的字段。

### 3.6 真实响应与 SSE 结构

Windows 3.3.0 一次 `PONG` 请求的 `timing.json`：

```json
{
  "start_at": "2026-12-25T10:29:15.0517213Z",
  "headers_at": "2026-12-25T10:29:16.1720969Z",
  "first_byte_at": "2026-12-25T10:29:16.1744325Z",
  "end_at": "2026-12-25T10:29:16.2414163Z"
}
```

约 1.12 秒收到响应头，正文含：

```text
:T 0
data: {"choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null,"logprobs":null}],...}

:T 63
data: {"choices":[{"index":0,"delta":{"role":null,"content":"PONG"},"finish_reason":null,"logprobs":null}],...}

:T 66
data: {"choices":[{"index":0,"delta":{"role":null,"content":null},"finish_reason":"stop","logprobs":null,"matched_stop":1}],...}

:T 66
data: {"choices":[],"created":...,"model":"chat-pro","object":"chat.completion.chunk","usage":{...}}

data: [DONE]
```

特点：

- 上游保留 `:T <ms>` SSE 注释心跳；
- 流中会先发 `role`、空 `content`、`usage:null`；
- 最后 `choices:[]` 的 chunk 携带最终 `usage`；
- `data: [DONE]` 为应用结束标记。

反代目前的转换器会丢弃 SSE 注释并重新组装 `data:`，对 OpenAI/Anthropic 客户端是兼容的；如果未来需要进一步“像官方”，可以开启原始 SSE 注释透传。

---

## 四、Linux 与 Windows 实际流量对照

### 4.1 本次采集与既有结论

本次复测重点在 Windows 3.3.0 真实请求；Linux 侧同一版本运行时二进制与 Windows 同为 3.3.0、Go 1.26.5，协议结构一致。Linux 端的真实生产抓包结论结合仓库已有 `TRAFFIC_COMPARISON_REPORT.md`（3.1.1/3.2.0 两平台真实 GUI 操作）和本次 3.3.0 运行时静态/动态证据。

### 4.2 核心差异

| 维度 | Linux / WSL 官方 | Windows 官方 | 说明 |
|---|---|---|---|
| 客户端进程 | Electron + ais + super-agent-code | 同左 | 双平台架构一致 |
| Electron 访问 `agent.teleai.com.cn` | Chromium TLS/HTTP2 | Chromium TLS/HTTP2 | ALPN `h2,http/1.1` |
| 模型运行时访问模型接口 | HTTP/1.1、无 ALPN | HTTP/1.1、无 ALPN | 3.3.0 `TLSNextProto` 空 map、`ForceAttemptHTTP2=false` |
| TLS 版本/套件 | TLS 1.2，`TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256` | 同左 | 生产服务选择 |
| 运行时 ClientHello JA3 | `20b279993ae2e137e62b9647c6d768fb` | 3.2.0 曾同为该 JA3 | 本次静态/反代验证 |
| 运行时 JA4 签名算法列表 | 12 项，JA4 尾段 `e5728521abd4` | 3.2.0 曾为 10 项，尾段 `ab7e3b40a677` | 两平台运行时的差异集中在签名算法列表 |
| 设备 OS 头 | `X-Device-Os: Linux`，版本为内核 release | `X-Device-Os: Windows`，版本 `10.0.26200` | 官方由系统信息动态生成 |
| 进程环境 | `HTTP_PROXY`/`HTTPS_PROXY` 或系统网络路径 | TeleAgent 会设置 `HTTP_PROXY` / `HTTPS_PROXY` / `https_proxy` | 反代需要随平台继承出口 |
| 系统代理 | Clash/代理环境变量 | 系统 proxy `127.0.0.1:7890` | Windows 侧本次最初由 Clash 转发；后为抓包临时切到 Burp |
| 业务内容 | 同一系统提示词、91 工具 | 同左，系统提示本地化文案 | 同版本一致 |

### 4.3 进程级差异

- Electron 访问用户中心、模型目录、分析事件等，使用 Chromium 原生 TLS，ALPN 为 `h2,http/1.1`，TLS 指纹与浏览器不同。
- 模型运行时（`super-agent-code`）才是 `/api/v1/chat/completions` 的主调用方，使用 Go `net/http`，3.3.0 关闭 HTTP/2，且携带一整套 `X-Teleai-*` 与 `X-Superagent-*` 头。
- `ais` 负责本地 gRPC 与检查内容等辅助调用；本地通信走 loopback/Unix socket，不能作为上游指纹比较对象。

> 证据边界：本次 Windows 回环抓包清楚捕捉到 Electron 的 `agent.teleai.com.cn` h2 握手；Go runtime 连接因可能走系统代理/直连且 `ais` 会清洗 `SSLKEYLOGFILE`，采用 `llm_tap` 的请求/响应 + Burp 的请求行 + 3.3.0 运行时反汇编 + 既有 3.2.0 两平台捕获交叉确认。

---

## 五、反代流量与官方流量的差异（修正前后）

### 5.1 修正前

| 层 | 修正前反代 | 官方 3.3.0 | 风险 |
|---|---|---|---|
| 传输 | `ForceAttemptHTTP2: true`，默认 Go 1.27.4 | 3.3.0 Go1.26.5，HTTP/1.1、无 ALPN | 协议栈与 JA3/JA4 明显不同 |
| ClientHello | 宣告 `h2,http/1.1` | 无 ALPN | 易被按 UA/客户端版本关联 |
| `User-Agent` | `Go-http-client/1.1` | `super-agent/1.0` | 最直观的客户端类型差异 |
| `X-App-Version` | 固定 `3.0.0-rc.1` | 动态 `3.3.0` | 版本落后且与客户端不一致 |
| 路由头 | 无 | `X-Route-Target: ops-gateway` | 路由与统计维度不一致 |
| 鉴权头 | 无 `Authorization` | 内置占位 Bearer | 请求形态差异 |
| 设备/OS 版本 | 无 `X-Device-Os-Version` | `10.0.26200` | 设备画像不完整 |
| 会话/任务头 | 无 | `X-Session-Id`、`X-Request-Id`、`X-Teleai-*`、`X-Superagent-Forward-*` | 看起来像单次无状态脚本，不像桌面客户端 |
| 正文 | `content` 为数组，缺 `tool_stream` / `stream_options.include_usage` / 默认 `tool_choice` | 字符串、含上述字段 | 正文字段级指纹差异 |
| 出口 | 依赖环境变量；Windows 无 env 时可能直连 | 系统代理 7890 或直连 | 出口 IP 可能不同 |

### 5.2 修正后

本次修改：

- `appVersion` 默认更新为 `3.3.0`；桌面态仍由 `updater.json` 动态覆盖。
- `signedRequest` / `setOfficialChatHeaders` 补齐官方头与 ID 生成。
- `buildUpstreamBody` 保留文本字符串、默认 `tool_stream: true`、`stream_options.include_usage`、`tool_choice: auto`。
- `upstreamClient` 使用 Go HTTP/1.1（空 `TLSNextProto`），连接池参数对齐官方运行时。
- 构建使用 Go 1.26.5，并加 `//go:debug tlssecpmlkem=0`、`//go:debug tlsmlkem=1`。
- Windows 启动时读取系统代理配置，自动填充缺失的 `HTTP_PROXY` / `HTTPS_PROXY`。

修正后反代 ClientHello（真实 Windows 抓包）：

```text
SNI: agent.teleai.com.cn
ALPN: <空>
JA3:  20b279993ae2e137e62b9647c6d768fb
JA4:  t13d131100_f57a46bbacb6_e5728521abd4
ServerHello: TLS 1.2 / TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256
```

与既有官方数据比较：

- JA3：与官方任务运行时 Windows/WSL 样本完全一致（`20b279993ae2e137e62b9647c6d768fb`）；
- JA4：与官方 WSL 任务运行时样本一致（`...e5728521abd4`）；官方 Windows 3.2.0 的 JA4 尾段曾为 `ab7e3b40a677`，差异来自签名算法列表长度；JA3 已一致。

### 5.3 仍然存在的差异（合理且不可避免）

1. **业务内容不同**：官方发的是 TeleAgent 系统提示 + 91 个工具 + 任务/会话上下文；反代发的是外部客户端的 messages/tools。若要进一步减少差异，可在配置中开启“TeleAgent 系统提示/工具包注入”，但会改变外部客户端语义。
2. **会话树不同**：官方一次任务可能产生 `chat-lite`、`chat-nano`、`chat-pro` 多次请求，共享同一 session/root session/query；反代只转发当前请求。反代已根据“system + 首条 user”生成稳定 `ses_`，同一对话多轮会保持同一 session；不同对话会产生不同 session。
3. **辅助请求不同**：官方会发 `check/content`、用户中心、分析事件、标题生成等；反代只负责模型接口。反代若要完全模拟，会增加额外服务调用和配额风险，本次未强求。
4. **响应侧注释差异**：反代默认不透传 `:T` 心跳和空行注释；对下游客户端无影响。
5. **TLS 细节**：当前 JA3 完全一致，但公钥算法列表/平台细节不必逐字节一致；若未来上游升级检测，继续跟进 Go 版本与 GODEBUG 即可。

---

## 六、Exa 同类客户端反代与防封策略调研

### 6.1 Antigravity / Cloud Code

来源：

- 9router issue #1138：<https://github.com/decolua/9router/issues/1138>
- OmniRoute Stealth Guide：<https://omniroute.hagicode.com/en-US/security/stealth-guide/>
- CLIProxyAPI Antigravity constants：<https://github.com/router-for-me/CLIProxyAPI/blob/8ced7a54/internal/auth/antigravity/constants.go>
- antigravity-proxy architecture：<https://github.com/terastal-hq/antigravity-proxy/blob/master/docs/architecture.md>
- antigravity-claude-proxy issue #292：<https://github.com/badrisnarayanan/antigravity-claude-proxy/issues/292>

关键发现：

- Google 不只检查 `User-Agent`，还会关联 TLS/JA3/JA4 与 UA、客户端版本；
- OAuth 换 token 阶段应使用“原生/控制平面 TLS 指纹”，业务 API 阶段才用 Chrome/IDE 指纹，二者混用会引起校验；
- 要求 `x-machine-id`、`x-vscode-sessionid`、`x-goog-user-project`、`Client-Metadata` 等字段一致；
- `requestId` 有官方格式约束（如 `agent/<ms>/<hex8>`），不能随意 UUID；
- `enabledCreditTypes`、`ideType`、`userAgent` 需要按账号类型（普通/企业）与版本动态生成；
- Gemini 3+ 需要 `thought_signature` 并在工具回传中保留；
- `state.vscdb`/`serviceMachineId` 与云端设备身份不一致会触发“环境变化”甚至吊销；
- 版本号必须与真实安装、行为、model 可见性一致，硬编码旧版本会暴露代理；
- 有项目会剥离 Stainless SDK 的 `x-stainless-*` 头，并固定请求头/正文字段顺序，避免 Node/JS 默认顺序暴露。

### 6.2 Claude Code / Claude OAuth 反代

来源：

- claude-oauth-proxy：<https://github.com/kobie3717/claude-oauth-proxy>
- claudem：<https://github.com/bzzimmy/claudem>
- copilot-adapter：<https://github.com/blhsing/copilot-adapter>
- teamclaude proxy modes：<https://github.com/KarpelesLab/teamclaude/blob/master/docs/proxy-modes.md>
- agentrouter-spoof-proxy：<https://github.com/trefeon/agentrouter-spoof-proxy>

关键发现：

- 除了 UA，还要模拟 `x-app: cli`、`anthropic-beta` 列表、`metadata.user_id`/`account_uuid` 等；
- 系统提示本身也会被指纹化；许多项目会重写请求中的 system prompt，但保留官方工具定义；
- 防封引擎会加入人类节奏（0.6–3.2s 随机延迟、思考停顿、会话突发 3–10 次后休息）、分钟/小时/日配额；
- 多账号通过会话亲和、429/529 故障转移、配额窗口追踪，避免同一账号短时间内被打满；
- teamclaude 类网关会在 MITM 模式下替换凭证、修复 `metadata.user_id` 和 account UUID 的一致性；
- 有项目在 429 时按 `anthropic-ratelimit-*` 的 reset 时间精确冷却，而不是固定退避。

### 6.3 Codex CLI / Codex Desktop

来源：

- codex-proxy：<https://github.com/icebear0828/codex-proxy>（及 README_EN）
- thezillo/codex-proxy：<https://github.com/thezillo/codex-proxy>
- codex2api 架构：<https://deepwiki.com/james-6-23/codex2api/2.1-request-pipeline>

关键发现：

- Rust 原生 reqwest+rustls 或 curl-impersonate 复刻官方 TLS 指纹；
- 支持 `codex_cli`、`codex_desktop`、`opencode`、`pi` 等画像；CLI 模式要剥离浏览器专属头；
- 每账号持久化独立 `x-codex-installation-id`，避免多账号被设备关联；
- 请求头模拟 `originator`、`User-Agent`、`x-codex-turn-state`、`x-client-request-id`、residency 头；
- 通过 `previous_response_id`/`prompt_cache_key` 做 session affinity，避让已耗尽账号；
- `429`、`5xx` 自动退避/切换；流式请求只有“尚未给客户端写出任何字节”时才透明重试；
- 版本号自动跟随官方更新 feed，而不是冻结在某个旧版本。

### 6.4 可迁移到 TeleAgent 的防封原则

| 层次 | 原则 | 本次落地 |
|---|---|---|
| 传输层 | TLS/JA3/JA4、ALPN、HTTP 版本与客户端版本一致 | Go1.26.5 + HTTP/1.1 + 无 ALPN + GODEBUG；JA3 对齐 |
| 请求头 | 字段齐全、值一致、顺序稳定 | 补齐 3.3.0 官方头、路由头、ULID/UUID、设备版本 |
| 请求体 | 字段与类型一致，不随意加 SDK 标记 | `content` 字符串、`tool_stream`、`stream_options`、`tool_choice` |
| 身份 | 设备/会话/请求 ID 稳定且不跨账号串用 | 会话由 system+首条 user 派生；设备/安装 ID 来自客户端；每请求独立 ID |
| 版本 | 动态读取真实安装版本 | `updater.json` 动态版本；反代默认同步 3.3.0 |
| 出口 | 尽量与官方同代理/同 IP | Windows 自动读取系统代理；支持 env 代理 |
| 节奏 | 避免机器式高频与突发 | 尚未强制节流；建议在长跑场景增加限速/退避 |
| 异常 | 429/5xx 退避与账号切换，不暴露重试痕迹 | 当前透传状态；多账号/重试属后续增强 |

---

## 七、本次反代优化清单

### 7.1 代码变化

| 文件 | 变化 |
|---|---|
| `main.go` | 版本默认改 3.3.0；新增官方常量与 `setOfficialChatHeaders`；补齐 `tool_stream`/`stream_options`/`tool_choice`；文本内容保持字符串；HTTP/1.1 Transport；Go GODEBUG 指令；ULID/会话派生 |
| `credentials.go` | 桌面态填充 `OSVersion`（Linux 内核 release；Windows `RtlGetNtVersionNumbers`） |
| `refresh.go` | nonce 改为 UUIDv4，和 3.3.0 一致 |
| `systemproxy_*.go` | Windows 未配置代理环境变量时，读取当前用户 IE/系统 ProxyEnable/ProxyServer，并填充 `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY` |
| `osversion_*.go` | Windows / Linux 系统版本采集 |
| `compat_test.go`、`systemproxy_test.go` | 新增官方请求体、头、ID、会话稳定性和代理解析测试 |
| `README.md` | 更新到 3.3.0，补充流量对齐说明和 Go 1.26.5 构建方式 |

### 7.2 关键代码路径

- `main.go`：`setOfficialChatHeaders`、`sessionIDForBody`、`newULID`、`buildUpstreamBody`、`upstreamClient`
- `credentials.go`：`applyDesktopProfile`、`desktopAppVersion`
- `systemproxy_windows.go`：`applySystemProxyEnv`
- `osversion_windows.go` / `osversion_other.go`：`hostOSVersion`

### 7.3 防封效果评估

- **高收益**：`User-Agent`、`X-App-Version`、`X-Route-Target`、`X-Device-Os-Version`、`Authorization`、`tool_stream`、`stream_options`、`tool_choice`、文本 `content` 类型、HTTP/1.1、Go 1.26.5 TLS。
- **中收益**：会话/任务/消息 ID 组、`X-Superagent-Forward-*`、`X-Session-Id` 稳定性、系统代理出口。
- **长期观察项**：官方若改用新版本、上游若开始校验 `Accept-Encoding`/签名版本/请求头顺序、或新增 `thought_signature`/trace 链，需要继续跟进。

### 7.4 并发优化（2026-12-25 追加）

针对“API 并发看起来低于应用内 3 个任务 × 每任务 2–3 路模型调用”的问题，先验证现状，再消除两个串行/连接层因素：

1. **认证缓存快路径**：`authProvider.get()` 改为 `sync.RWMutex`；缓存命中时并发读取 token 指纹，不再在全局互斥锁内逐个读文件。首次加载/换 token 仍只解密一次，保留 `TestAuthProviderSerializesReload` 语义。
2. **本机 h2c 复用**：`http.Server.Protocols` 同时开启 HTTP/1.1 与 `UnencryptedHTTP2`，支持 h2c 多路复用；普通 HTTP/1.1 客户端行为不变。
3. **上游连接池**：`MaxIdleConns=256`、`MaxIdleConnsPerHost=64`、`MaxConnsPerHost=100`、`IdleTimeout=120s`，覆盖多任务并发与长流式请求的复用。
4. **构建基线**：`go.mod` 提升到 `go 1.26.0` 以使用原生 h2c；仍以 Go 1.26.5 构建并保留官方 TLS 参数。

实测（同一台 Windows/WSL 环境，真实上游）：

| 场景 | 并发 | 结果 | 墙钟 |
|---|---:|---|---:|
| Linux 反代，非流式 Chat | 12 | 12/12 HTTP 200，均 `PONG` | 2.06s |
| Linux 反代，流式 Chat | 12 | 12/12 HTTP 200，`PONG` + `[DONE]` | 0.69s |
| Linux 反代，长回复，不同 session | 6 | 6/6 HTTP 200 | 5.82s |
| Linux 反代，长回复，同 session | 6 | 6/6 HTTP 200 | 5.66s |
| h2c 客户端并行 Chat | 12 | 12/12 HTTP/2 200，0.58–0.80s/请求 | 0.89s |
| Windows 反代（无 env 代理，系统代理 7890） | 12 | 12/12 HTTP 200，均 `PONG` | 2.87s |

结论：系统当前已经能承载远超应用 6–9 路模型的并发；若外部 API 客户端仍表现更低，应优先检查客户端自身的连接池/并发配置，而不是反代服务器。若客户端支持 h2c，单连接也可多路复用；否则多个 HTTP/1.1 连接同样可并发。

---

## 八、验证结果

### 8.1 单元测试

```text
go test ./...
ok   teleagent2api
```

新增测试覆盖：

- `TestOfficialRequestShape`：文本 content 为字符串；`tool_stream`、`tool_choice`、`stream_options.include_usage`；
- `TestRequestIDsAndSessionStability`：ULID 格式；多轮对话 session 稳定；不同对话 session 不同；
- `TestOfficialChatHeaders`：官方头、版本、设备 OS、ID 字段；
- `TestParseWindowsProxyServer`：单地址/分协议代理解析。

### 8.2 Windows 3.3.0 真实请求

- `GET /v1/models`：返回 3.3.0 模型目录（`chat-pro`、`chat-flagship`、`chat-flash`、`xing4.1-preview`、`qwen4-max`、`kimi-k3.1-pro-a`、`deepseek-v4.1-flash-1214-53zmyk` 等）。
- `POST /v1/chat/completions`：流式返回 `PONG` + `[DONE]`；非流式返回 JSON `PONG`。
- `POST /v1/messages`：Anthropic SSE `message_start` / `content_block_delta` 等，返回 `PONG`。
- `POST /v1/responses`：Responses 事件流，返回 `PONG`。
- 工具调用：`get_weather` 返回 `finish_reason=tool_calls`、参数 `{"city":"Beijing"}`。
- 无 `HTTP_PROXY`/`HTTPS_PROXY` 环境变量时，Windows 进程自动读取系统代理 127.0.0.1:7890 并成功请求。

### 8.3 Linux/WSL 真实请求

- 当前 Linux token 下 `/health`、`/v1/models` 正常；
- `chat-pro` 流式、非流式均返回 `PONG`；
- `tools` + `tool_choice:auto` 返回真实 `get_weather` tool call；
- 响应 `usage`、`reasoning_content`、`[DONE]` 被正确转发。

### 8.4 TLS 抓包验证

反代在 Windows 经 7890 的真实 ClientHello：

```text
JA3: 20b279993ae2e137e62b9647c6d768fb
JA4: t13d131100_f57a46bbacb6_e5728521abd4
ALPN: 无
ServerHello: TLS 1.2 / c02f（TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256）
```

与官方运行时 JA3 完全一致；与官方 WSL JA4 完全一致。官方 Windows 3.2.0 的 JA4 签名列表差异记录在既有报告中，JA3 仍相同。

### 8.5 构建版本

最终构建：

```text
teleagent2api: go1.26.5
DefaultGODEBUG 中包含 tlsmlkem=1、tlssecpmlkem=0
GOOS=windows GOARCH=amd64 交叉编译通过
```

---

## 九、限制与后续建议

### 9.1 本次限制

1. `ais` 会清洗子进程环境，导致 Go 运行时的 `SSLKEYLOGFILE` 不生效；因此官方 3.3.0 模型请求正文来自 `llm_tap`，而非 TLS 解密。
2. `llm_tap` 保存的是重新序列化后的 JSON，不能直接重算官方 `X-Superagent-Signature`；签名算法由 3.3.0 反汇编和真实反代 200 交叉确认。
3. Burp 在 HTTP/2 上游 + 无 ALPN 的 Go 客户端组合下曾返回异常 `HTTP/2` 状态行；最终以 Burp 捕获请求头/请求行、以 Wireshark/反代抓包和 `llm_tap` 捕获正文与响应，避免把 Burp 的协议转换当成客户端行为。
4. Linux 3.3.0 的本次 GUI 复测受 WSLg 启动稳定性影响，未产出新的 Linux 3.3.0 模型 pcap；使用 Windows 3.3.0 实测 + Linux 3.3.0 同版本运行时的静态/构建信息 + 既有 Linux 3.1.1/3.2.0 真实抓包综合对照。

### 9.2 下一步可做（按优先级）

1. **增加请求节奏与退避**：在反代层令牌桶限制 RPM/并发；对 429/5xx 做指数退避与 `retry-after` 处理，且仅在未向客户端写出字节时透明重试。
2. **会话亲和**：将 `X-Session-Id` 与上游缓存/账号绑定，保证同一对话固定设备/账号；如果未来多账号，按账号派生独立 `installId`，避免交叉关联。
3. **可选 TeleAgent 工具/系统提示画像**：为高风险使用场景提供“官方系统提示 + 91 工具”注入模式，与外部客户端工具共存时需避免冲突。
4. **响应注释透传**：保留上游 `:T` 心跳和 SSE 注释，进一步贴近官方流；对标准 OpenAI 客户端仍可保持兼容。
5. **持续同步版本**：把 `updater.json` 版本、`X-App-Version`、转发控制版本、签名版本四者保持同一来源；每次客户端升级复测签名与 TLS 指纹。
6. **多出口/多账号隔离**：同机多账号代理时固定账号 → 代理出口 → 设备 ID → 会话，避免单 IP 多设备高频。

---

## 十、参考与证据索引

### 10.1 本项目证据

- `TRAFFIC_COMPARISON_REPORT.md`：3.1.1/3.2.0 双平台真实 GUI 流量、TLS/JA3/JA4、HTTP/2 帧、SSE 结构历史结论。
- `ANALYSIS.md`：3.0.0-rc.1 签名与登录链路。
- `docs/TeleAI本地Token查询指南.md`：本地 token/device-meta 位置与生命周期。
- `evidence/win330_observed_headers.txt`：3.3.0 Burp/真实头。
- `evidence/win330_request.sanitized.json`：3.3.0 完整请求（脱敏）。
- `evidence/win330_response.sse`：3.3.0 真实 SSE。
- `evidence/proxy_tls_fingerprint.txt`、`evidence/windows-proxy-tls.pcapng`：反代真实 TLS 指纹。
- `evidence/sha256.txt`：留存证据校验。

### 10.2 外部参考

- [9router Antigravity multi-layer detection evasion](https://github.com/decolua/9router/issues/1138)
- [OmniRoute Stealth Guide](https://omniroute.hagicode.com/en-US/security/stealth-guide/)
- [CLIProxyAPI Antigravity constants](https://github.com/router-for-me/CLIProxyAPI/blob/8ced7a54/internal/auth/antigravity/constants.go)
- [terastal-hq antigravity-proxy architecture](https://github.com/terastal-hq/antigravity-proxy/blob/master/docs/architecture.md)
- [antigravity-claude-proxy issue #292](https://github.com/badrisnarayanan/antigravity-claude-proxy/issues/292)
- [shekohex opencode-google-antigravity-auth constants](https://github.com/shekohex/opencode-google-antigravity-auth/blob/05883951/src/constants.ts)
- [kobie3717 claude-oauth-proxy](https://github.com/kobie3717/claude-oauth-proxy)
- [bzzimmy claudem](https://github.com/bzzimmy/claudem)
- [blhsing copilot-adapter](https://github.com/blhsing/copilot-adapter)
- [icebear0828 codex-proxy](https://github.com/icebear0828/codex-proxy)
- [thezillo codex-proxy](https://github.com/thezillo/codex-proxy)
- [codex2api request pipeline](https://deepwiki.com/james-6-23/codex2api/2.1-request-pipeline)
- [teamclaude proxy modes](https://github.com/KarpelesLab/teamclaude/blob/master/docs/proxy-modes.md)
- [SSE 规范](https://html.spec.whatwg.org/multipage/server-sent-events.html#event-stream-interpretation)
- [JA4 技术说明](https://github.com/FoxIO-LLC/ja4/blob/main/technical_details/JA4.md)

---

## 附：本次运行结果摘录

```text
Windows TeleAgent 3.3.0
  Chat stream: PONG + [DONE]（HTTP 200）
  Chat non-stream: PONG（HTTP 200）
  Anthropic Messages: message_start ... content_block_delta "PONG"（HTTP 200）
  Responses: response.created ... output_text.delta "PONG"（HTTP 200）
  get_weather tool call: finish_reason=tool_calls, arguments={"city":"Beijing"}

Windows teleagent2api 3.3.0 对齐版
  /health: {"status":"ok"}
  /v1/models: 3.3.0 模型目录正常
  /v1/chat/completions: PONG（stream / non-stream）
  /v1/messages: PONG
  /v1/responses: PONG
  无代理环境变量时：自动走 Windows 系统代理 127.0.0.1:7890，成功

Linux/WSL teleagent2api 3.3.0 对齐版
  /health、/v1/models、chat stream/non-stream、tool call：通过
  go test ./...：通过

反代 ClientHello
  JA3 20b279993ae2e137e62b9647c6d768fb
  JA4 t13d131100_f57a46bbacb6_e5728521abd4
  ALPN 无
  TLS 1.2 / c02f
```
