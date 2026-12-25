# TeleAI 网关本地 Token 查询指南

> 适用环境：Windows + TeleAgent Desktop（2.5.x / 2.7.x 均适用）
> 更新日期：2026-11-03
> 配套脚本：`check_teleai_token.py`（本目录）、`get_teleai_token.py`（本目录）

---

## 一、Token 是什么

TeleAI 网关 JWT（JSON Web Token），格式为 `租户前缀:JWT三段式`：

```
I7Kp2X:eyJhbGciOiJIUzI1NiIs...第二段...第三段(签名)
```

- **第一段（header）**：算法声明（HS256）
- **第二段（payload）**：账号信息 + 时间戳，明文可见（仅 base64 编码）
- **第三段（signature）**：HMAC 签名，防篡改

payload 解开后的关键字段：

| 字段 | 含义 | 示例值 |
|---|---|---|
| `accountName` | 账号姓名 | 朱春龙 |
| `tenant` | 租户前缀 | I7Kp2X |
| `accountId` / `userId` | 账号 ID | 1903017922522972162 |
| `iat` | 签发时间（Unix 秒） | 1792119985 |
| `exp` | 过期时间（Unix 秒） | 1794625451 |

**生命周期关键事实**：
- 有效期 **29 天**（签发即固定，不可续）
- **无 refreshToken、无自动刷新机制**（2.5.2 与 2.7.0 客户端均已逆向确认）
- 有效期内客户端沿用同一枚 token；过期后唯一续期方式 = **打开客户端重新登录**，再重跑提取脚本

---

## 二、Token 存在哪里（本机 4+2 个位置）

| # | 位置 | 形态 | 说明 |
|---|---|---|---|
| 1 | `~\.local\share\TeleAgent\users\<uid>\app-auth\token.json` | **加密**（DPAPI+AES-GCM） | **权威来源**：客户端当前登录态，`{"version":1,"encryptedToken":"...","encrypted":true}` |
| 2 | `工作区\auth.json` | 明文 | `get_teleai_token.py` 的提取产物，巡检/判图脚本实际读这个 |
| 3 | `~\.local\share\TeleAgent\logs\`、`log\`、`Local Storage\`、`Cache\`、`im-service\` | 明文散落 | 历史痕迹，含多枚新旧 token（含过期的） |
| 4 | `~\.local\share\TeleAgent\users\<uid>\` 下 `Partitions\<owner>\` 同类目录 | 明文散落 | 多账号/多 partition 时存在 |
| 补A | `~\.local\share\TeleAgent\app-auth\device-meta.json` | 明文 JSON | `installId` + `deviceId`（当前装机，**签名要用**） |
| 补B | `~\AppData\Roaming\TeleAgent\app-auth\device-meta.json` | 明文 JSON | 旧装机残留（installId 不同，勿混用） |

> 关联关系：调用判图接口需要 `token + installId + deviceId` 三件套（签名算法用到），所以完整提取不只是拿 token。

> 注意：**日志文件里 token 一律显示 `[REDACTED]`**，主日志查不到；散落的明文 JWT 在缓存/LevelDB 二进制块里。

---

## 三、怎么查（三个层次）

### 方式1：一键状态查询（推荐，日常用）

```powershell
# 只查本地：状态、账号、剩余天数、四个位置全部列一遍
python check_teleai_token.py

# 本地查询 + 联网验证（调 user_info 轻量接口，不耗判图积分）
python check_teleai_token.py --online

# 额外显示 token 前 60 字符（脱敏预览）
python check_teleai_token.py --show
```

输出样例：

```
[1] 客户端登录凭据（app-auth/token.json，加密存储）
    - v1_public_1903017922522972162
      账号: 朱春龙   租户: I7Kp2X   状态: ✅ 有效
      签发: 2026-10-16 17:06:22   过期: 2026-11-14 17:06:22   剩余: 11.0 天
[2] 工作区提取产物（auth.json） ...
[3] 日志/缓存的散落 JWT ...
[4] 设备标识（device-meta.json） ...
[结论] 本地最新 token 有效，剩余 11.0 天
```

退出码 `0` = 有有效 token，`1` = 无/过期，可用于批处理判断。

### 方式2：完整提取（token 变更后跑一次，生成 auth.json）

```powershell
python get_teleai_token.py --test -o auth.json
```

做的事：解密 token.json + 扫描散落 JWT → 选**过期最晚**的一枚 → 连同 installId/deviceId 写入 `auth.json` → `--test` 附加联网验证（输出 `[验证成功] Token 有效`）。

### 方式3：手动快速验一眼（不跑脚本）

PowerShell 解码 auth.json 里 JWT 的过期时间：

```powershell
$t = (Get-Content auth.json -Raw | ConvertFrom-Json).token
$p = $t.Split(':')[-1].Split('.')[1]
$p += '=' * ((4 - $p.Length % 4) % 4)
$payload = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($p)) | ConvertFrom-Json
$payload.accountName
[DateTimeOffset]::FromUnixTimeSeconds($payload.exp).LocalDateTime
```

---

## 四、常见判断与处理对照

| 现象（脚本输出） | 含义 | 处理 |
|---|---|---|
| `[1]` 有效，`[2]` 标注 "≠ 客户端最新" | 客户端有更新 token，auth.json 是旧的 | 重跑 `get_teleai_token.py --test -o auth.json` |
| `[1]` 显示 ❌ 已过期 / 未找到 | 客户端登录态失效 | 打开 TeleAgent Desktop 重新登录（约10秒），再跑方式2 |
| `[验证成功] Token 有效` 但巡检报 401 | auth.json 与脚本用的凭据不一致 | 确认巡检命令 `--teleai-auth` 指向的路径 |
| `[3]` 警告里出现"已过期 X 天" | 散落旧 JWT 过期，**不影响**最终结果 | 无需处理（脚本自动选最新一枚） |
| `[4]` 出现多份 device-meta | 历史装机残留 | 用 `check_teleai_token.py` 显示的 `.local\share` 那份为准 |
| 剩余 < 3 天 | approaching 过期 | 尽快安排一次重新登录，避免巡检当天失效 |

---

## 五、工具清单（本系列全套）

| 脚本/文件 | 用途 | 触发时机 |
|---|---|---|
| `check_teleai_token.py` | **只查不改**：状态一屏看完 | 日常巡检前、任何"token 还能用吗"的疑问 |
| `get_teleai_token.py` | **提取落盘**：解密+扫描+生成 auth.json+联网验证 | 登录客户端后、或 auth.json 过期时 |
| `gateway_curl.ps1` | 文本对话 + user_info 手动验证 | 需要看原始 curl 响应时 |
| `gen_vision_curl.py` | 生成分图接口可复制的 curl（自动签名+body落盘） | 要看判图原始响应时 |
| `teleai_vision_demo.py` | 判图 Python 直调（不走 curl） | 快速单图测试 |
| `auth.json` | 当前在用的凭据文件（明文，保密） | 所有判图调用引用它 |

---

## 六、注意事项

1. **`auth.json` 是明文 token**，包含完整登录凭据，不要外发、不要提交到代码库；远程传凭据走文件传输渠道
2. **两套认证头别混**：判图 `/api/v1/chat/completions` 用 `superagent-auth-v1` 签名头（对整个 body 签名，**换图/换提问必须重签**）；`/cowork/user_info` 只用简单头（X-Token + 时间戳 + nonce）
3. token 有效期 29 天，**建议每月固定日期**（如每月 10 号）重新登录一次客户端并重跑提取，比记"还剩几天"更省心
4. 脚本解密 token.json 依赖本机 Windows 账户的 DPAPI（跨机器/跨用户无法解密，属正常保护）
5. 若客户端大版本升级后机制变化（如新增自动刷新），以重新逆向为准；`teleagent-self-repair` 技能的 `references/teleai-gateway-token.md` 有排查备忘
