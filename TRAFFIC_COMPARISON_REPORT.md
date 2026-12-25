# TeleAgent 官方客户端与 teleagent2api 流量对照

测试日期为 2026-12-06（太平洋标准时间，UTC−08:00）。反代源码基于提交 `3d05a89ade5bd98f36a88bb5129f4d5772905d6d`。

## 结论

- WSL 上的 TeleAgent **3.1.1** 和 Windows 上的 TeleAgent **3.2.0-rc.1** 均通过官方图形界面发起真实对话。同选 `Kimi K3.1 Pro`，输入同一句测试提示词，两端均返回 `PONG`。WSL 另有一轮原选项「智能」的基线测试，也返回 `PONG`。
- 两款客户端都有本机 `ais` 与 TeleAgent 运行时之间的回环连接。WSL 观测到与 `agent.teleai.com.cn` 对应的 TLS 流量进入 `tun0`。Windows 对照轮次在 WLAN 上识别出 5 条该域名的新 TLS 会话，全部可与本机 `mihomo` 代理的回环会话逐条配对。Windows 启动阶段另有 `ais` 直接连接云端地址的实例。
- 反代的本地客户端接口实测走 HTTP/1.1，请求 OpenAI Chat Completions、OpenAI Responses 或 Anthropic Messages 时，统一转换成面向上游的流式模型请求，并根据本地接口返回不同的 SSE 事件或聚合 JSON。第 3 节用回环 TLS 验证本地协议转换，第 8 节实测反代与生产云端的 TLS 握手。生产云端没有收到该反代样本的 HTTP 请求。
- 同模型对照控制了界面模型选项。操作系统、客户端版本和现有网络路径仍同时变化，样本各一轮，连接数和 ALPN 的差异无法单独归因于版本或操作系统。
- 第二轮补测在两端各用同一个 `Kimi K3.1 Pro` 任务发起两次真实对话。每次提交都对应一个本机 `POST → 204`，界面随后显示实际回答。两端均观察到首轮产生 2 条目标新 TLS 握手、追加对话产生 1 条，同时已有连接继续承载加密流量。第 5 节记录了分阶段证据和实际反代进程的 HTTP 验证。
- 第三轮把指纹精确到进程和采集位置。官方客户端的 13 条目标握手全部协商 TLS 1.2，ClientHello 按 JA3 和 JA4 得到不同分组。实际反代在隔离上游成功协商了 TLS 1.2/1.3 和 HTTP/1.1/2 的四种组合，另取一条反代握手与 13 条官方样本复核，JA3 和 JA4 均未重合。第 6 节列出已确认的指纹和生产链路中的观测缺口。
- 第四轮只使用官方客户端的真实生产操作。两端各完成一次 `PONG` 对话，Chromium 脱敏原生日志分别关联到 WSL 33 次、Windows 46 次有响应头事件的 HTTP/2 交换。两端独立的 `ais` 与任务运行时都使用 Go 构建，Chromium 日志无法代表这两个进程的 HTTP 应用层。第 7 节给出这轮真实证据。
- 第五轮直接抓到当前反代发往真实生产端点的 ClientHello。服务器选择 TLS 1.2 和 `h2`，连接在反代校验证书时终止。该反代样本与两款官方客户端的新采集共 10 条真实生产握手比较，JA3 和 JA4 各有 0 条匹配。第 8 节记录生产传输证据，以及仍缺少实测记录的应用层。
- 第六轮在独立 Go 任务运行时上实测到生产 HTTP。WSL 和 Windows 都有真实 `POST` 收到 `HTTP/1.1 200` 与分块传输的证据。Windows 取证后原运行时退出，替代运行时在无调试器的情况下完成了新一轮 `PONG` 对话。第 9 节记录取证范围和恢复核验。
- 两端官方 Go 运行时均从真实生产响应读到 SSE 帧。同选 `Kimi K3.1 Pro` 并请求输出 1 至 12，WSL 3.1.1 观测到 32 组 `data:` 与空行，Windows 3.2.0-rc.1 观测到 21 组，两端均读到 `data: [DONE]`，界面均显示完成。第 10、11 节给出响应体关联与证据。帧数是单次响应的采样结果。
- 第 12 节再次通过真实请求证实两端流式响应均为 `text/event-stream`、字符集 `utf-8`，应用结束标记均为 LF 结尾的 `data: [DONE]`。补测分别观察到 WSL 31 组、Windows 15 组数据帧，同平台重复请求的帧数也发生变化。
- 第 13 节使用当前反代相同的 Go 默认 HTTP 传输访问生产主机公开首页。WSL 经 `tun0`、Windows 经现有 `mihomo` 代理，两端均以系统证书完成 TLS 验证并收到真实 `HTTP/2 200`。两端抓包得到相同的 Go ClientHello 指纹，并在 HTTP/2 帧日志中读到相同的初始 SETTINGS 和连接窗口增量。模型业务交换的取证状态仍以第 12.1 节为准。
- 第 14 节直接确认官方两端的 `ais` 都分别发出 `GET` 与 `POST`，并收到真实 `HTTP/2 200` 响应。模型任务运行时另有 `HTTP/1.1`、分块 SSE 的直接证据，见第 9 至 12 节。
- 第 15 节捕获了两端 `ais` 新建生产 HTTP/2 连接的首批帧。两个 `ais` 都宣告 `MAX_FRAME_SIZE=16384`，第 13 节的反代默认 Go 传输公开首页样本宣告 `1048576`。这批样本其余三个客户端初始 SETTINGS、初始连接窗口增量及服务端初始设置相同。
- 第 16 节用同一请求对象配对两端官方任务运行时真实的 SSE `POST`。两端都发送 JSON、声明接受 SSE，并由 Go 传输层添加 `Accept-Encoding: gzip`。样本的 SSE 响应均为未压缩的 HTTP/1.1 分块响应。同期时钟复核证实 WSL 壁钟可相对 Windows 跳变，报告据此修正了跨时钟的点击与响应排序。
- 第 17 节配对了两个官方运行时各一条完整生产 SSE 流。两端公开 JSON 字段的类型和出现顺序一致。最后一个 JSON 对象同时带 `finish_reason` 和三项 `usage`，之后紧接 `[DONE]`。WSL 和 Windows 分别收到 261、357 个 JSON 对象，事件数的差异主要来自含 `reasoning_content` 字段的事件。
- 第 18 节重算留存的 49 条官方采集窗口目标握手，确认了 42 次完整握手和 7 次 TLS 1.2 会话恢复。无 ALPN 的任务运行时样本在两端具有相同 JA3，JA4 使用的签名算法列表则为 WSL 12 项、Windows 10 项。两条生产公开首页的反代默认传输样本与官方窗口样本的 JA3、JA4 均无交集。
- 第 19 节将两端官方首轮和追加模型请求逐条关联到响应体、运行时连接对象及抓包。四条标记 SSE 响应均使用各自新建的 TCP/TLS 连接，均由客户端方向先发送 TLS Alert 记录及 TCP FIN。Windows 上两次交换还分别跨 `mihomo` 代理回环和 WLAN 配对。
- 第 20 节对两平台的反代默认 Go 传输各实测三次生产公开首页请求。同一 TCP/TLS 连接完成一个首请求和两个并发请求，两个并发请求均在收到任一响应前发出。Windows 还有后发 HTTP/2 流先收到响应的直接证据。

## 1. 环境、操作与证据

| 测试对象 | 实际版本 | 工具与采集位置 |
| --- | --- | --- |
| WSL 官方客户端 | Debian 包 `teleagent 3.1.1-1`，界面 `v3.1.1`。内核 `6.18.58.1-microsoft-standard-WSL2` | Wireshark `dumpcap` / `tshark` 4.2.2 在 `tun0` 抓取目标 TCP/UDP 443，`ss -antp` 采样连接与所属进程 |
| Windows 官方客户端 | 注册表和可执行文件的文件版本为 `3.2.0-rc.1`，PE 产品版本为 `3.2.0.0`。Windows 构建号 `26200` | Wireshark `dumpcap` 5.0.0 + Npcap 1.89，在 WLAN 和 Npcap Loopback 同步抓包，`netstat -ano -p tcp` 与进程表提供归属 |
| teleagent2api | 源码提交 `3d05a89` | 使用同一提交的 `registerAPI` 入口、真实回环 TCP 套接字和确定性 TLS 模拟上游。用 `dumpcap` 在 WSL `any` 采集临时端口 `18787`、`18788`，并用 TShark、capinfos 和 REA 6.10.1 分析 |

在客户端既有会话中通过 GUI 新建任务并提交 `Reply with PONG only. Do not use tools.`，不附加文件。分别采集启动和提交阶段，避免把客户端后台活动都算进对话。Windows 第一次键入文本后，`Enter` 未提交，后续点击蓝色发送按钮才产生纳入对照的任务。WSL 中一次输入重复的试操作也排除在对照统计之外。测试产生的任务留在各自客户端的历史中。WSL 测试完成后，模型选项调回原来的「智能」。

抓包沿用原有网络配置。Windows 的 WinHTTP 和当前用户代理均指向 `127.0.0.1:7890`，该端口由 `mihomo` 监听。Proxifier 4.14 已安装，本次采用 Wireshark 工具链，没有配置 Proxifier 或 Burp 转发。官方客户端采用被动 TLS 观测。回环模拟上游使用合成输入，并在测试传输层确保出站目的地只能是本机。报告保留归属、协议、统计和证据摘要，不附原始抓包、客户端日志或凭据。

## 2. 官方客户端真实流量

### WSL 3.1.1

- `agent.teleai.com.cn` 在 WSL 中解析到 `198.18.0.16`。路由查询和套接字共同表明，目标流量经 `tun0`，源地址为 `198.19.0.1`。`198.18.0.16` 是这次隧道路由中观测到的地址，不能当作云端公网地址。
- 桌面进程 `teleagent`、辅助进程 `ais` 和运行时进程 `TeleAgent` 均有可归属的目标 TLS 连接。`ss` 还观测到 `ais` 与运行时在本机 `127.0.0.1:4397` 通信。端口为本次实例的观测值。
- 「智能」对话窗口确认收到 `PONG`，界面显示本轮耗时 `2.3 秒`。对应抓包为 775 帧，解出 4 条目标域名的 ClientHello，其中 1 条 ServerHello 选择 `h2`，另 3 条未携带可见 ALPN。进程归属为 1 条 `ais` 和 3 条运行时 `TeleAgent`。窗口同时存在此前建立的 TCP 流。
- 同模型 `Kimi K3.1 Pro` 轮次收到 `PONG`，抓包为 489 帧。4 条可见目标 ClientHello 分别属于桌面 `teleagent`、`ais` 各 1 条，以及运行时 `TeleAgent` 2 条。前两条 ServerHello 选择 `h2`，后两条未携带可见 ALPN。

### Windows 3.2.0-rc.1

- Windows DNS 返回 `8.133.223.118`、`47.117.191.151`。本次带目标 SNI 的 WLAN 样本命中 `8.133.223.118:443`。本机任务运行时监听 `127.0.0.1:4398`，`ais` 与该端口建立连接。
- 启动窗口中，WLAN 捕获 8 条带目标 SNI 的 ClientHello。按 ServerHello 握手随机值、会话端点和报文方向，7 条可与回环代理会话配对。剩余 1 条的源端口 `57415` 由 `netstat` 归属到 `ais`，远端直接显示为 `8.133.223.118:443`。这是同一客户端启动阶段同时存在代理出站和直连的证据。
- `Kimi K3.1 Pro` 轮次收到 `PONG`。WLAN 捕获 5 条带目标 SNI 的新会话，按相同方法全部匹配到 `127.0.0.1:7890`。回环端经进程表归属为 2 条 `ais` 和 3 条 `TeleAgent`。其中 3 条 ServerHello 选择 `h2`，另 2 条未携带可见 ALPN。配对表中的端口是该轮临时值。

| 回环客户端源端口 | WLAN 源端口 | 回环连接所属进程 | ServerHello ALPN |
| --- | --- | --- | --- |
| `51162` | `51163` | `TeleAgent` | `h2` |
| `51164` | `51165` | `ais` | `h2` |
| `51166` | `51268` | `ais` | `h2` |
| `51269` | `51270` | `TeleAgent` | 未见扩展 |
| `51272` | `51273` | `TeleAgent` | 未见扩展 |

### 两端的协议观察

两端都有不同进程建立独立 TLS 连接。两端的启动样本都有服务端在可见握手中选择 `h2` 和 `http/1.1` 的例子。两端同模型样本中的 9 条目标握手均观察到 TLS 1.2 的 ServerHello。这里使用服务端选定的版本判定，ClientHello 中声明支持 TLS 1.3 只表示能力。未见 ALPN 的会话不据此判定为 HTTP/1.1。捕获过滤条件内未见 UDP 443。

**连接与请求是不同的计量单位。** 加密抓包能确认目标域名、TCP 会话、TLS 握手、可见 ALPN 和进程归属。聊天任务可能复用既有连接，某条新连接也可能服务于后台操作。这里没有把某条握手认定为聊天请求本身，也没有从包大小推导 HTTP 请求数、SSE 事件数或模型标识。

## 3. 反代回环实测

```mermaid
flowchart LR
    CLI[兼容 API 客户端] -->|本地 HTTP/1.1| G[teleagent2api]
    G -->|HTTPS 模拟上游| M[回环模型服务]
    M -->|对话 SSE| G
    G -->|兼容 SSE 或 JSON| CLI
```

测试以 `chat-pro` 作为模拟网关的样例模型标识，使用同一句提示词。模拟上游将 `PONG` 分成 `PO` 和 `NG` 两段，随后发出用量记录和 `[DONE]`。本地客户端通过普通 HTTP 请求进入该提交的路由与转换代码。TShark 确认本地入口为 HTTP/1.1，模拟上游通过 TLS 1.3 握手，测试服务端确认 HTTP/2。HTTP/2 是这个模拟服务实测的协商结果，无法据此判定生产反代出站协议。

| 测试请求 | 本地 HTTP | 本地响应 | 模拟上游调用 |
| --- | --- | --- | --- |
| `GET /v1/models` | 200 | JSON，返回 `object` 和 `data` | 1 次模型目录请求 |
| `POST /v1/chat/completions`，`stream:true` | 200 | SSE，2 条文本增量、1 条用量记录、`[DONE]` | 1 次 |
| 同一接口，`stream:false` | 200 | JSON，聚合文本为 `PONG` | 1 次，上游仍为 SSE |
| 同一接口，`stream:false` 且请求头接受 `text/event-stream` | 200 | SSE，共 4 条 `data:`，以 `[DONE]` 结束 | 1 次 |
| `POST /v1/responses`，`stream:true` | 200 | 9 条具名 SSE 事件，以 `response.completed` 结束 | 1 次 |
| `POST /v1/responses`，`stream:false` | 200 | JSON，聚合文本为 `PONG` | 1 次 |
| `POST /v1/messages`，`stream:true` | 200 | 7 条具名 SSE 事件，以 `message_stop` 结束 | 1 次 |
| `POST /v1/messages`，`stream:false` | 200 | JSON，聚合文本为 `PONG` | 1 次 |
| `POST /v1/messages/count_tokens` | 200 | 本地估算，JSON 含 `input_tokens` | 0 次 |
| `POST /v1/responses`，非法 JSON | 400 | JSON 错误 | 0 次 |

模拟服务收到 1 次 `GET /superCowork/sapi/api/v1/model-options` 和 7 次 `POST /superCowork/sapi/api/v1/chat/completions`。7 次 POST 均为 `stream:true`、`Accept: text/event-stream`，文本按消息内容数组编码。3 种 JSON 响应都成功合并 `PO` 与 `NG`。仓库旧报告关于 `stream:false` 无法聚合的记载已过时。另运行了仓库现有的 6 个兼容层测试，覆盖工具历史、交错流式调用、截断流、令牌估算和 Responses 命名空间，全部通过。未修改生产代码。 [路由](api.go#L23) · [请求转换](main.go#L218) · [Chat Completions 输出](main.go#L277) · [Responses 与 Messages 输出](completion.go#L131) · [旧报告](ANALYSIS.md#L216)

## 4. 三方对照与结论范围

| 维度 | WSL 客户端 | Windows 客户端 | teleagent2api |
| --- | --- | --- | --- |
| 发起方式 | GUI 新任务 | GUI 新任务 | 本地 OpenAI / Anthropic 兼容 API |
| 本机链路 | `ais` 与 `127.0.0.1:4397` 本机运行时通信 | `ais` 与 `127.0.0.1:4398` 本机运行时通信，另有 `127.0.0.1:7890` 代理 | Go 服务处理 `/v1/*`。测试未启动 TeleAgent 或 `ais` 作为反代的请求处理组件 |
| 外联观察位置 | WSL `tun0` 上的目标 TLS | 物理 WLAN 和代理回环接口上的目标 TLS，可进行跨接口配对 | 仅在回环验证网关到模拟上游的 HTTPS |
| 同模型对照 | `Kimi K3.1 Pro` 界面收到 `PONG`，4 条可见目标新握手 | `Kimi K3.1 Pro` 界面收到 `PONG`，5 条可见目标新握手，都能与代理回环配对 | 合成 `chat-pro` 样例验证请求转换和 SSE/JSON 输出 |
| 应用层证据 | 界面任务结果及所选模型，云端 HTTPS 应用层未解密 | 界面任务结果及所选模型，云端 HTTPS 应用层未解密 | 本地 HTTP 报文、模拟服务观测与 SSE/JSON 断言 |

包数受采集窗口、过滤范围、位置和后台既有连接影响。例如 Windows 的代理回环过滤器只取连接控制标志和匹配 TLS 记录起始的报文，无法与 WLAN 或 WSL 做字节量对比。两端采集时钟也出现偏移。现场抽查 Windows 时钟比 WSL 快约 6–7 秒，WSL 两次对话抓包均出现非单调时间戳。因此跨接口关联使用握手内容和套接字归属，未用时间近似匹配，也未用抓包时刻推断端到端延迟。WSL「智能」轮次的 `2.3 秒` 是 UI 自身显示值。

本轮对真实官方客户端的结论覆盖网络路径、进程归属、可见 TLS/ALPN 和 GUI 结果。生产云端的 HTTP 方法、URL 路径、请求头、载荷、状态码和 SSE 事件实测仍为空缺。模拟验证无法回答这些字段在生产云端是否与官方客户端一致，也无法确认反代静态版本标记 `3.0.0-rc.1` 目前是否被生产接受。 [静态版本值](main.go#L26)

## 5. 真实请求补测

### 操作与判定口径

同日约 20:04–20:07 PST，Windows 与 WSL 各新建一个任务，使用 `Kimi K3.1 Pro`，依次提交 `Reply with PONG only. Do not use tools.` 和 `Reply with PING only. Do not use tools.`。第二条消息追加在第一个任务中。两端界面均显示 `PONG`、`PING` 及完成状态。WSL 在第一次提交前由「智能」切换到 `Kimi K3.1 Pro`，补测结束后恢复「智能」。测试任务留在客户端历史中。

每个平台同时采集目标云端 TLS 和官方应用本机回环接口。WSL 在 `loopback0` 上观察 `4397`，Windows 在 Npcap Loopback 上观察 `4398`。本机应用层只导出帧号、时间、TCP 流、端口、HTTP 方法、状态码和内容类型等元数据，不记录 URL、头部集合和消息正文。WSL、Windows 按各自时钟标记点击提交，取点击附近至标记后 8 秒为每轮观察窗，Windows 向前留 350 毫秒以覆盖 GUI 脚本在点击后标时的偏移。WSL 抓包出现约 5–7 秒的时钟回退，所以连接归属依据帧顺序、端点和握手字段，时间窗口只用于限定统计范围。

### 本机任务接口与云端连接

| 平台与真实操作 | 观察窗内本机 HTTP 请求 | 本机 `POST → 204` | 目标新 TLS 握手 | GUI 结果 |
| --- | --- | --- | ---: | --- |
| Windows 首轮 | 36 `GET`、3 `POST`、1 `DELETE` | 1 次，回环 TCP 流 `0` | 2 | `PONG` |
| Windows 追加 | 12 `GET`、1 `POST` | 1 次，回环 TCP 流 `4` | 1 | `PING` |
| WSL 首轮 | 13 `GET`、2 `POST` | 1 次，回环 TCP 流 `0` | 2 | `PONG` |
| WSL 追加 | 17 `GET`、1 `POST` | 1 次，回环 TCP 流 `0` | 1 | `PING` |

- **本机接收与回复完成是不同事件。** 两端每条测试消息提交附近，都有一个发往本机运行时、随后收到 `204 No Content` 的 `POST`。`204` 返回后，还能看到更多本机 `GET`/`200` 和外联 TLS 活动，界面随后显示实际回复。本机元数据没有可识别的 SSE 响应。WSL 界面显示首轮和追加分别用时 4.0 秒、4.4 秒，这两个值来自客户端界面，不能与本机 HTTP 处理时间或反代的模型首字延迟等同。
- **本机连接和部分外联流跨轮次承载数据。** WSL 的两个 `204` 都在本机 TCP 流 `0`，源端口 `47724`；Windows 首次在流 `0`、源端口 `51280`，追加在流 `4`、源端口 `64035`。Windows 的流 `0` 和流 `4` 都跨轮次承载其他本机 HTTP 活动。每个平台都至少有两条外联 TCP 流跨轮次出现带应用数据类型的 TLS 记录。本轮外联抓包缺少模型 HTTP 请求到具体流的映射，第 19 节另用独立样本核验了模型请求所在连接。
- **每轮都有新外联，也有已存在连接的活动。** Windows 首轮与追加轮的 3 条新目标握手均能通过 ServerHello 随机值在 WLAN 与 `7890` 回环两处配对，回环连接都归属 `TeleAgent` 运行时。WSL 的 3 条新目标握手由 `ss` 归属到 `TeleAgent` 运行时，并经 `tun0`。这 6 条握手的 ServerHello 都没有可见 ALPN 扩展。匹配到应用进程和目标域名，仍不足以还原云端请求方法或 SSE。
- **空闲和新建任务也会产生活动。** Windows 在点击「新建任务」后、输入首条测试提示词前，已看到 3 条目标 TLS 新握手、本机的 `GET`/`POST` 及一个 `204`。因此单凭 `204` 或某次新握手无法识别用户提交。Windows 采集尾部还看到 6 条未配对的目标握手，距追加提交约 21–23 秒，未计入对话轮次，也未判定为直连。WSL 切换模型的观察区间已有本机 `GET`/`200` 和既有 TLS 流活动，未观察到可独立归因给切换动作的新目标握手。

### 当前反代程序的真实回环 HTTP

从同一提交重新编译 `teleagent2api`，在只启用 `lo` 的隔离网络命名空间启动实际程序，使用合成启动状态。`curl` 通过真实 TCP 连接发起以下请求，测试时未连接模拟上游，也未加载官方客户端登录状态。

| 真实回环请求 | 结果 |
| --- | --- |
| `GET /health` | HTTP/1.1 `200`，返回 `{"status":"ok"}` |
| `POST /v1/messages/count_tokens`，文本与首轮官方测试相同 | HTTP/1.1 `200`，返回 `{"input_tokens":35}`。这是本地估算 |
| `POST /v1/responses`，非法 JSON | HTTP/1.1 `400`，返回 `invalid_request_error` |

官方客户端的真实提交表现为本机任务接口快速返回 `204`，回复另行到达界面。反代的真实本地探针确认 `/v1/*` 的本地处理入口。第 3 节进一步用模拟上游证实，完成请求的正文会通过同一个兼容 API HTTP 响应返回 SSE 或 JSON。当前工作区的生产出站实现使用桌面会话和客户端签名，未发现独立的官方 API 接入配置。本轮生产云端对话由官方客户端发起，反代生产上游的响应和兼容性依然没有实测证据。

### 补测证据索引

| 采集结果 | 规模 | SHA-256 |
| --- | ---: | --- |
| Windows WLAN | 1567 帧 | `4e197339fa7e301260594f703de35def45911e17a93deef7a5f1691d1b624110` |
| Windows 代理回环 | 603 帧 | `f7c3bdb154f5f28ea7d35692588de1c27c78e5cc2488d95dced4148d71087e50` |
| WSL `tun0` | 1162 帧 | `d96bc87c58adf5d6b14c9babdcc65b8b6fed7eaf9b2231a97e1f405ab2322545` |
| Windows 本机 HTTP 字段流 | 182 行 | `0e567ff6b74ad28bdb31714a580d2c88d3382b13dee8a832d198d153909c7a31` |
| WSL 本机 HTTP 字段流 | 260 行 | `6e4f90cecf26fbd9d51921893473795592f6053f0d69b3c3d211e4deea21c082` |

用于复核的本机 `204` 帧号为 Windows `679` 与 `1576`、WSL `399` 与 `674`。此处帧号各自仅在对应的本机采集内有效。云端 REA Evidence ID 为 Windows WLAN `ev_13c81915a5c8d6ef9b022192808da09ea49a51c06b7308b0b57bf5c32d1a7e7b`、Windows 代理回环 `ev_f6c5cc943c2247b2d3b295d8d90bcf2d8872066704c8755a5518b85ba010c555`、WSL `tun0` `ev_0bd02b9bef6ed95c7bf1e688b1dd8c8528f5d5b7a554a64ad4a421edfcfd1424`。

## 6. 分层指纹复核

2026-12-06 20:24–20:26 PST，再次分别操作 Windows 3.2.0-rc.1 与 WSL 3.1.1，用同一 `Kimi K3.1 Pro` 任务发出 `PONG`、`PING` 两轮请求。两端界面都收到对应答复。本轮 Windows 仍使用已配置的 `mihomo`，WSL 选回合测前的「智能」后结束。记录只保留可复核的协商字段、标准指纹的分组关系与公开证书指纹。

### 6.1 生产客户端的传输和 TLS 指纹

| 采集位置及归属 | 目标新握手 | TCP 主动建连 SYN | ClientHello ALPN | ServerHello ALPN |
| --- | ---: | --- | --- | --- |
| WSL `tun0`，Electron | 1 | MSS 1460，窗口扩展位移 10，SACK、时间戳 | `h2`、`http/1.1` | `h2` |
| WSL `tun0`，`ais` | 1 | 同一 WSL SYN 形态 | `h2`、`http/1.1` | `h2` |
| WSL `tun0`，任务运行时 | 4 | 同一 WSL SYN 形态 | 未见 | 未见 |
| Windows 代理回环与 WLAN 配对，Electron | 1 | 两处均观测到 MSS 1460、窗口扩展位移 8、SACK，未见时间戳 | `h2`、`http/1.1` | `h2` |
| Windows 代理回环与 WLAN 配对，`ais` | 1 | 同一 Windows 配对 SYN 形态 | `h2`、`http/1.1` | `h2` |
| Windows 代理回环与 WLAN 配对，任务运行时 | 4 | 同一 Windows 配对 SYN 形态 | 未见 | 未见 |
| Windows WLAN，归属 `mihomo`，未配对至应用回环连接 | 1 | 同一 Windows WLAN SYN 形态 | `h2`、`http/1.1` | `h2` |

表中 13 条 ClientHello 均宣告支持 TLS 1.3 和 1.2，13 条匹配的 ServerHello 均选择 TLS 1.2 及 `TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256`。没有宣告 ALPN 的 8 条任务运行时握手无法通过握手直接区分承载的 HTTP 版本。采集过滤范围内没有观测到 UDP 443。表中 TCP 参数只覆盖绑定到目标握手的主动建连 SYN，Windows 其余回环流也见过其他窗口扩展值。

Windows 有 6 条应用握手通过相同 ServerHello 随机值跨接口配对，TCP 端点在两个采集点分别建立。相同的 TLS 握手内容和不同的 TCP 端点共同证明样本通过现有代理转发。剩余 1 条 WLAN 会话可归属 `mihomo`，证据不足以关联到某次用户提交。WSL 和 Windows 在两轮提交窗口之间分别观测到 2 条和 3 条仍承载 TLS 应用记录的既有流。首轮 WSL 窗口除 2 条任务运行时新握手，还观察到 1 条 `ais` 新握手，因此云端连接数会受到并发客户端活动影响。

两端各有 5 条握手可完整提取服务端公开叶证书，10 张叶证书的 DER 字节完全一致。证书 CN 为 `*.teleai.com.cn`，颁发者为 `TrustAsia TLS Pro RSA CA 2025`，有效期为 2025-12-23 00:00:00 至 2027-01-21 23:59:59 UTC。叶证书 SHA-256 为 `68d72cedd5430a27a09204d86366992f0ed06c690a5bbef6ac3e1cc33ee44f77`，SPKI SHA-256 为 `10d024763e5db0d3aa6207ac1286c7743a89345b544afeecc754045b767ebd32`。另 3 条未提取到叶证书，现有证据不足以判断它们是否使用会话恢复。

### 6.2 JA3、JA4 与 JA3S 一致性

同一版本的 TShark 4.2.2 解码这 13 组 ClientHello 和 ServerHello，得到 5 种 JA3、4 种 JA4 和 3 种 JA3S。以下按可归属的进程跨平台比较。

| 进程 | Windows / WSL 样本数 | JA3 | JA4 | JA3S |
| --- | --- | --- | --- | --- |
| Electron | 1 / 1 | 不同 | 相同 | 相同 |
| `ais` | 1 / 1 | 相同 | 相同 | 相同 |
| 任务运行时 | 4 / 4 | 相同 | 按平台形成两组 | 相同 |

Electron 的两个样本在去除 GREASE 后，扩展成员一致、顺序不同。任务运行时的两个平台样本具有相同的可见 ALPN 形态和服务端协商结果，第 18 节使用 `ja4_r` 复核了 JA4 所用签名算法列表的实际差异。Electron 和 `ais` 在本节每端各有一次进程归属采样，操作系统和应用版本在设计上同时变化。Windows 额外的 `mihomo` 样本与 Electron 同属一个 JA4 和 JA3S 组，JA3 单独成组。

### 6.3 真实本机 HTTP 与运行时日志交叉确认

| 官方客户端采集接口 | 可解码 HTTP 请求 | 状态码 | 有内容类型的响应 |
| --- | --- | --- | --- |
| Windows `127.0.0.1:4398` | HTTP/1.1，65 `GET`、6 `POST`、1 `DELETE` | 69 次 `200`、3 次 `204` | 69 次 JSON |
| WSL `127.0.0.1:4397` | HTTP/1.1，108 `GET`、6 `POST`、1 `DELETE` | 112 次 `200`、3 次 `204` | 112 次 JSON |

两处均未在这些已解码响应中观察到可见的 SSE 或 `Transfer-Encoding: chunked`。对官方运行时普通日志只提取事件名、方法和状态进行交叉核验。两端两次真实对话都记录了 `SendMessage` 调度，以及本机 `prompt_async` 操作的 `POST → 204`。额外的 `204` 分别出现在 Windows 新建任务阶段和 WSL 恢复模型选择阶段。这些证据把任务操作与本机 HTTP 状态关联起来，云端完成请求的状态与格式仍由加密连接保护。

### 6.4 反代默认出站传输矩阵

从提交 `3d05a89` 用 Go 1.27.4 构建真实反代程序，保留原有默认 `http.DefaultClient`。在只有回环接口且没有默认路由的独立网络命名空间内，将固定上游域名在私有 hosts 中映射到本地 HTTPS 服务。使用合成启动状态和只对该进程生效的测试 CA。每组发送 3 次真实本地 Chat Completions HTTP 请求，18 次均获 HTTP/1.1 `200`、`text/event-stream`、分块传输及 `[DONE]`。反代出站 ClientHello 均宣告 `h2`、`http/1.1` 以及 TLS 1.3、1.2。选定协议由模拟服务端和握手证据交叉确认。

| 上游响应行为 | 实际协商 | 3 次请求使用的反代出站 TCP 连接 | 抓包帧数 |
| --- | --- | ---: | ---: |
| 完整发送 SSE 并正常结束 | HTTP/2、TLS 1.3 | 1 | 73 |
| 完整发送 SSE 并正常结束 | HTTP/2、TLS 1.2 | 1 | 74 |
| 完整发送 SSE 并正常结束 | HTTP/1.1、TLS 1.3 | 1 | 58 |
| 完整发送 SSE 并正常结束 | HTTP/1.1、TLS 1.2 | 1 | 58 |
| 刷出 `[DONE]` 后再保持响应打开 250 毫秒 | HTTP/2、TLS 1.3 | 1 | 78 |
| 刷出 `[DONE]` 后再保持响应打开 250 毫秒 | HTTP/1.1、TLS 1.3 | 3 | 90 |

反代遇到 `[DONE]` 后结束本地输出。延迟关闭组在 HTTP/1.1 下捕获到反代先发 FIN，每次请求重新建连。对应 HTTP/2 组在同一 TCP 连接上完成 3 次请求，抓包窗口未见出站 FIN/RST。并发情况与生产上游响应结束方式不在这组观测范围内。 [SSE 终止逻辑](main.go#L277) · [默认 HTTP 客户端调用](main.go#L328)

另以 TLS 1.3 和 HTTP/2 复跑一次，两个本地请求均返回 `200` 与 SSE `[DONE]`，复用同一条出站 TCP 连接。该连接的 ClientHello 在 JA3 和 JA4 两项分别与 13 条官方样本取交集，两项匹配数均为 0。该结果只适用于本次反代 Go 构建、直连隔离上游的样本与已采集的官方样本。复核抓包共 53 帧，SHA-256 为 `fa91e17621f3e496fd67f27ada48f3fb62e6dcc92be33e7215a4407f4db9a62b`，REA Evidence ID 为 `ev_4f5ef19cf3c08152e94ee4c3e9b1b1e6ce6661176a9f1c8d526978d874a0fc6b`。

### 6.5 确认范围与证据

| 指纹层次 | 证据范围 | 状态 |
| --- | --- | --- |
| DNS、IPv4 路径、TCP SYN 选项、代理转发与归属 | 两个真实客户端的目标域名与已观测接口 | 已确认 |
| TLS 版本和密码套件、可见 ALPN、叶证书、JA3/JA4/JA3S 分组 | 两个真实客户端，按进程及采集位置区分，叶证书覆盖 10 条握手 | 已确认所列样本 |
| 官方本机 HTTP、任务提交和状态、连接复用 | 回环口元数据、普通运行时日志和图形界面 | 已交叉确认 |
| 反代实际入口和默认 HTTPS 出站指纹 | 真实反代进程、隔离上游的四种协商组合及两种响应结束方式 | 已确认隔离样本 |
| 官方云端 HTTPS 的应用层与反代生产云端出站 | 本节仅覆盖隔离反代和官方客户端 TLS。第 7 节补充 Chromium 应用层，第 8 节补充反代生产握手 | 见第 7、8 节 |

官方客户端此次采集快照如下。帧数包含过滤范围内的 TCP 控制报文和背景连接。

| 采集位置 | 帧数 | SHA-256 |
| --- | ---: | --- |
| Windows WLAN | 954 | `33d6482143e9f559f62661c5f80640fdff78fab85c46ba779a08f84233d01683` |
| Windows 代理回环 | 377 | `1ee1b71d6a736bea3cf739afd6dc7022eaa420f0d7abae7d671ed3c2be60d791` |
| WSL `tun0` | 1029 | `5efcc0c50dd6ebfe250bfbda5b3a5af37685b0f3d6d7318d6df6881d3de4bdf7` |
| Windows 本机 HTTP 字段流 | 144 行 | `a4e468aab2026048843e6a624c4477bbd29f0a01fd2a2a64f45669392dd68e21` |
| WSL 本机 HTTP 字段流 | 230 行 | `a6f895e5305fef90ff3b70335eadc2b756fbdb57616f6a5be8f714919befb6be` |

REA Evidence ID 为 Windows WLAN `ev_524c524a8cafb41bf4d863dd18803943c5362bddc2c6ca8f3bc076ec83925d52`、Windows 代理回环 `ev_14a585c25cfdfee16ba34f59262f340d2698b0294d5df945e01dc18a94aa1455`、WSL `tun0` `ev_faf064f54364cc32dda0133584ac87c6214a5615fddb01c9ea0e3874fbf37900`。

反代矩阵按上表顺序保留以下抓包标识。

| 上游协议与响应结束方式 | 抓包 SHA-256 | REA Evidence ID |
| --- | --- | --- |
| HTTP/2，TLS 1.3，正常结束 | `dda1080c95839b3567787be9fdecc31d9f59c556493eff49df9acfe3c27d73a2` | `ev_ab8a41299cf9e1114a4ed4b4c00f8e4aa63d9e082005c431fc246ec02bd73441` |
| HTTP/2，TLS 1.2，正常结束 | `e6d6c00a8a73048501868f3971e861efadfcf96f93d97a01a5a81d1a34d09015` | `ev_2364be9610bb084b2f69bd3cfb9ef16db65b6204c981f3ebbc4fb55ea3177632` |
| HTTP/1.1，TLS 1.3，正常结束 | `fd691592aed8f7c7451399ebb42d22d6c26cdfd47c63d0e077322dbd29ed0ea1` | `ev_0dd0de8d74b68af0db2e78ff59d3caf93d3dea21cdc005f9f4b0485087cc36bc` |
| HTTP/1.1，TLS 1.2，正常结束 | `dddd8f878aafabe82dc8cb6c74a59c3b584e392f4e24ac130d13785ea957f9a9` | `ev_f7053ac0a0382720e6d974fec0cb93f9fa8ff57c6ad590d3208f6d436ebc2f44` |
| HTTP/2，TLS 1.3，延迟结束 | `934ef48cce40d77017b297adf6e88559cb3f62e46382925d71b58e4dfdbc2b9d` | `ev_d582e743194376a2fa0bb7ca2f8bc32a0ecf432fe7b7c839a221d8472b1d0862` |
| HTTP/1.1，TLS 1.3，延迟结束 | `1d1d9d0b541623a723b98583678fae9901c67cb73dbf815ba8af1676d6747a4b` | `ev_5d56216d0419acde7487d769da792e525a6b8b6b09cf5aca4d3ee7b6e0b9ea1f` |

## 7. 真实生产请求的 Chromium 应用层诊断

### 7.1 操作和采集边界

2026-12-06 20:37–20:41 PST，先后重启 WSL 3.1.1 和 Windows 3.2.0-rc.1 的官方客户端，在原有登录会话中通过各自 GUI 提交 `Reply with PONG only. Do not use tools.`。两端均实际显示 `PONG`。启动时在 Electron 中启用 `HeavilyRedacted` NetLog，同时用 Wireshark `dumpcap` 抓取目标 443 流量。生产目标、TLS 信任设置和代理设置沿用原有环境，本轮没有使用模拟服务或测试证书。Chromium 的这种捕获模式通过字段白名单去除主机、URL、HTTP 头及附带的私有数据。 [Chromium NetLog 模式](https://chromium.googlesource.com/chromium/src/+/HEAD/net/log/net_log_capture_mode.h) · [Chromium 字段白名单](https://chromium.googlesource.com/chromium/src/+/refs/tags/145.0.7618.0/net/log/net_log_heavily_redacted_allowlist.h)

### 7.2 真实 HTTP/2 请求与响应头事件

按 NetLog 的 `URL_REQUEST` 来源 ID 关联 `URL_REQUEST_START_JOB`、`HTTP_TRANSACTION_HTTP2_SEND_REQUEST_HEADERS` 和 `HTTP_TRANSACTION_READ_RESPONSE_HEADERS`。三个事件均出现才计入已观测到请求方法和响应头接收的交换。源 ID 只在各自日志内有意义。

| 官方客户端 | 可解析 NetLog 事件 | HTTP/2 交换 | 记录到初始化的 HTTP/2 会话 | 提交附近的原统计窗口 |
| --- | ---: | --- | ---: | --- |
| WSL | 5380 | 33 次，24 `GET`、9 `POST` | 2 | 3 `GET`、4 `POST` |
| Windows | 5767 | 46 次，33 `GET`、13 `POST` | 2 | 3 `GET`、5 `POST` |

原统计把 Windows 启动到提交前的活动计为 30 次 `GET`、7 次 `POST`。WSL 提交附近的时窗为历史近似值，缺同期跨时钟的校准，见第 16.2 节。提交附近确实存在 Chromium 应用层流量，时窗中的 `POST` 数量同时包含后台和界面操作，不能逐条归给模型调用。各端目标抓包还各有 4 条在服务端握手中选中 `h2` 的 TCP 流。脱敏 NetLog 没有保留可把 33 或 46 次交换逐条对应到域名与 TCP 流的字段，因此不把这两类计数合并。Windows NetLog 完整关闭，WSL 文件缺少最终的 JSON 封尾，仅从其中语法完整的事件逐条统计。

### 7.3 Go 进程归属及剩余生产证据

检查两端实际运行路径对应的二进制构建元数据。两端 `ais` 都由 `go1.26.0` 构建，任务运行时 `TeleAgent` 都由 `go1.26.5` 构建。它们以独立进程运行。在第 6 节，任务运行时的归属来自套接字与进程表。第 7 节的 HTTP/2 请求与响应头证据来自 Electron 自身，两种观测覆盖的是不同的进程。

| 运行二进制 | 构建工具链 | SHA-256 |
| --- | --- | --- |
| WSL `ais` | `go1.26.0` | `11b59c0c9b6e3a6f32f3455127630f96372954d8479a4454d0e592a11485d349` |
| Windows `ais.exe` | `go1.26.0` | `5ed4d0a677f018b589b8626af59efff7b9a6b106ee63ed1c7eb5b68b36d58b30` |
| WSL 任务运行时 `TeleAgent` | `go1.26.5` | `26f1008b4066c45a1eb5f193261d5aa78f1b4a5dab3c7040d924ec66c4c11b40` |
| Windows 任务运行时 `TeleAgent.exe` | `go1.26.5` | `77a8fc1d1f9f0e713303dcf6f0273ce644189ae9085f309102fa54375f2e031f` |

这轮新增的是实际 Chromium HTTP 方法、HTTP/2 和响应头到达的证据。脱敏日志的 79 次对应交换都未保留数字状态码、头部内容、消息正文或 SSE 事件。Go 模型任务运行时的生产 HTTPS 证据见第 9 至 12 节，`ais` 的生产 HTTP/2 证据见第 14 节。

核对了厂商的公开接入文档。官方 MaaS 接入要求订阅模型，并使用在 MaaS 控制台取得的 API Key。公开接入的主机为 `api-maas.teleai.com.cn`，当前反代代码固定访问的主机为 `agent.teleai.com.cn`。工作区及当前环境未发现两者之间可用于验证这一生产路由的独立授权配置。本轮的两次真实对话均由官方客户端发起。第 8 节补测了反代生产链路的 TCP 和 TLS。 [官方 TeleAgent 接入文档](https://www.teleai.com.cn/doc/efishKT14hYeEVR1FvYN/KoM0ZAIbiP6UkC0y1LHA) · [官方首次调用 API 文档](https://www.teleai.com.cn/doc/gWIMlX7SG3URnprakWGF/zBu7z5IBYuEJwcDsFB8g) · [当前反代上游配置](main.go#L28)

### 7.4 本轮证据索引

| 实际采集 | 规模 | SHA-256 |
| --- | ---: | --- |
| WSL Chromium 脱敏 NetLog | 5380 条完整事件 | `c3709045c9caa216fa63eb003916151eb854b364231fad027e7e68945f2508a3` |
| Windows Chromium 脱敏 NetLog | 5767 条事件 | `7c9a946d77fbb0c7a97378e241f3f193e604a135742fa7ded057c5801bc3012e` |
| WSL `tun0` 真实握手抓包 | 1136 帧 | `5cb6385c15d838768cd3ade3e68fcc61acc98d595a0a47eb546e14f4c12153f1` |
| Windows WLAN 真实握手抓包 | 1727 帧 | `cfb4b1c41e88af0738782876541d728e3e9ea316c92af2234a352032e45388f0` |

封存摘要的 REA Evidence ID 为 WSL `ev_845f55b31c773293e03e818724bac3c650c3197c18e55375f6c79a0ecf3e6b7f`、Windows `ev_35f9b3ee3bcbd268de805406b7b07b3b49cf1a3ab98d8a88a99a4fa612936295`。

## 8. 反代与官方客户端的真实生产握手对照

### 8.1 反代真实连接的身份与终止位置

2026-12-06 20:45 PST，从提交 `3d05a89` 编译实际反代程序，通过回环 HTTP 发起一次流式 Chat Completions 请求。程序调用原有默认 HTTP 客户端，使用系统 DNS 和原有 `tun0` 路由访问真实的 `agent.teleai.com.cn:443`。本次没有模拟 DNS、HTTPS 服务或服务器响应。使用显式本地测试启动状态，程序的证书根池仅包含独立测试 CA，并在执行前验证该根池只含一张预期证书。此配置使真正的生产证书验证失败，保证探针停在 TLS 握手阶段。 [默认 HTTP 客户端调用](main.go#L328)

| 观测项 | 实测 |
| --- | --- |
| 进程和捕获对应 | 系统调用跟踪捕获真实反代拨号 `198.18.0.16:443`，同一套接字的本地端口为 `48414`。Wireshark `tun0` 捕获中的客户端端口与之相符 |
| TCP 主动建连 | MSS 1460，窗口扩展位移 10，SACK、时间戳。与第 6 节在同一 `tun0` 位置观察到的官方 WSL 样本的这四项一致 |
| TLS ClientHello | SNI 为 `agent.teleai.com.cn`，宣告 TLS 1.3、1.2 以及 `h2`、`http/1.1` |
| 真实服务端 ServerHello | 选择 TLS 1.2、`h2`、`TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256` |
| 真实服务端证书 | 叶证书 SHA-256 `68d72cedd5430a27a09204d86366992f0ed06c690a5bbef6ac3e1cc33ee44f77`，与第 6 节两款官方客户端捕获的公开叶证书一致 |
| 握手终止 | 反代端发送 TLS 致命告警 `bad_certificate`（42）。归属该进程的 TCP 流有 21 帧，其中 TLS Application Data 记录数为 0 |
| 本地调用结果 | 回环 HTTP `502`，错误类型为 `upstream unavailable` |

可确认真实生产端点接受 TCP 连接并发回 ServerHello，也可确认它在本次握手中的协议选择。该连接在证书验证阶段终止，生产上游因此没有收到 HTTP 对话请求。本地 `502` 由反代生成。

### 8.2 两个版本的真实对话对照

20:48 PST，Windows 3.2.0-rc.1 与 WSL 3.1.1 分别以 `Kimi K3.1 Pro` 在官方 GUI 提交同一句测试提示词，两端均收到 `PONG`。各自捕获中筛得 5 条目标 SNI 的 ClientHello。Windows 的 5 条均能从物理 WLAN 与代理回环的 ServerHello 内容配对，其中 4 条经套接字表归属到 Electron、`ais` 或任务运行时。WSL 的 5 条在 `tun0` 上观测到，均有进程归属。样本涵盖首条对话前后的活动，握手计数不是模型调用次数。

| 生产对照 | 官方端 SNI 样本 | 与真实反代样本 JA3 匹配 | 与真实反代样本 JA4 匹配 |
| --- | ---: | ---: | ---: |
| Windows 3.2.0-rc.1 | 5 | 0 | 0 |
| WSL 3.1.1 | 5 | 0 | 0 |

相同公开证书、共有的服务端协商结果与不同的 ClientHello 指纹可以同时成立。这里的 JA3、JA4 结论来自双方直接连到生产服务的实际样本，独立于第 6 节的隔离上游实验。两端官方 GUI 的受测会话也未通过常规开发者工具快捷键提供可用于读取独立 Go 运行时状态码的界面。生产 HTTP 请求头、载荷、数字状态码与 SSE 的完整对照，仍缺官方 Go 运行时或服务端的可授权记录，以及反代的真实生产 HTTP 交换。

### 8.3 证据索引

| 真实采集 | 帧数 | SHA-256 | REA Evidence ID |
| --- | ---: | --- | --- |
| 反代生产传输，WSL `tun0` | 24 | `bfabffd2206b15c9abe0b512346d14e512960718076f82b22f7f6a0a7d7283dc` | `ev_740973fd12b60445b60bbf1d7efce44bb2c3cd2a180b4deb39545f89d58aa2cc` |
| 官方 WSL，`tun0` | 975 | `41d2c2b634e996a800b20196df5385eda7683ef0d895e568f5c6f0b5b137bae6` | `ev_06110e8c9054a5a9493089b7be08e041759df85dd697473b6951d43bee38f2c8` |
| 官方 Windows，WLAN | 549 | `3b17aa332015f7b0323e18737baa086915b961d9e3eb1575bf4588de558806a4` | `ev_bbd02778aab39323fdb2863001a53072f8f781b80cc379a2941d81cec220c0c5` |
| 官方 Windows，代理回环 | 199 | `2a5356446d29da6237a3033ab3d14443ec2f81d6c54be8a1a470ccac17f113a9` | `ev_59413f533cfa400b0b13926566db7e406037969c89c9223cbdb5a2233934ffb6` |

### 8.4 官方客户端的本地日志包

在 WSL 官方客户端按桌面端手册的「日志打包」流程，将本轮 **单个测试任务** 的对话日志保存至 Linux 本地桌面目录，另单独保存一个运行日志包。Windows 桌面目录指向 OneDrive，所以本轮本地归档检查仅在 WSL 执行。 [TeleAgent 桌面端用户操作手册，第 4.2 节](https://www.teleai.com.cn/doc/7czHMDStGDQr1JsAMKcZ/Gik5VRTWAer7xDrqNBS7)

| 归档 | 可复核结果 | SHA-256 |
| --- | --- | --- |
| 单任务对话日志 | 1397 字节，1 个 JSON 成员，确认同一测试提示词和实际 `PONG` 回复。该成员没有生产主机、HTTP 状态或 SSE 记录 | `44cf3b666cef5a3e54b59ad25eb95627460d98b6b649c618bb74f0961235a9a7` |
| 运行日志 | 2,773,205 字节，9 个 `.log` 和 1 个 `.txt`。核对 20:45–20:54 PST 时间范围内 6173 行，找到 10 行本机任务操作和 12 行目标域名引用，未检出与目标域名关联的模型完成或 HTTP 状态记录 | `c005936723b5fed6ad60200310fdd7b696bf6e9c091b6d0e5f3ae9dd9aa445a4` |

这两个真实官方导出件侧面确认任务提交与最终答复，并验证了本地诊断资料的覆盖边界。完整的生产应用层对照仍需能够把 HTTP 状态、响应协议和事件关联到该模型调用的授权记录。

## 9. 官方 Go 运行时的真实生产 HTTP

2026-12-06 20:58–21:07 PST，对两款官方客户端发起正常 GUI 对话。观测对象是独立的 Go 任务运行时。WSL 采用 Linux tracefs 用户态探针，只采集请求方法匹配、HTTP 数字字段、进程内对象关联值和套接字描述符。Windows 采用已安装的 Microsoft CDB 硬件执行断点，仅在已解析的标准库响应属于目标主机的 `POST` 时输出方法分类、状态、协议版本、长度和传输编码项数。两条路径均沿用正常登录态和网络设置，状态证据来自运行时正常解析后的响应。没有采集凭据、请求或响应正文、完整 HTTP 头或 SSE 内容。 [Linux 用户态探针](https://docs.kernel.org/trace/uprobetracer.html) · [Microsoft CDB](https://learn.microsoft.com/en-us/windows-hardware/drivers/debugger/cdb-command-line-options)

| 场景 | 生产 HTTP 证据 | 对话级证据 |
| --- | --- | --- |
| WSL 3.1.1，新 `Kimi K3.1 Pro` 任务 | 采样窗口内解析出两次 `HTTP/1.1 200`。同一 Go 连接对象与协程的读事件关联到两个发往目标端口 443 的进程套接字，源端口 `47984`、`47992` 均可在真实目标 SNI 抓包中找到。这一轮没有采集方法字段 | 界面显示 `PONG` |
| WSL 3.1.1，同一任务追加 | 捕获一个 `POST`，通过同一请求对象关联到 `HTTP/1.1 200`、内容长字段 `-1` 及 1 个传输编码项。套接字源端口为 `46646`，远端为 `198.18.0.16:443`，抓包也观察到该流量 | 官方本地导出的单任务日志含两轮提示词和对应助手回复 `PONG`、`PING` |
| Windows 3.2.0-rc.1，新 `Kimi K3.1 Pro` 任务 | 对请求对象做精确的 `agent.teleai.com.cn` 主机与 `POST` 方法匹配后，获取 `HTTP/1.1 200`、内容长字段 `-1` 及 1 个传输编码项 | 界面确认了本次提示词提交。取证后原任务运行时退出，本轮的 GUI 答复未完整显示 |
| Windows 3.2.0-rc.1，恢复核验 | 客户端自动启动了新的任务运行时。核对新进程正在运行，且没有附加调试器 | 无调试器条件下新建任务，实际收到 `PONG`，界面显示完成 |

两个已匹配方法的生产 `POST` 均有 **HTTP/1.1 `200` 和 `Transfer-Encoding: chunked`** 的证据。Go 1.26.5 的响应解析器识别分块编码后才会为该响应设置单元素的 `TransferEncoding` 字段。分块传输描述 HTTP 报文如何传输，单凭该字段无法判定 `Content-Type` 或 SSE 的事件边界。 [Go 1.26.5 响应传输解析实现](https://github.com/golang/go/blob/go1.26.5/src/net/http/transfer.go#L556-L620)

Windows 发生了诊断期间的中断。工具输出已记录到生产响应元数据，原运行时随后退出并由客户端自动拉起新进程。没有记录到足以确定退出原因的信息。恢复测试独立于调试器采样，因此两轮的 HTTP 元数据和 GUI 完成证据分别归属各自操作。

### 9.1 可复核证据

| 原始证据 | SHA-256 |
| --- | --- |
| WSL 新任务数值跟踪 | `55c5d70d51237ca29dfb74fa3ea1893ea7eac8e6fb56bc4d0d6ededd0b97c538` |
| WSL 新任务套接字取样 | `b13929d454006ef455a43e9feacd3534c1732d7e57a87e5fce8ec3885ac90686` |
| WSL 追加数值跟踪 | `563031917447f6587453a3a5fcd64856b14cf9fa862b411c65dd504ec6727fc7` |
| WSL 追加套接字取样 | `490e76bf0b11c828772693fbb583fcdd197901433f1d04cf78f292dfbd47082f` |
| WSL 官方单任务日志导出 | `26dfc3616988a614b4d17ac9dff4ba588b1e49787d324ee41b513eb38a800a61` |
| Windows CDB 数值输出所在日志 | `f4a4190ce63d8dfb9d6e379cc20f050a9b696300ad64dc9d6592a058597bf230` |
| Windows 恢复任务完成界面 | `fa04adfa8516291617dec3d9c35e1b535406ca7aaa58f8ca02f0178e01f55f01` |

| 真实抓包 | 帧数 | SHA-256 | REA Evidence ID |
| --- | ---: | --- | --- |
| WSL 新任务 `tun0` | 446 | `876141c186be8c0eb7b4cf2f8908453063b69f295dbe9150aa479831b23f75ce` | `ev_0f1030e4af0d333b1eee4dee1d581950c855caedc008e6afd8decd2e23efbb1c` |
| WSL 追加任务 `tun0` | 255 | `5dc9a689149c724c243fd6579f203c721f71cc093b69e30c834c83f7c90c06a2` | `ev_c455dfc7163cf637ab4d41a047786e11d87f7fc3fc0aa7f713225ccf593c188d` |
| Windows 取证轮次 WLAN | 500 | `190d80d33a6b4fa611238487b9dfa2824bca8f4a721215f5d9c852c748edb62b` | `ev_c27b685214260f517debff2d567e08a2bc979649bdcab01796c688f6e85f3dc3` |

第 7 节的 HTTP/2 属于 Chromium 进程。独立 Go 运行时在本节的生产样本使用 HTTP/1.1。第 8 节反代的真实生产握手收到了 `h2` 的服务端选择，随后在证书验证阶段终止。第 10、11 节补充两端官方 Go 运行时的生产 SSE 结构证据。

## 10. WSL 官方运行时的真实生产 SSE 帧

2026-12-06 21:16 PST，在 WSL TeleAgent 3.1.1 官方 GUI 中选择 `Kimi K3.1 Pro`，发起一次真实对话，请其输出 1 至 12。界面显示任务完成并返回了 12 个数字。观测期间使用原有的生产端点、代理和 TLS 信任设置。

### 10.1 生产响应与读取器的关联

对 Go 任务运行时正常工作时的标准库函数使用临时 tracefs 探针。先将实际写出的 `POST` 关联到同一个标准库请求对象，然后在 HTTP 响应解析、响应体包装和 `bufio.Reader.ReadBytes` 上关联同一响应对象与读取器。对读取结果仅以固定白名单识别 `data:`、`event:`、空行与 `[DONE]` 等协议标记。日志只保留匹配类别和关联元数据，没有记录 `data:` 之后的实际内容、请求正文或凭据。 [Linux 用户态探针](https://docs.kernel.org/trace/uprobetracer.html)

| 证据 | 实测 |
| --- | --- |
| 发起与响应 | 同一请求对象发出 `POST`，解析到 `HTTP/1.1 200`、`ContentLength=-1`、一个传输编码项。Go 1.26.5 对应该项的解析结果为 `chunked` |
| 进程和生产连接 | 同一读取协程和连接对象关联到 WSL 本地端口 `45392`，远端为 `198.18.0.16:443`，该端口在 `tun0` 上的 TLS ClientHello 携带 `agent.teleai.com.cn` SNI |
| 响应体来源 | 产生下表所有帧结构的 `bufio.Reader.ReadBytes` 调用来自同一读取器，该读取器关联值与这一个生产 HTTP 响应包装后的 Body 一致 |
| 相邻交换 | 同一窗口内还观测到另一条源端口 `45378` 的生产 `POST → HTTP/1.1 200`。它没有计入下表 |

### 10.2 实际帧结构

以最外层 `ReadBytes` 完成的 65 次调用计数，内层 `ReadSlice` 在读取同一批行时的记录不另计。

| 结构 | 已观测数量 |
| --- | ---: |
| 普通 `data:` 行 | 32 |
| 空行分隔符 | 32 |
| `data: [DONE]` | 1 |
| 单独的 `event:` 行 | 0 |

顺序为 **32 组单一 `data:` 行与空行**，随后是一个 `data: [DONE]` 标记。`[DONE]` 的读取发生在响应头解析后约 0.92 秒。该时差取自同一主机的单调时钟，指应用读取时刻，不能推断为服务端生成耗时。`[DONE]` 是这条流实际使用的应用层结束标记，空行分隔是 SSE 定义的事件边界。本次观测只覆盖客户端完成读取的行，终止标记后是否还有未消费字节无法据此判断。 [WHATWG SSE 解析规范](https://html.spec.whatwg.org/multipage/server-sent-events.html#event-stream-interpretation)

该轮未采集 `Content-Type`。第 11 节记录 Windows 的生产 SSE，第 12 节给出两端另一次真实请求的 `Content-Type` 对照。第 3 节中隔离反代的 SSE 输出用于检验本地协议转换。

### 10.3 证据索引

| 真实采集 | 规模 | SHA-256 |
| --- | ---: | --- |
| 官方 WSL `tun0` 抓包 | 414 帧 | `1bd62909c0567a161e9fbb8a9f2a4e4c4cbc7f2d927f6fa9812e4e9dcfaddd5b` |
| 官方 WSL 跟踪 | 1209 条事件，记录数与缓冲区条数一致 | `178b7ac56895a6d93e592e0fe133e55ad5dce88755591c72340ee2843f3029cc` |
| 运行时套接字归属采样 | 3177 行 | `51a0f6348edb8237774e539c6ac9e8f13bc5742eb8cb6691f3bbc796c4c52906` |
| GUI 完成界面 | 1 张 | `c102e97e9f1eb68d7dca6d37d22a11b83929f4a4284e6e31d41518632f2235d3` |

官方 WSL 抓包的 REA Evidence ID 为 `ev_745c53fd3d774220118a5003c194b210c8567c91d109030f920ce05cb5e02dc9`。源端口 `45392` 对应 `tcp.stream=3`。TCP 抓包用于核对目标与归属，帧数量来自正常客户端的结构化读取观测。

## 11. Windows 官方运行时的真实生产 SSE 帧

2026-12-06 21:26 PST，从 Windows TeleAgent 3.2.0-rc.1 的 `Kimi K3.1 Pro` 任务发起追加对话，使用与 WSL 对照相同的数数提示词。官方界面显示该轮完成并返回 1 至 12。流式请求使用现有登录态、网络配置及 TLS 信任设置。

### 11.1 响应与帧的对应关系

用 Microsoft CDB 的硬件执行断点观测独立的 Go 任务运行时。先精确匹配解析后响应对象的 `POST` 方法和 `agent.teleai.com.cn` 主机，只记录 `HTTP/1.1 200`、`ContentLength=-1` 及一个传输编码项。随后按同一响应 Body 的进程内关联值识别 `bufio.Reader.ReadBytes` 调用，仅输出 `data:`、`event:`、空行与 `[DONE]` 等分类，跟踪日志未输出正文或认证字段。Go 标准库在该响应中记录的单个传输编码项对应 `chunked`。 [Microsoft 硬件断点](https://learn.microsoft.com/en-us/windows-hardware/drivers/debuggercmds/ba--break-on-access-) · [Go 1.26.5 响应传输解析](https://github.com/golang/go/blob/go1.26.5/src/net/http/transfer.go#L556-L620)

| 同一生产响应体内的结构 | WSL 3.1.1 | Windows 3.2.0-rc.1 |
| --- | ---: | ---: |
| 普通 `data:` 行 | 32 | 21 |
| 空行分隔符 | 32 | 21 |
| `data: [DONE]` | 1 | 1 |
| 单独的 `event:` 行 | 0 | 0 |

Windows 同一响应从开始匹配到终止标记共记录 43 次结构匹配，顺序为 **21 组 `data:` 行与空行，随后是一个 `data: [DONE]`**。两端样本的帧边界和结束标记一致。帧数的差异来自两个独立生成的响应，单轮配对无法将它归因于客户端版本或操作系统。两端的运行时观测均只计到客户端读取终止标记为止。媒体类型的单项复核见第 12 节。

Windows WLAN 抓包同时看到该域名的三条新握手。三条均选用 TLS 1.2，两条协商 `h2`，第三条双方均未发送 ALPN。其 `tcp.stream` 分别为 `1`、`2`、`4`。CDB 根据 HTTP 请求对象直接确认目标主机及响应协议。本轮没有采样套接字源端口，因此抓包用于确认同窗口的生产连接，三条 TLS 流中哪一条承载了该响应没有逐条配对。

### 11.2 调试器分离与证据

终止标记触发了硬件断点清除，随后运行时继续执行。控制脚本未识别 CDB 在同一行输出的清除标记，等到观测时限后才用一次调试中断清除残留断点并分离。CDB 以状态 0 退出，`CheckRemoteDebuggerPresent` 返回 `false`，Go 运行时 PID `36452` 及启动时间在采样前后相同。分离后核对官方界面，该轮已显示完成。 [Microsoft 清除断点](https://learn.microsoft.com/en-us/windows-hardware/drivers/debuggercmds/bc--breakpoint-clear-) · [Microsoft 分离调试器](https://learn.microsoft.com/en-us/windows-hardware/drivers/debuggercmds/qd--quit-and-detach-)

| 真实采集 | 规模 | SHA-256 |
| --- | ---: | --- |
| 官方 Windows WLAN 抓包 | 318 帧 | `5f8385a906f233abd199ec3481c2d03f866db33fb595f1bc8e68994d719f3424` |
| CDB 结构分类跟踪 | 1 条匹配的生产响应，43 次结构匹配 | `6a49277c1c7c0c3790fd0efad19d3a6360005551923b1759a80abad46e8af911` |
| GUI 完成界面 | 1 张 | `38b42a6226e96880e83df805197b7b365400c1530856b891b52239f0172041d3` |

该 WLAN 抓包的 REA Evidence ID 为 `ev_76e340e770cbf4b003a3796fdf74ea51b5a248c28a82134574a6f50e00285834`。这轮补足了两端官方客户端 SSE 的可比样本。当前反代的生产 TCP/TLS 见第 8 节，向其上游发出的带业务负载的生产 HTTP 和 SSE 仍需相应的独立接入授权及实测记录。

## 12. 生产响应媒体类型复核

2026-12-06 21:29–21:33 PST，两端继续从官方 GUI 提交相同的 `Kimi K3.1 Pro` 数数请求。对已精确匹配 `agent.teleai.com.cn` 和 `POST` 的解析后响应，只读取 `Content-Type` 并与预设的媒体类型字面值做比较。其他头部值、媒体类型的任意参数文本以及消息正文都未输出。通过已配对的响应 Body 识别 SSE。 [Go 1.26.5 HTTP 响应对象](https://github.com/golang/go/blob/go1.26.5/src/net/http/response.go#L35-L126) · [Go 1.26.5 映射布局](https://github.com/golang/go/blob/go1.26.5/src/internal/runtime/maps/map.go#L190-L238)

- WSL 实测到两个精确命中主机和方法的 `HTTP/1.1 200` 分块响应，其中一个的媒体类型为 `application/json`。实际承载 SSE 的另一个为 `text/event-stream`，字符集 `utf-8`。后者同一响应体有 31 组 `data:` 行与空行，之后是以 LF 结尾的 `data: [DONE]`。GUI 返回 1 至 12 并显示完成。GDB 正常退出并分离，原运行时 PID `71550` 保持运行，`TracerPid=0`。本轮 WSL `dumpcap` 因普通用户没有 `tun0` 捕获权限而未生成抓包，媒体类型和帧的来源是已匹配的 Go 应用响应对象。第 10 节保留了独立一轮 WSL 的实际 `tun0` 抓包与套接字配对。
- Windows 21:29 的追加请求再次取得 `HTTP/1.1 200` 分块响应。固定媒体类型比较确认该响应使用 `text/event-stream` 并带有参数。该次观测用较窄的终止标记条件，录得 SSE 数据行及空行，界面正常完成，日志未将最后一行分类为结束标记。
- Windows 21:33 的独立复测将媒体类型和尾部分开分类。同一个 `HTTP/1.1 200` 分块响应的媒体类型匹配 `text/event-stream`、字符集 `utf-8`，读取了 15 组 `data:` 行与空行，随后是 LF 结尾的 `data: [DONE]`。GUI 正常完成，CDB 清除探针后以状态 0 分离，原运行时 PID `36452` 和启动时间保持一致。第二、第三次采样均未观察到运行时退出。

| 真实采集 | SHA-256 |
| --- | --- |
| WSL 媒体类型和 SSE 跟踪 | `ee059d7fef93ba7522cbbc92602882c63843c3248a87ae6f24574fd641fab5f9` |
| WSL 媒体类型复核的 GUI 完成界面 | `333d54e4ab3eafe16f1ff6662302b3891d464bb6189fdcc291b75bb5ea5b3c64` |
| Windows 21:29 CDB 跟踪 | `d6bc1613b5a6a7197843885062c788f4d3048907666412bab655a2453908551b` |
| Windows 21:29 WLAN 抓包，306 帧 | `e5727ef9dc4f2cfd6aeba9455f9e3f4827aee69988f734e7c3096d05169bcd16` |
| Windows 21:29 GUI 完成界面 | `aa4216d23a268dc99406b22e05fa1653153b299073cbe851711a5a980eb9abb0` |
| Windows 21:33 CDB 跟踪 | `a8e486abb72771fb812264cda1b6897f3a105fd96838a95d06dbd2588481e36b` |
| Windows 21:33 WLAN 抓包，311 帧 | `3b97fd198ef699b99a230d26e5fbdcf919206dfc77ead54c9942c6cb81536fc9` |
| Windows 21:33 GUI 完成界面 | `9952e59c9111993e204d17c3234a0c18e526a4271a06f8f64c5e7c0dbd48cb86` |

Windows 21:33 抓包的 REA Evidence ID 为 `ev_f319fa52d1c6beb294a66c04b936568c1e3bed272b8402947c92a00832e09f2d`。综合第 10 至 12 节，两个官方版本对受测请求采用相同的 HTTP 分块传输、媒体类型、SSE 分隔和结束标记。相同模型和提示词仍可产生不同数量的 `data:` 行，因此行数不适合作为这两个版本的固定指纹。

### 12.1 三方对照的证据边界

| 比较项 | 两端官方真实请求 | 当前反代真实生产链路 |
| --- | --- | --- |
| TCP、TLS ClientHello、JA3、JA4、证书和 ALPN | 已有两端控制模型后的实际样本 | 第 8 节有真实反代进程的 TCP/TLS 样本。第 13 节用同一默认传输对公开首页完成系统证书验证，取得两平台的指纹和 HTTP/2 帧 |
| 生产 HTTP 方法、状态、版本与传输编码 | Go 运行时的 `POST → HTTP/1.1 200` 和 `chunked`；Chromium 的 HTTP/2 另见第 7 节 | 第 8 节该连接无上行 TLS Application Data，云端未收到反代 HTTP 请求。第 13、20 节验证了公开首页 `HEAD / → HTTP/2 200`，以及同连接上的并发复用 |
| 生产 HTTP 媒体类型与 SSE 帧结构 | 本节有 `text/event-stream`、`utf-8`、`data:`、空行和 LF 结尾 `[DONE]` 的直接证据 | 缺相同生产端点的独立授权接入与实测响应 |
| 完整线上 HTTP 字段、载荷及服务端处理 | 第 16、17 节另有标准头和公开 SSE JSON 结构。完整字段与服务端处理需相应的脱敏诊断记录 | 同样缺少可配对的生产 HTTP 交换 |

## 13. 当前 Go 默认传输访问生产主机公开首页

2026-12-06 21:36–21:39 PST，从当前提交的隔离副本用 Go 1.27.4 分别构建 Linux amd64 和 Windows amd64 的临时诊断程序。沿用反代源码中的 `upstreamHost` 及 `http.DefaultClient` 传输对象，各对生产主机公开首页发送一次 `HEAD /`，使用系统 DNS 和证书信任。两个请求均无请求体且未携带认证字段，关闭自动跟随重定向。诊断程序只输出网络端点、TLS 参数、HTTP 状态及白名单内的 HTTP/2 帧元数据。第 8 节取证对象为实际反代进程，本节取证对象为使用相同默认传输的公开首页请求。 [上游主机](main.go#L28) · [默认 HTTP 客户端调用](main.go#L355)

### 13.1 实际路径和握手

| 测量 | WSL | Windows |
| --- | --- | --- |
| Go 套接字和路由 | `198.19.0.1:46724 → 198.18.0.16:443`，`tun0` | `127.0.0.1:55403 → 127.0.0.1:7890`。环境为该请求选择现有本机 HTTP 代理，配对后的 WLAN 流由源端口 `55404` 连到 `47.117.191.151:443` |
| 主动 SYN | MSS 1460，窗口扩展位移 10，SACK，时间戳 | 代理回环和配对 WLAN 都为 MSS 1460，窗口扩展位移 8，SACK，未见时间戳 |
| ClientHello | `h2,http/1.1`；JA3 `95b6f6d62c2c0f5258859e829e0055f5` | 相同 |
| JA4 | `t13d1312h2_f57a46bbacb6_a089bac06eae` | 相同 |
| 实际选择和证书 | TLS 1.2，`TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256`，`h2`，JA3S `5d79edf64e03689ff559a54e9d9487bc`。一条通过验证的证书链，未恢复会话 | 相同 |
| 公开首页请求 | `HEAD / → HTTP/2 200` | `HEAD / → HTTP/2 200` |

Windows 本轮第一次启动检查到已有的 `HTTPS_PROXY`，在发送请求前退出。确认该代理是现有回环端口 `7890` 后，按原代理配置重新启动采集。成功轮次的 Loopback `tcp.stream=4` 与 WLAN `tcp.stream=0` 的 ClientHello 和 ServerHello 随机值分别相等，可将同一 TLS 会话跨接口配对。WLAN 的另一个同域名流未纳入本表。WSL 为 `tcp.stream=0`。两端叶证书 SHA-256 都为 `68d72cedd5430a27a09204d86366992f0ed06c690a5bbef6ac3e1cc33ee44f77`，与第 6、8 节一致。两端抓包有双向 TLS 应用记录，对应的是本节的公开 HTTP 交换。

### 13.2 真实 HTTP/2 帧指纹

同一 Go 构建的两个样本中，首个 SETTINGS 的字段顺序和值完全一致，初始连接级窗口增量也一致。下表采用帧诊断记录和 TCP 流的同窗口配对。HEAD 请求和响应都在流 `1` 各用一个带 `END_STREAM` 和 `END_HEADERS` 的 HEADERS 帧结束。 [RFC 9113 HTTP/2](https://www.rfc-editor.org/rfc/rfc9113.html#name-frame-definitions)

| 方向 | SETTINGS，按线序 | 连接级 WINDOW_UPDATE 增量 |
| --- | --- | ---: |
| Go 客户端 → 生产服务 | `ENABLE_PUSH=0`，`INITIAL_WINDOW_SIZE=4194304`，`MAX_FRAME_SIZE=1048576`，`MAX_HEADER_LIST_SIZE=10485760` | 1073741824 |
| 生产服务 → Go 客户端 | `MAX_CONCURRENT_STREAMS=128`，`INITIAL_WINDOW_SIZE=524288`，`MAX_FRAME_SIZE=16777215` | 2147418112 |

该对照验证了两种现有网络路径下的系统信任、TLS 完成和实际 HTTP/2 交换。第 8 节业务探针使用独立证书根池且在校验阶段终止，因此该次失败只描述该探针的结果。公开首页和模型业务使用同一主机，本节的 HTTP 200、SETTINGS 和帧统计只归属公开首页请求。官方两端受测模型请求的 HTTP/1.1 和 SSE 证据在第 9 至 12 节。

### 13.3 历史记录与本轮证据

仓库 `ANALYSIS.md` 的 Linux SSE 测试记录最迟在提交 `579f254` 已存在，Windows 流式响应记录最迟在提交 `1adcf56` 已存在。现有仓库记录写有测试输出，未随附可用于关联到当前请求的生产包、套接字或头部记录。厂商公开接入文档要求单独订阅并配置 MaaS API Key，服务地址为 `api-maas.teleai.com.cn`。对当前反代的 `agent.teleai.com.cn` 模型业务端点，仍缺本次测试可直接使用的独立接入和可配对的生产服务端证据。 [仓库历史实测](ANALYSIS.md#L203) · [厂商首次调用 API](https://www.teleai.com.cn/doc/gWIMlX7SG3URnprakWGF/zBu7z5IBYuEJwcDsFB8g) · [厂商接入 TeleAgent 文档](https://www.teleai.com.cn/doc/efishKT14hYeEVR1FvYN/KoM0ZAIbiP6UkC0y1LHA)

| 实际采集 | 总帧数 | SHA-256 | REA Evidence ID |
| --- | ---: | --- | --- |
| WSL `tun0` | 33 | `6cd20e43235dbe63cb7f7fcc457246889d1d8473305387fe047c0c4e23b242de` | `ev_6f22fb00214eb1e89649a8e6768b7bd9d7cae81bd81ed1bc411a74fefb855508` |
| Windows WLAN | 44 | `4ea08a0603bbca82e1797687d4682b319692bd2a46c380f0bb74960885273a2e` | `ev_0c2d71686eed60ee76100e38f4535f0dde61bee76fc7b3fba7eb9099e4cf6998` |
| Windows Npcap Loopback | 241 | `2f5fa9d701ea8d0d34ffdf90f5dc4cb6ce84a8d1443ea27bcfa92ec4bdddc23a` | `ev_07e131f682a1304a8b1407ee9a1d75ec35599f70ff6bb3ee3d86a9d44fc3a5d8` |

WSL 的 Go 帧日志 SHA-256 为 `ccd4214d260c24bef145e88d7e183aa65b16b53d1feae60f4b1f142cea094044`。Windows 的为 `30e801d36f81e0d49a55e7bf35d3292baf66b6c638896ea2795a9ccc564b3bed`。

## 14. 官方 `ais` 进程的生产 HTTP/2 交换

2026-12-06 21:43–21:45 PST，两端通过正常官方界面各新建一个任务，保持同一 `Kimi K3.1 Pro` 模型选项，提交 `Reply with PONG only. Do not use tools.`。两端均实际显示 `PONG`。在独立的 `ais` 进程内，使用 Linux GDB 和 Windows CDB 的硬件执行断点观察 Go 1.26.0 `net/http.Client` 解析后即将返回的响应。请求主机必须精确匹配 `agent.teleai.com.cn`。实验记录标准方法分类、响应协议和状态、TLS 版本、ALPN 与 `Content-Type` 分类。完整 URL、头部值、消息正文和认证数据未采集。本轮没有更改应用代理或 TLS 信任配置。 [Go 1.26.0 HTTP 客户端](https://github.com/golang/go/blob/go1.26.0/src/net/http/client.go) · [Microsoft 硬件断点](https://learn.microsoft.com/en-us/windows-hardware/drivers/debuggercmds/ba--break-on-access-)

### 14.1 进程级实证

| 样本 | 方法与状态 | 应用协议 | TLS 和 ALPN | `Content-Type` 抽查 |
| --- | --- | --- | --- | --- |
| WSL 官方 `ais` PID `71531` | 5 个目标响应，3 个 `POST`、2 个 `GET`，均为 `200` | `HTTP/2.0` | TLS 1.2，`h2` | 5 个响应均匹配带参数的 `application/json` |
| Windows 官方 `ais.exe` PID `18832` | 5 个目标响应，4 个 `GET`、1 个 `POST`，均为 `200` | `HTTP/2.0` | TLS 1.2，`h2` | 第一个匹配的 `GET` 响应为带参数的 `application/json` |

两个采样器都在第五个目标响应后停止，表中数量是达到停止条件前的样本数。WSL 跟踪使用 Linux 时钟，GUI 点击时间由 Windows 脚本记录。两者缺同期校准，无法用这些时间戳给五个响应与点击排序，见第 16.2 节。Windows 观测记录未给每条响应附时间戳。两个进程样本的请求配比只描述这两个采集窗口。模型任务运行时的 HTTP/1.1 分块 SSE 另有第 9 至 12 节同响应体关联证据。

### 14.2 抓包和进程归属

- WSL 的套接字表记录 `ais` 新建本地端口 `47598` 到 `198.18.0.16:443`。`tun0` 的 `tcp.stream=1` 使用同一端口，SNI 为 `agent.teleai.com.cn`，服务端选择 `h2`。ClientHello 的 JA3 为 `e69402f870ecf542b4f017b0ed32936a`，JA4 为 `t13d1312h2_f57a46bbacb6_ab7e3b40a677`，JA3S 为 `5d79edf64e03689ff559a54e9d9487bc`。该连接同时段有双向加密应用记录。标准库响应记录匹配主机，未按每条响应记录套接字端口。
- Windows WLAN 的 `tcp.stream=4` 捕获到本地端口 `53838` 与 `47.117.191.151:443` 间的双向 TLS 应用记录。21:46:12 PST 核对系统连接表，同一个四元组归属 `ais.exe` PID `18832`，连接创建于 20:44:06 PST，早于本轮抓包。WLAN 在同一窗口还记录到两条与 WSL `ais` 样本具有相同 JA3 和 JA4 的新握手，本轮没有进程表证据把它们分配给这五次响应。
- GDB 正常分离，WSL `ais` PID `71531` 继续运行且 `TracerPid=0`。CDB 清除断点后以状态 0 分离，Windows `ais.exe` 仍为 PID `18832`，启动时间相同，`CheckRemoteDebuggerPresent` 返回 `false`。两端任务均在界面显示完成。

### 14.3 证据索引

| 真实采集 | SHA-256 |
| --- | --- |
| WSL `tun0`，378 帧 | `408787d787fd6e27f031f0f9f5f58a6f8fb701fa63cfb695c221ec97bf604f77` |
| WSL `ais` 响应跟踪 | `52fc04b43c3c1d5edea7542ab0094469bb450d00960d98ec59dc3aa7480f1f86` |
| WSL `ais` 套接字表取样 | `058226987e1208551bb335e6684bc04f489945f572de1c949629d0896065c1d4` |
| WSL GUI 完成界面 | `3384cac7789292629495cda3f5085c84998b47981677bdb01fb630a570dee672` |
| Windows WLAN，421 帧 | `fcc015ca88a251a23d5574965f6b488c4f3202ca97be6501470ae9ebe62fb52c` |
| Windows `ais` 响应跟踪 | `a540244faaded60743f83400473b4ad01402253bfa033e92dd72c8911749f821` |
| Windows `ais` 媒体类型分类 | `cc46992a9b520dd740e630e4f375b439ff6ce5d18d7e48e076d4d91265dc8253` |
| Windows `ais` 套接字表核验 | `a60afe67d6921d2867c0b658852208a6de1908d2ab9593d2bd91168240832d4f` |
| Windows GUI 完成界面 | `ce413bd34b33b78752d0dc1e42d6cbb68dc7d3c305f0163fb1c5de2e2b3fa766` |

REA Evidence ID 为 WSL `ev_7c3909e611409ac4b3b8dfb7768873d2a0f8156fc60bd166e7c2e62c158619cf`、Windows `ev_42ea512de13d695d9dcf0090842812bba4e63d6c6b68b725154055b085c8b43a`。

## 15. 官方 `ais` 与反代默认 Go 传输的 HTTP/2 初始帧对照

2026-12-06 21:49–21:50 PST，两端官方客户端各在正常 GUI 中新建对话，发起真实请求并返回 `PONG`。独立 `ais` 进程在同一时段新建了目标生产主机的 HTTP/2 会话。Linux GDB 和 Windows CDB 通过硬件执行断点采集同一 Go HTTP/2 连接对象的四类结构化数据，即发送和接收的首个非 ACK SETTINGS，以及双向首个连接级 `WINDOW_UPDATE`。连接归属由运行时 TLS 状态中精确匹配的 `agent.teleai.com.cn` SNI 确定。仅记录 SETTINGS 编号、数值、次序和窗口增量，没有记录 HTTP 头、报文正文或凭据。 [Go 1.26.0 的 HTTP/2 初始化与帧处理](https://github.com/golang/go/blob/go1.26.0/src/net/http/h2_bundle.go) · [RFC 9113 SETTINGS 和 WINDOW_UPDATE](https://www.rfc-editor.org/rfc/rfc9113.html#name-frame-definitions)

### 15.1 真实帧数值

| 初始帧方向和字段 | WSL TeleAgent 3.1.1 `ais` | Windows TeleAgent 3.2.0-rc.1 `ais.exe` | 反代默认 Go 传输访问生产公开首页 |
| --- | ---: | ---: | ---: |
| 客户端 `ENABLE_PUSH` | 0 | 0 | 0 |
| 客户端 `INITIAL_WINDOW_SIZE` | 4194304 | 4194304 | 4194304 |
| 客户端 `MAX_FRAME_SIZE` | **16384** | **16384** | **1048576** |
| 客户端 `MAX_HEADER_LIST_SIZE` | 10485760 | 10485760 | 10485760 |
| 客户端连接级 `WINDOW_UPDATE` 增量 | 1073741824 | 1073741824 | 1073741824 |
| 服务端 `MAX_CONCURRENT_STREAMS` | 128 | 128 | 128 |
| 服务端 `INITIAL_WINDOW_SIZE` | 524288 | 524288 | 524288 |
| 服务端 `MAX_FRAME_SIZE` | 16777215 | 16777215 | 16777215 |
| 服务端连接级 `WINDOW_UPDATE` 增量 | 2147418112 | 2147418112 | 2147418112 |

三列的客户端 SETTINGS 线序均为 `2, 4, 5, 6`，服务端 SETTINGS 线序均为 `3, 4, 5`。区别集中在客户端宣告可接收的 HTTP/2 帧载荷上限，两个官方 `ais` 样本均为 16 KiB，第 13 节 Go 1.27.4 默认传输样本为 1 MiB，相差 64 倍。这个字段是客户端公布的接收上限，实测帧长度和 TCP 分段长度由各自证据决定。 [RFC 9113 帧大小](https://www.rfc-editor.org/rfc/rfc9113.html#section-4.2)

### 15.2 会话归属与复核

- WSL `ais` PID `71531` 从进入初始 SETTINGS 发送路径，到读到服务端连接窗口增量，相邻本机跟踪记录的时间差约 1.18 毫秒。`ss` 归属到 `ais` 的源端口 `45666` 在 `tun0` 上对应 `tcp.stream=2`，同一流的目标 SNI 与 `h2` 协商一致。GUI 点击记录来自 Windows 时钟，缺同期校准，见第 16.2 节。GUI 显示 `PONG`，GDB 已分离，原进程继续运行且 `TracerPid=0`。
- Windows `ais.exe` PID `18832` 的 CDB 跟踪记录了同一目标连接对象的四类帧，采集后清除硬件断点并分离，PID 和启动时间相同。Windows WLAN 同窗口的 `tcp.stream=1` 是唯一同时符合目标 SNI、`h2` 和此前 `ais` 指纹的握手。本轮没有在 CDB 中校验套接字端口，三者一致只能用于旁证。GUI 显示 `PONG`。
- 第 13 节生成的对比列来自真实公开首页请求。当前反代生产模型业务的 HTTP 层仍需单独实测。这批客户端 `ais` 数据也不覆盖 Chromium 的 HTTP/2 会话或独立任务运行时的 HTTP/1.1 SSE。

| 真实采集 | SHA-256 |
| --- | --- |
| WSL `tun0`，758 帧 | `53092ecc71e57d425cde8a9864ab8aa611835040948bf1f6b881074688389796` |
| WSL `ais` 初始帧跟踪 | `23ffff67f233aca2f8a259f5585e815a0d83900edf3aa4d14bcee2404356c6b6` |
| WSL `ais` 套接字归属采样 | `2cf8372f66d98c8a74274f90f7954722f20e29d32092364ef192cf057e2cdcd6` |
| WSL GUI 完成界面 | `791ffe0698fe1b0f062b6fd21616d62ad4f85bfcd38d7cf5d91b942cfdb6f2da` |
| Windows WLAN，672 帧 | `7255fe49c0d5a35abc79cf8c6432acc49b1a852831d625799fabc3b78429a53a` |
| Windows `ais` 初始帧跟踪 | `a18e720e7b324885f894aaaae3e0191d9b2a10066426a610e613c5ecc4cd6f31` |
| Windows GUI 完成界面 | `a34e770cd46521c29d4060c6abd0bbaf6f815b34b2d9259b9593e120efcd92bc` |

REA Evidence ID 为 WSL `ev_836c33106fcfa9bd710f0bb179cccd925307800bb712b707e870b21b286db664`、Windows `ev_9b848995ad9d7363ff865614708056d5d19e3235db9af4f1a733fc5ad64bf8a2`。

## 16. 官方模型请求的标准头字段和压缩协商

2026-12-06 21:54–21:56 PST，从两端官方 GUI 各新建一个实际对话，提交相同的 `PONG` 提示词，两端都显示完成。GDB 与 CDB 的三个硬件执行断点分别观察 Go 模型任务运行时的 HTTP/1.1 请求序列化、解析后原始响应、交付应用前的响应。对目标主机 `agent.teleai.com.cn` 的 `POST` 用同一 Go 请求对象配对三个阶段。取证只检查标准 Go 头字段键的固定值分类和报文数值。采集过程中没有打印任何头部原文、认证值或消息正文。 [Go 1.26.5 请求序列化](https://github.com/golang/go/blob/go1.26.5/src/net/http/request.go) · [Go 1.26.5 压缩协商](https://github.com/golang/go/blob/go1.26.5/src/net/http/transport.go#L2660-L2683)

### 16.1 配对的真实生产 HTTP/1.1 交换

| 字段或状态 | WSL 3.1.1 | Windows 3.2.0-rc.1 |
| --- | --- | --- |
| 请求方法和媒体类型 | `POST`，`Content-Type: application/json` | 相同 |
| 请求 `Accept` | `text/event-stream` | 相同 |
| 请求 `Accept-Encoding` | Go 传输层附加 `gzip`，应用头映射中的规范化 `Accept-Encoding` 键未出现 | 相同 |
| 请求 `Content-Encoding` | 应用头映射中的规范化 `Content-Encoding` 键未出现 | 相同 |
| 请求对象 `ContentLength` | 86343 字节 | 76008 字节 |
| 响应状态和传输 | `HTTP/1.1 200`，`chunked`，`text/event-stream` 带参数 | 相同 |
| 响应 `Content-Encoding` 和解压状态 | 解析头映射没有 `Content-Encoding`，交付时 `Uncompressed=false` | 相同 |

两端匹配的 SSE 响应均未应用 HTTP gzip 内容编码。Go 会在需要自动解压时清除 `Content-Encoding`，因此本轮同时检查了处理前的响应头和处理后的解压标志。请求长度是序列化时的 Go 对象字段值，只有一次配对样本，两个值的差异无法归因于系统或版本。Windows 同一窗口另见一个 `Accept: application/json` 的 `POST` 和一个额外 SSE `POST`；两者均只观察到了请求阶段，未纳入表中响应对照。第 12 节另一次真实任务已核验双方的 SSE 字符集和结束标记。本轮两端调试器均正常分离并保留原运行时进程。 [Go 1.26.5 自动解压路径](https://github.com/golang/go/blob/go1.26.5/src/net/http/transport.go#L2280-L2287)

当前反代源码设置了上游 JSON 请求的 `Content-Type` 以及流式请求的 `Accept`。本节证明了这两个标准字段也出现在受测官方请求上。反代模型请求的实际头字段、压缩协商及响应仍依赖生产实测，第 13 节的真实 `HEAD /` 使用公开首页。 [反代上游请求构造](main.go#L339)

### 16.2 Windows 与 WSL 时钟复核

在 Windows 记录调用前、调用后的 UTC 毫秒值，由同一次调用中的 Ubuntu `date` 返回 WSL UTC 毫秒值。四轮的偏差区间分别为 WSL 比 Windows 慢 6385–6549 毫秒、`−50` 至 `+103` 毫秒、`−39` 至 `+114` 毫秒，以及慢 6675–6824 毫秒。连续样本间还观察到 WSL UTC 读数回退约 6.64 秒。该证据支持报告早先观察到的时钟偏移，同时显示用固定偏移回算会不可靠。已修正第 7、9、14、15 节的精确提交窗口、延迟或事件先后表述。请求对象匹配、套接字、TCP 同流、帧顺序和进程归属的结论仍由各自独立记录支持。

### 16.3 证据索引

| 实际采集 | SHA-256 |
| --- | --- |
| WSL `tun0`，669 帧 | `c4a4ad836118b8fe3327390383f63c5fc333ddb266fbe723ccd820e5af6718ab` |
| WSL 标准头及响应关联跟踪 | `2602e42c230666b5b40e98eb65a6ab85ce5433be2c5f159315d1a25bd1591905` |
| WSL GUI 完成界面 | `c06d5a50966f65ccae8de3b73cdcd900454ea0a203ec16845bdad162e23c86c8` |
| Windows WLAN，628 帧 | `e158f94e4e57949a80a3ed818de8ea969a77ececcf4506353b4f35cddfb51409` |
| Windows 响应关联跟踪 | `dc8bd1d736022b07502a3c2dd8f5a82c974fb3813193863b68533776ffa654b0` |
| Windows 标准头分类 | `75f17d249efb0ad4f277f80d5f19ed4a58d42d304e26ce745967efd8cbbdaefd` |
| Windows GUI 完成界面 | `cba87cabf41c64e857c626ccd7330f8278bf86d1a5767c45ead5b670a932ec86` |
| Windows 与 WSL 时钟对测 | `4f3ab9794ee09a8228da6741cfcf54448d79fdc4859daee8e69da0bc92820f6c` |

REA Evidence ID 为 WSL `ev_5c886f3138f9e5e9baee52b4ee528052fd749cbc2508c64a4dd3ef0744cbfbb3`、Windows `ev_d1abd4bba7d5432b7cb33443e40b7731b8920fc5322225fe66abf0000993a8e0`。

## 17. 官方生产 SSE 的 JSON 结构与终止顺序

2026-12-06 22:00–22:02 PST，两端官方 GUI 各新建一次 `Kimi K3.1 Pro` 对话，发送同一句 `Reply with PONG only. Do not use tools.` 并均收到 `PONG`。在独立 Go 任务运行时中，用 GDB 和 CDB 将实际的 `agent.teleai.com.cn` `POST → HTTP/1.1 200` 响应关联至同一响应 Body 及其 `bufio.Reader.ReadBytes` 调用。只对该流的 `data:` 行在本机分类公开字段的名称和 JSON 类型。取证没有输出字段值、模型正文、推理正文、令牌数值或认证数据。两端均观测到两个命中主机、方法和状态的响应对象，本节计数只使用读到完整 JSON 序列及 `[DONE]` 的那一个响应体。

### 17.1 字段类型与事件数量

| 同一响应体内的事件或字段类型 | WSL 3.1.1 | Windows 3.2.0-rc.1 |
| --- | ---: | ---: |
| `data:` 中可解析为 JSON 对象的事件 | 261 | 357 |
| `id`、`object`、`model` 均为字符串，`created` 为数值 | 261 | 357 |
| `choices` 为数组，至少一项含数值 `index`、对象 `delta`、字符串 `delta.role` | 261 | 357 |
| 含字符串 `choices[].delta.reasoning_content` 的事件 | 213 | 304 |
| 含字符串 `choices[].delta.content` 的事件 | 48 | 53 |
| 含字符串 `choices[].finish_reason` 和对象 `usage` 的事件 | 1 | 1 |
| `usage` 中 `prompt_tokens`、`completion_tokens`、`total_tokens` 均为数值 | 1 | 1 |
| `data: [DONE]` | 1 | 1 |

WSL 样本依次读取 213 个带 `reasoning_content` 的 JSON 对象、48 个带 `content` 的 JSON 对象和 `[DONE]`。Windows 的对应序列是 304、53 和 `[DONE]`。两条流都在紧邻 `[DONE]` 的最后一个 JSON 对象中同时出现 `finish_reason`、`usage` 和 `delta.content`。计数单位是包含指定类型字段的事件，记录只保留字段名和类型。样本间总数相差 96，其中 91 来自带 `reasoning_content` 字段的事件。本轮每个平台各只有一条完整流，且记录时附加了调试器，无法将数量差异归因于软件版本、操作系统或耗时。两端均正常完成对话，调试器分离后保留原运行时进程。

### 17.2 与当前反代处理路径的对应关系

反代源码的非流式聚合路径从 `data:` 行读取 `id`、`model`、`created`、`choices[].delta`、`finish_reason` 和 `usage`，匹配 `[DONE]` 时停止。流式 Chat Completions 路径逐行处理上游 SSE，匹配 `[DONE]` 时向本地客户端发送终止标记。本轮两条官方生产流都给出了这些结构的直接证据。生产服务向当前反代模型请求返回的实际对象仍需通过获授权的真实请求或可配对的脱敏服务端记录核验。 [反代聚合入口](completion.go#L28) · [反代流式路径](main.go#L299)

### 17.3 证据索引

| 真实采集 | SHA-256 |
| --- | --- |
| WSL `tun0`，877 帧 | `e25ba789fdee919a2a1052c2cb34f5eca3c5e004164ad9867a3287740a6d811b` |
| WSL SSE 结构与响应关联跟踪 | `d5039a825d662a7a2d6ded481ef232f7fc67f7bf39e1c5624c54721798ba4490` |
| WSL 运行时套接字取样 | `cc76c267c214b08a251fe299e5b02d76b8e37368cfabc920a8eea5e8ac84fa3c` |
| WSL GUI 完成界面 | `d999815ecc5caa8bb4fbcac0982e79cf6643490ccc06e3e69239566273b4becf` |
| Windows WLAN，922 帧 | `b48edacca9b06ab8942d1721d6964ee36257d0ae12b4a01dcf332c28e1e21a5e` |
| Windows CDB 响应关联跟踪 | `efb464277c9b3eee9fb1b4679019bdc977ebc6fd5d2ab1041cce24a1e23b40cc` |
| Windows SSE 字段类型分类 | `1fd2f1106850d47d631c0f3242ae96b18eca81b68b1f434000b58b0d82c9c723` |
| Windows GUI 完成界面 | `d08082cb0c4f9bd68f288ce47e97deac50b664691661ee45e20397bb4ea5fe3a` |

REA Evidence ID 为 WSL `ev_dbc735cb4940273ad0ac23fef84126a3d45ac06a52b76a87fb44aff99aa009bd`、Windows `ev_cc33fabd82a34a1ade78322be9f4a97a0a4b5f664a47077bb0772387172106cd`。

## 18. 留存真实生产抓包的跨轮指纹复核

用 TShark 4.2.2 重读第 14 至 17 节两端保留的 PCAP，选取同一目标 SNI `agent.teleai.com.cn` 的 ClientHello，按 ClientHello 随机值去重，按同文件 `tcp.stream` 配对 ServerHello 与最初的主动 SYN。另纳入第 11、12 节 Windows 的三份官方客户端窗口抓包作为复核样本，并单独使用第 13 节两次公开首页请求的生产握手作对照。两端样本的统计单位为 TLS 会话。没有进程级归属记录的流量按实际指纹分组。 [Wireshark TLS 字段](https://www.wireshark.org/docs/dfref/t/tls.html)

### 18.1 样本统计和 TLS 会话恢复

| 采样范围 | 目标握手 | 服务端选择 `h2` | 双方均无 ALPN | 完整握手 | 会话恢复 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 第 14 至 17 节 WSL 窗口 | 19 | 8 | 11 | 18 | 1 |
| 第 14 至 17 节 Windows 窗口 | 21 | 10 | 11 | 16 | 5 |
| 第 11、12 节 Windows 额外窗口 | 9 | 6 | 3 | 8 | 1 |
| 第 13 节两端默认 Go 传输的公开首页 | 2 | 2 | 0 | 2 | 0 |

51 条会话可见对应的 ClientHello、ServerHello 和主动 SYN，均使用 TLS 1.2 与 `TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256`。在 7 条简化握手里，ServerHello 回显 ClientHello 的非空会话 ID，两端直接发送 ChangeCipherSpec 并到达应用数据，期间没有服务端 Certificate、ServerKeyExchange 或 ServerHelloDone。依据这组正向证据判定为会话恢复。44 条完整握手都提取到相同的公开叶证书 SHA-256 `68d72cedd5430a27a09204d86366992f0ed06c690a5bbef6ac3e1cc33ee44f77`。恢复样本均属于下表与 Chromium 对应的指纹组，使用 JA3S `4cf820cab8f5a2bf61be14f5493233ae`。该组这次看到的 5 条完整握手使用 JA3S `00447ab319e9d94ba2b4c1248e155917`。两种 JA3S 记录对应不同的握手状态。 [TLS 1.2 握手与会话恢复](https://www.rfc-editor.org/rfc/rfc5246.html#section-7.3)

4 个共同轮次的主动 SYN 中，WSL 19 条均为 MSS 1460、窗口扩展位移 10、SACK 及时间戳，Windows 21 条均为 MSS 1460、窗口扩展位移 8、SACK，未见时间戳。Windows 的 9 条额外样本与这个 WLAN 观察一致。第 13 节默认 Go 传输的两个公开请求也分别延续同平台的 SYN 形态。这里的 SYN 特征属于观察到的网络路径。

### 18.2 JA3 与 JA4 的区分能力

| 官方窗口的取证命中 | WSL | Windows | JA3 种数 | JA4 |
| --- | ---: | ---: | ---: | --- |
| 与先前归属 Chromium 的样本同组 | 4 | 8 | 12 | `t13d1516h2_8daaf6152771_806a8c22fdea` |
| 与先前归属 `ais` 的 `h2` 样本同组 | 4 | 8 | 1 | `t13d1312h2_f57a46bbacb6_ab7e3b40a677` |
| 无 ALPN，与 WSL 任务运行时样本同组 | 11 | 0 | 两端共用 `20b279993ae2e137e62b9647c6d768fb` | `t13d131100_f57a46bbacb6_e5728521abd4` |
| 无 ALPN，与 Windows 任务运行时样本同组 | 0 | 14 | 同上 | `t13d131100_f57a46bbacb6_ab7e3b40a677` |

- 与 Chromium 对应的 12 条样本里有 12 种 JA3 和 1 种 JA4。去除 GREASE 后，12 条的加密套件序列和 TLS 扩展成员相同，扩展线序均不同。单靠一次 JA3 无法覆盖这个重复实测的组。
- 无 ALPN 的 25 条样本使用相同完整 JA3 字符串。`ja4_r` 显示两端用于 JA4 的加密套件和规范化扩展相同，WSL 所用签名算法列表有 12 项，Windows 有 10 项。Windows 的 10 项均出现在 WSL，且共同项保持同序。这一结果修正了先前依据通用签名字段作出的集合相同判断。 [JA4 签名算法处理](https://github.com/FoxIO-LLC/ja4/blob/main/technical_details/JA4.md)
- 两条反代默认 Go 传输的公开首页样本具有相同的 JA3 与 JA4。该 JA3 和该 JA4 在 49 条官方采集窗口样本中均没有匹配项。两边可共享服务器 JA3S `5d79edf64e03689ff559a54e9d9487bc` 和前述证书。该比较列使用了第 13 节的真实公开路由。反代生产模型业务的 HTTP 字段和 SSE 证据仍沿用第 12.1 节的完成范围。

### 18.3 完整文件复核

第 17 节 Windows WLAN 文件在先前计算摘要时仍在写入。原摘要可复核为完整文件的前 899 帧对应的字节前缀；已更新为抓包退出后的 922 帧及完整 SHA-256。本节统计使用完整文件。复核的逐握手脱敏表 SHA-256 为 `08712c12f8aed0d4cc2faccb5548c1e3c4076b7a85797e510329ac5eee9c2689`，SYN 与会话恢复汇总 SHA-256 为 `fc34deccdb0e8aadc3ca46078bbdb95b69933b38db91b134efd668ac76e05390`。复核只使用真实抓包，未将第 3、6 节的隔离上游实验纳入计数。

## 19. 首轮与追加模型请求的实际连接生命周期

2026-12-06 22:14–22:18 PST，两端官方 GUI 各在一个 `Kimi K3.1 Pro` 任务中先发一条提示，再在同一任务中追加一条。WSL 要求分别回复 `FLOWPONG`、`FLOWPING`，Windows 成功轮次使用 `FLOWPONGWIN`、`FLOWPINGWIN`，两端界面均显示对应回复及完成状态。独立 Go 运行时取证用 `agent.teleai.com.cn` 的 `POST → HTTP/1.1 200` 锁定候选响应，再通过同一响应 Body 的 SSE 分片匹配预设测试词及 `[DONE]`。只输出命中的预设标记、响应状态及套接字端口。通过解析响应的 `persistConn` 和底层 Go TCP 连接对象定位端口，使用 Wireshark 核对对应 TCP 流。 [Go `persistConn` 与 `readLoop`](https://github.com/golang/go/blob/go1.26.5/src/net/http/transport.go#L1985)

Windows 最初的测量窗口出现了目标响应，但未匹配预设测试词。为确保提交与流能唯一配对，成功轮次先在发送框核对测试词，再在同一个任务中追加专用标记。未标记响应和首次 Windows 窗口均未纳入下表。

### 19.1 四条生产模型流的套接字对应

| 平台和正式标记 | Go 任务运行时连接 | Wireshark TCP 流 | TLS 和关闭序列 |
| --- | --- | --- | --- |
| WSL 首轮 `FLOWPONG` | 本地端口 `46152` → `198.18.0.16:443` | `tun0` 流 `5` | 新 SYN、ClientHello 和 ServerHello，没有 ALPN。客户端方向在帧 `754` 发送 TLS Alert，帧 `755` 发送首个 FIN |
| WSL 追加 `FLOWPING` | 本地端口 `48676` → `198.18.0.16:443` | `tun0` 流 `6` | 新 SYN、ClientHello 和 ServerHello，没有 ALPN。客户端方向在帧 `997` 发送 TLS Alert，帧 `998` 发送首个 FIN |
| Windows 首轮 `FLOWPONGWIN` | 本地端口 `63492` → `127.0.0.1:7890`。WLAN 转发源端口 `63493` → `47.117.191.151:443` | Npcap Loopback 流 `8`、WLAN 流 `4` | 两侧均新建 TCP，通过前后两份 Hello 随机值配对。没有 ALPN。回环帧 `449`/`451`、WLAN 帧 `360`/`361` 依次记录客户端方向的 TLS Alert 和首个 FIN |
| Windows 追加 `FLOWPINGWIN` | 本地端口 `63497` → `127.0.0.1:7890`。WLAN 转发源端口 `63498` → `47.117.191.151:443` | Npcap Loopback 流 `25`、WLAN 流 `7` | 两侧均新建 TCP，通过前后两份 Hello 随机值配对。没有 ALPN。回环帧 `753`/`755`、WLAN 帧 `593`/`594` 依次记录客户端方向的 TLS Alert 和首个 FIN |

每个平台的两条标记响应各自关联不同的连接对象、源端口、新建 TCP 和新的 TLS 握手。两端这次均未在首轮与追加模型请求之间复用该 HTTP/1.1 SSE 连接。四条响应的 Go `Close` 字段均为 `false`。抓包确认了终止方向和顺序。TLS Alert 的具体内容已加密，触发连接关闭的内部原因也未采集。应用层与抓包的关联使用测试标记、套接字端口及握手随机值，无需跨系统对齐壁钟。本轮没有测试其他模型或这些连接的长期复用率。两端调试器均正常分离，原运行时 PID 保持不变。

第 5 节的回环观察覆盖本机任务接口与仍在活动的多个外联 TCP 流。本节直接核对的是承载模型 SSE 的连接。第 6.4 节隔离上游曾观察到反代 HTTP/1.1 在 `[DONE]` 后主动关闭，以及 HTTP/2 复用的情况。反代在生产模型端点的连接复用和关闭行为仍需真实业务响应才能验证。

### 19.2 证据索引

| 真实采集 | SHA-256 |
| --- | --- |
| WSL `tun0`，1075 帧 | `c19f15e67cc0f9799c0894586ccff2b92c84653b1ceefc8873d8097a69a350a8` |
| WSL 响应体与套接字关联 | `7fce247ba2cde60dca8c811930692334e88a8225c77ffd4c3607cd821c3324c0` |
| WSL 双轮 GUI 完成界面 | `4a069c04694eda80d42518a6a31d770f88d923ed211acb5173c9befcec1b4dc7` |
| Windows WLAN，680 帧 | `1870164bce73ce5a66e3cdd386f07849a1e85092ea7d625d8e6ad635c4b862d8` |
| Windows Npcap Loopback，1491 帧 | `f8de215459336c929131bf3d83eb94d7af65ccd512ffeed5f2f865ceea3f0493` |
| Windows CDB 套接字关联 | `2cea241075bff39cb5e981c63f3dfee2a7220b64d2ea002c7a59b1ea6292032b` |
| Windows 预设测试词类别 | `850adc8c7de28025f8555051721d86cc20d865ece9dceb9389cb0065a2528228` |
| Windows 双轮 GUI 完成界面 | `95fa5760fa20c669b498deedb391209e0c384e0e8a2cb5e991714b9d5e525795` |

REA Evidence ID 为 WSL `ev_bd410dd337536e6ac79d8bdae0a3695c3c683dc317fe7c2c8b54c508861c667e`、Windows WLAN `ev_e8e9d60da732d41657ea6592560f9f59d3640abeaefb81f4eac44db05bb69695`、Windows Loopback `ev_521385f94d184d83fba6a97a657cee5a7a246caa7a73c9df6942635d920d5e91`。

## 20. 反代默认 Go 传输在生产公开首页上的 HTTP/2 复用

2026-12-06 22:21 PST，从当前反代提交的临时副本分别构建 WSL 和 Windows 诊断程序，沿用同一 `upstreamHost` 和 Go 1.27.4 默认 HTTP 传输。分别对 `https://agent.teleai.com.cn/` 发送一次真实 `HEAD /` 并等到完成，然后在同一个客户端实例上同时发出两次同样的公开首页请求。沿用各平台的代理配置和系统证书信任，关闭自动跟随重定向，请求均无认证字段、业务载荷或请求体。两端各有三次 `HTTP/2 200`。在发送间隔没有主动关闭连接。 [反代生产主机](main.go#L28) · [反代实际默认客户端调用](main.go#L355)

### 20.1 一个连接上的三个 HTTP/2 流

| 证据 | WSL | Windows |
| --- | --- | --- |
| 第一条请求 | `GotConn.Reused=false`，新建连接，TLS 1.2，ALPN `h2`，系统证书验证通过 | 相同 |
| 两条并发请求 | `GotConn.Reused=true`，连接对象相同。一条取到空闲连接，另一条取到已活跃的同一连接 | 相同 |
| HTTP/2 头帧 | 首请求用流 `1`。依次写出流 `3`、`5` 的 HEADERS 后，按 `3`、`5` 收到响应 HEADERS | 首请求用流 `1`。依次写出流 `3`、`5` 的 HEADERS 后，按 `5`、`3` 收到响应 HEADERS |
| 诊断统计与抓包 | 1 个 Go 连接对象、1 条已配对的 TCP 流和 1 次完整 TLS 握手 | 1 个 Go 连接对象、1 条回环 TCP 流和代理对应的 1 条 WLAN TCP 流，两处为同一个 TLS 会话 |

两端均在得知任一并发响应前写出了两条请求头帧，证实同一个连接承载同时进行的两个请求。Windows 的流 `5` 比先发出的流 `3` 提前收到响应。这里用帧日志中的相对顺序判断，并发结果来自真实生产公开首页。四轮标记模型 SSE 对照见第 19 节，两轮结果适用于各自实际发送的请求。 [RFC 9113 HTTP/2 流](https://www.rfc-editor.org/rfc/rfc9113.html#section-5)

### 20.2 套接字和 TLS 归属

- WSL Go 应用连接为 `198.19.0.1:46302 → 198.18.0.16:443`，对应 `tun0` 的 `tcp.stream=0`。初始 SYN、两份 Hello 和后续 TLS 应用记录均属于同一流。
- Windows Go 应用连接为 `127.0.0.1:62433 → 127.0.0.1:7890`，对应 Npcap Loopback `tcp.stream=4`。同一 TLS 会话的 ClientHello 和 ServerHello 随机值分别与 WLAN `tcp.stream=1` 匹配，后者的源端口为 `62434`，远端为 `8.133.223.118:443`。
- 两端 ClientHello 的 JA3 为 `95b6f6d62c2c0f5258859e829e0055f5`、JA4 为 `t13d1312h2_f57a46bbacb6_a089bac06eae`，与第 13 节公开首页样本一致。三个响应完成后，诊断程序显式调用 `CloseIdleConnections`。随后 WSL `tun0` 和 Windows 的回环及 WLAN 流均观察到客户端方向先发送 TLS Alert 记录及 TCP FIN。这次关闭是诊断控制动作。

### 20.3 证据索引

| 真实采集 | SHA-256 |
| --- | --- |
| WSL `tun0`，38 帧 | `da0d6c9cf208e63f81d72bb2fbb4e35821845c6acb77c163e2b0d21d9444aa3d` |
| WSL Go 连接与帧诊断 | `70245d90c795863f9d029cf7a9b3bb378e6f6eb18b4af40bfed29e46255cf6a4` |
| Windows WLAN，44 帧 | `2cc2af0ea6ec41026fd523704803443d7bb873456266908c567d865a458e7b58` |
| Windows Npcap Loopback，173 帧 | `725a203b5730c3418f31834ee06a48e1f2c045ec618adb8da677f616110b5699` |
| Windows Go 连接与帧诊断 | `eacca98a3d241ad5126fc366278b49c82b62cc7f337ed24d6a90bc9e1635f43c` |

REA Evidence ID 为 WSL `ev_17e2f1defeb0badb4cdde898a6fe07254fbe08f283de6ba10cb46ddbb6723705`、Windows WLAN `ev_e82196544b53c2bc79d49cb35f7aec5541d944ca002cf13d3c642e749504e143`、Windows Loopback `ev_d38bbca479a7cd90564144299aec024740c0c912e2935cc9343b9d6792e5679f`。

## 附录　证据索引与复核口径

### 最终覆盖复核

保留在本机的 16 组重点证据共有 55 个文件。重新计算了抓包、运行时日志、界面截图和套接字记录的 SHA-256，55 个值均与报告索引一致。复核清单的 SHA-256 为 `b9c8d5aff9a68ab7d4ea0f3629e0e6cdfb45ebae10e120c7730273eef95c7c96`。该校验覆盖第 12 至 20 节本机仍可读取的重点证据。

| 原始要求 | 实证覆盖 |
| --- | --- |
| Linux WSL 与 Windows 的不同官方版本，分别操作软件并发真实请求 | 两端均有独立的 GUI 任务完成、生产连接和运行时响应证据。字段、SSE 结构和连接生命周期见第 9 至 19 节 |
| 用抓包工具验证当前反代所在链路 | 第 8 节抓到了实际反代进程发向目标生产主机的 TCP/TLS。第 13、20 节的公开首页诊断另行验证了同一默认传输的 TLS 完成、HTTP/2 设置和复用 |
| 同一生产模型业务在三方完整对照 | 当前报告的反代业务探针未发送上游 HTTP。需要成功生产业务交换才能对齐反代的 HTTP 字段、请求和响应结构、SSE 及连接收尾 |

复核时，工作区未发现新提供的生产业务抓包或脱敏服务端记录，两端也未发现已启动的当前反代测试监听或现成的独立接入引用。反代源码的默认启动与请求处理会读取 TeleAgent 桌面保存的登录状态，无法加载时还会尝试浏览器会话，随后使用该状态给桌面客户端业务接口的请求签名。本次反代生产探针使用的是在 TLS 校验处终止的观测路径，所以报告暂无默认登录方式下的实际业务结果。补齐三方对照需要同一生产端点的独立授权接入，或可配对到一次成功反代模型调用的脱敏记录。 [默认登录状态选择](main.go#L126) · [上游请求实现](main.go#L328)

| 捕获点 | 总帧数 | 证据文件 SHA-256 |
| --- | ---: | --- |
| WSL 启动，`tun0` | 597 | `7c4e9143172e14cf99f3f21982f89d4b79f7552993d406b3184e86734fc81d91` |
| WSL「智能」，`tun0` | 775 | `2f16507713e21f0cbb2b43ed7f8e47f36c1f59e0289db9d0dfb25be88ed510bb` |
| WSL Kimi，`tun0` | 489 | `3f7bf2757652dec31e4ffa02e44c884391e3d22a9f76031ff72f9e4f28f07988` |
| Windows 启动，WLAN | 1558 | `6778f0246be0a29b80b10afefeaf85ee72fe4f4cdc4013e4361915a6899dfa8b` |
| Windows 启动，代理回环 | 753 | `32115b6c63f4715f22ffe426e0979089850b1db04159db1140d02aede43a710f` |
| Windows Kimi，WLAN | 577 | `5afffb890e3c7bdf6c6e47ffe48ba4aaea17620f1e92109ba7280e04a04db7a1` |
| Windows Kimi，代理回环 | 198 | `a189db6a4e0ed8b81ace9a4cb4c40fea289b7ba041e54b94527cddf3fbaaf9b5` |
| 反代模拟，WSL `any` | 334 | `15e324f6060aabf998f672093d9787bdbb882d38e6f63c8d9097d539a60f4222` |

REA 快照摘要标识如下，帧数为捕获窗口内过滤后的总数，包含 TCP 控制报文。

| 样本 | REA Evidence ID |
| --- | --- |
| WSL「智能」 | `ev_1e60de79c48792f4d186de4b9f7a02a418ba1e529caa097c358e8202f77038ce` |
| WSL Kimi | `ev_f5b4f8cfa8b076e71498ab2e82181e82ed44eb541b75e0544b2e8f1d0de0a9b7` |
| Windows Kimi，WLAN | `ev_673621843b6851f537f89c2c56759ef8888042130bc2423cabcf301a2ba88e5f` |
| Windows Kimi，代理回环 | `ev_fd344474993cc8cc5803b164785d365a3fb1cbc30d3aa926e76eb8a175a88e7a` |
| 反代模拟 | `ev_db4242996f138ddc28c3196329e62e28c704b464a335d2c6202ace2d7584eba2` |

复核目标握手时，TShark 使用 `tls.handshake.type == 1 && tls.handshake.extensions_server_name == "agent.teleai.com.cn"` 定位 ClientHello，再按 `tcp.stream` 查看同流 ServerHello 的 ALPN。Windows `7890` 回环抓包用 `-d tcp.port==7890,tls` 解析选中的 TLS 记录，使用同一 ServerHello 的 `tls.handshake.random` 在两个接口配对，并按客户端源端口核对 `netstat` 的进程归属。反代抓包对 `18787` 和 `18788` 分别使用 HTTP 和 TLS 解码，结合测试输出核对响应状态、类型和事件序列。
