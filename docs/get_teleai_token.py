#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
TeleAI 网关 Token 自动获取工具（独立脚本，不属于任何 skill）

功能：
  1. 全目录扫描 TeleAgent 数据，提取所有 JWT
  2. 选择过期时间最晚的有效 token
  3. 自动提取 installId / deviceId
  4. 生成可直接用于巡检判图的 auth.json
  5. 可选验证 token 有效性

用法：
  python get_teleai_token.py                    # 自动生成 auth.json 到当前目录
  python get_teleai_token.py -o /path/auth.json # 指定输出路径
  python get_teleai_token.py --test             # 生成后自动验证

前提：已安装并登录 TeleAgent Desktop 客户端，且至少正常使用过一次。
token 有效期约 6 天，过期后打开客户端正常使用一次即可刷新，再跑本脚本。
"""

import argparse
import base64
import hashlib
import hmac
import json
import os
import re
import sys
import time
import uuid
import urllib.parse
import urllib.request
import urllib.error
from pathlib import Path

# 修复 Windows 终端编码
if sys.platform == "win32":
    try:
        sys.stdout.reconfigure(encoding="utf-8")
        sys.stderr.reconfigure(encoding="utf-8")
    except Exception:
        os.environ.setdefault("PYTHONIOENCODING", "utf-8")


def find_teleagent_dirs() -> list[Path]:
    """定位 TeleAgent 数据目录。"""
    candidates: list[Path] = []
    home = Path.home()
    for p in [
        home / ".local" / "share" / "TeleAgent",
        home / ".config" / "TeleAgent",
        home / "Library" / "Application Support" / "TeleAgent",
    ]:
        if p.exists():
            candidates.append(p)
    xdg = os.environ.get("XDG_DATA_HOME")
    if xdg:
        xdg_path = Path(xdg) / "TeleAgent"
        if xdg_path.exists():
            candidates.append(xdg_path)
    return candidates


UUID_RE = re.compile(
    r"[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}"
)


def _decode_jwt_exp(token: str) -> int:
    """解码 JWT payload 取 exp（过期 Unix 时间戳），失败返回 0。"""
    jwt_part = token.split(":")[-1]
    parts = jwt_part.split(".")
    if len(parts) < 2:
        return 0
    payload_b64 = parts[1]
    pad = 4 - len(payload_b64) % 4
    if pad < 4:
        payload_b64 += "=" * pad
    try:
        payload = json.loads(base64.urlsafe_b64decode(payload_b64))
        return int(payload.get("exp") or 0)
    except Exception:
        return 0


_SIG_LENGTHS = {
    "HS256": 43,   # 32 bytes → 43 base64url chars
    "HS384": 64,   # 48 bytes → 64 base64url chars
    "HS512": 86,   # 64 bytes → 86 base64url chars
    "RS256": 342,  # 256 bytes → 342 base64url chars
    "ES256": 86,   # 64 bytes → 86 base64url chars
}


def _jwt_alg(token: str) -> str:
    """从 JWT header 提取算法名，失败返回空字符串。"""
    jwt_part = token.split(":")[-1]
    parts = jwt_part.split(".")
    if len(parts) < 2:
        return ""
    h_b64 = parts[0]
    pad = 4 - len(h_b64) % 4
    if pad < 4:
        h_b64 += "=" * pad
    try:
        header = json.loads(base64.urlsafe_b64decode(h_b64))
        return header.get("alg", "")
    except Exception:
        return ""


def _extract_jwts_from_bytes(raw: bytes) -> list[str]:
    """从二进制数据中提取所有 JWT token。

    搜索 b'I7Kp2X' 或 b'eyJ' 定位，向后收集可打印 ASCII 字符
    （跳过 LevelDB 二进制控制字节），再验证 JWT 格式。
    根据 header 中的算法截断签名，避免多收集尾部字符。
    """
    tokens: list[str] = []
    seen: set[str] = set()
    for marker in [b"I7Kp2X", b"eyJhbGci"]:
        start = 0
        while True:
            idx = raw.find(marker, start)
            if idx < 0:
                break
            start = idx + 1
            # 向前找租户前缀（如果是 eyJ 搜索）
            begin = idx
            if marker == b"eyJhbGci":
                for back in range(max(0, idx - 20), idx):
                    if raw[back:back + 1] == b":":
                        begin = back + 1
                        break
            # 向后提取可打印 ASCII
            chars: list[str] = []
            i = begin
            max_end = min(len(raw), begin + 800)
            while i < max_end:
                b = raw[i]
                if b == 0:
                    break
                if 33 <= b <= 126:
                    chars.append(chr(b))
                i += 1
            text = "".join(chars)
            m = re.match(
                r"([A-Za-z0-9_-]+:)?eyJ[A-Za-z0-9_-]+\.([A-Za-z0-9_-]+)\.([A-Za-z0-9_-]+)",
                text,
            )
            if m:
                token = m.group(0)
                if token.count(".") != 2 or len(token) <= 80:
                    continue
                # 根据 header 算法截断签名部分
                alg = _jwt_alg(token)
                if alg in _SIG_LENGTHS:
                    jwt_part = token.split(":")[-1]
                    parts = jwt_part.split(".")
                    expected_sig_len = _SIG_LENGTHS[alg]
                    if len(parts[2]) > expected_sig_len:
                        sig = parts[2][:expected_sig_len]
                        prefix = token[:token.rfind(".") + 1]
                        token = prefix + sig
                if token not in seen:
                    seen.add(token)
                    tokens.append(token)
    return tokens


# 只扫描这些子目录（已知含 token），避免遍历 runtimes(38k文件) 等大目录
_SCAN_SUBDIRS = [
    "logs",               # TeleAgent 日志，含完整 JWT
    "log",                # super-agent 日志，含完整 JWT
    "Local Storage",       # LevelDB，含 token / installId
    "Cache/Cache_Data",    # Chromium 缓存块，含有效 JWT
    "im-service",          # IM 服务日志
]

# 单文件大小上限（跳过大日志文件，如 189MB 的 runtime log）
_MAX_FILE_SIZE = 10 * 1024 * 1024  # 10 MB


def _dpapi_unprotect(data: bytes) -> bytes:
    """用 Windows DPAPI (CryptUnprotectData) 解密数据，仅限 Windows。"""
    import ctypes
    from ctypes import wintypes

    class DATA_BLOB(ctypes.Structure):
        _fields_ = [
            ("cbData", wintypes.DWORD),
            ("pbData", ctypes.POINTER(ctypes.c_char)),
        ]

    crypt32 = ctypes.windll.crypt32
    inblob = DATA_BLOB(
        len(data), ctypes.cast(ctypes.create_string_buffer(data),
                               ctypes.POINTER(ctypes.c_char)))
    outblob = DATA_BLOB()
    ok = crypt32.CryptUnprotectData(
        ctypes.byref(inblob), None, None, None, None, 0, ctypes.byref(outblob))
    if not ok:
        raise OSError("CryptUnprotectData failed")
    try:
        return ctypes.string_at(outblob.pbData, outblob.cbData)
    finally:
        ctypes.windll.kernel32.LocalFree(outblob.pbData)


def _aes_gcm_decrypt(key: bytes, blob: bytes) -> bytes:
    """Chromium os_crypt v1 格式解密：'v10'(3) + nonce(12) + ciphertext+tag。"""
    from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    nonce = blob[3:15]
    ct_tag = blob[15:]
    return AESGCM(key).decrypt(nonce, ct_tag, None)


def read_encrypted_app_token(ta_dir: Path) -> dict:
    """读取新版客户端 app-auth/token.json 的明文 token。

    新版客户端（Electron safeStorage / Chromium os_crypt）把 token 以
    'DPAPI保护的AES-256-GCM' 形式写入 users/*/app-auth/token.json，
    传统明文扫描无法发现。这里用 DPAPI 解出 AES key，再解 token。
    返回 {token, installId, deviceId} 或空 dict（仅限 Windows）。
    """
    if sys.platform != "win32":
        return {}

    # 1) 解出 AES key：Local State 里的 encrypted_key（DPAPI 前缀 + DPAPI blob）
    local_state = ta_dir / "Local State"
    if not local_state.is_file():
        return {}
    try:
        cfg = json.loads(
            local_state.read_text(encoding="utf-8", errors="ignore"))
        enc_key = cfg.get("os_crypt", {}).get("encrypted_key", "")
        if not enc_key:
            return {}
        raw = base64.b64decode(enc_key)
        if raw[:5] != b"DPAPI":
            return {}
        aes_key = _dpapi_unprotect(bytes(raw[5:]))
        if len(aes_key) != 32:
            return {}
    except Exception:
        return {}

    # ---- 2) 遍历各用户 app-auth/token.json 并解密
    users_root = ta_dir / "users"
    if not users_root.is_dir():
        return {}
    for token_file in users_root.rglob("app-auth/token.json"):
        try:
            tj = json.loads(
                token_file.read_text(encoding="utf-8", errors="ignore"))
            enc = tj.get("encryptedToken")
            if not enc:
                continue
            blob = base64.b64decode(enc)
            if blob[:3] != b"v10":
                continue
            plain = _aes_gcm_decrypt(aes_key, bytes(blob))
            token = plain.decode("utf-8", errors="replace").strip()
            if not token:
                continue
            # installId / deviceId 取自 app-auth 旁的 device-meta.json
            install_id = device_id = ""
            meta = token_file.parent / "device-meta.json"
            if meta.is_file():
                try:
                    m = json.loads(
                        meta.read_text(encoding="utf-8", errors="ignore"))
                    install_id = m.get("installId", "")
                    device_id = m.get("deviceId", "")
                except Exception:
                    pass
            if not install_id:
                # 回退：全局搜索 device-meta.json（新版可能放在 Roaming 的 app-auth）
                for d in (ta_dir, Path.home() / "AppData" / "Roaming" / "TeleAgent"):
                    if not d.is_dir():
                        continue
                    for m in d.rglob("device-meta.json"):
                        try:
                            mm = json.loads(
                                m.read_text(encoding="utf-8", errors="ignore"))
                            install_id = mm.get("installId", "")
                            device_id = mm.get("deviceId", "")
                            if install_id:
                                break
                        except Exception:
                            continue
                    if install_id:
                        break
            print(f"  [发现] 新版加密 token: {token_file}")
            print(f"  [Auth] installId={install_id} deviceId={device_id}")
            return {
                "token": token,
                "installId": install_id,
                "deviceId": device_id,
            }
        except Exception:
            continue
    return {}


def scan_all(ta_dir: Path) -> dict:
    """扫描关键目录，提取所有 JWT 和 UUID，选择过期最晚的 token。"""
    best_token = ""
    best_exp = 0
    best_install = ""
    best_device = ""
    files_scanned = 0
    tokens_found = 0

    # 构建待扫描的目录列表
    scan_dirs: list[Path] = []
    for sub in _SCAN_SUBDIRS:
        d = ta_dir / sub
        if d.is_dir():
            scan_dirs.append(d)
    # 新版客户端把用户数据放在 Partitions/<owner>/ 下，补充扫描
    part_dir = ta_dir / "Partitions"
    if part_dir.is_dir():
        for owner in part_dir.iterdir():
            if not owner.is_dir():
                continue
            for sub in _SCAN_SUBDIRS:
                d = owner / sub
                if d.is_dir():
                    scan_dirs.append(d)
    # 也扫描根目录下的散落小文件（.updaterId 等）
    scan_dirs.append(ta_dir)

    for d in scan_dirs:
        if d == ta_dir:
            # 根目录只扫直接子文件，不递归
            items = [f for f in ta_dir.iterdir() if f.is_file()]
        else:
            items = list(d.rglob("*"))
        for f in items:
            if not f.is_file():
                continue
            try:
                size = f.stat().st_size
            except Exception:
                continue
            if size == 0 or size > _MAX_FILE_SIZE:
                continue
            try:
                raw = f.read_bytes()
            except Exception:
                continue
            files_scanned += 1

            # 提取 JWT
            jwts = _extract_jwts_from_bytes(raw)
            for t in jwts:
                tokens_found += 1
                exp = _decode_jwt_exp(t)
                if exp > best_exp:
                    best_exp = exp
                    best_token = t

            # 提取 UUID（installId / deviceId）
            if not best_install:
                text = raw.decode("latin-1", errors="ignore")
                uuids = UUID_RE.findall(text)
                if uuids:
                    best_install = uuids[0]
                    best_device = uuids[0]

    # 补充：.updaterId
    if not best_install:
        uid_file = ta_dir / ".updaterId"
        if uid_file.is_file():
            val = uid_file.read_text(encoding="utf-8", errors="ignore").strip()
            if UUID_RE.fullmatch(val):
                best_install = val
                best_device = val

    print(f"  扫描 {files_scanned} 个文件，发现 {tokens_found} 个 JWT")

    # 检查 token 有效期
    if best_token:
        now = int(time.time())
        if best_exp > 0:
            remaining = (best_exp - now) / 86400
            if now >= best_exp:
                print(f"  [警告] 最新 token 已过期 {abs(remaining):.1f} 天")
            else:
                print(f"  [OK] 最新 token 剩余有效 {remaining:.1f} 天")
        print(f"  Token: {best_token[:40]}...")
    else:
        print("  [未找到] 未在目录中发现任何 JWT token")

    return {
        "token": best_token,
        "installId": best_install,
        "deviceId": best_device,
        "appVersion": "2.3.1",
    }


def generate_auth_json(info: dict, output_path: str) -> Path:
    """生成 auth.json。"""
    auth_data = {
        "token": info["token"],
        "installId": info["installId"],
        "deviceId": info["deviceId"],
        "appVersion": info.get("appVersion", "2.3.1"),
    }
    out = Path(output_path).resolve()
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(auth_data, indent=2, ensure_ascii=False), encoding="utf-8")
    print(f"\n[完成] auth.json 已生成: {out}")
    return out


def test_token(auth_path: Path) -> bool:
    """用 TeleAI 网关发测试请求验证 token。"""
    auth = json.loads(auth_path.read_text(encoding="utf-8"))
    token = auth["token"]
    install_id = auth.get("installId", "")
    device_id = auth.get("deviceId", "")
    app_version = auth.get("appVersion", "2.3.1")

    url = "https://agent.teleai.com.cn/superCowork/sapi/api/v1/chat/completions"
    body = json.dumps({
        "model": "vision-standard",
        "messages": [{"role": "user", "content": "请回复OK"}],
        "max_tokens": 10,
    })
    timestamp = str(int(time.time()))
    nonce = str(uuid.uuid4())
    parsed = urllib.parse.urlparse(url)
    body_sha256 = hashlib.sha256(body.encode()).hexdigest()
    jwt_third = token.split(".")[-1]
    basic = f"superagent-auth-v1/{token}/{install_id}/{timestamp}/{nonce}"
    derived_key = hmac.new(jwt_third.encode(), basic.encode(), hashlib.sha256).hexdigest()
    req_str = "\n".join([
        "superagent-auth-v1", "POST", parsed.path, timestamp, nonce, app_version, body_sha256,
    ])
    sig = hmac.new(derived_key.encode(), req_str.encode(), hashlib.sha256).hexdigest()

    headers = {
        "X-Token": token,
        "X-SuperAgent-Timestamp": timestamp,
        "X-SuperAgent-Nonce": nonce,
        "X-SuperAgent-Device-Id": device_id,
        "X-SuperAgent-Install-Id": install_id,
        "X-SuperAgent-Sign-Version": "v1",
        "X-SuperAgent-Signature": sig,
        "X-App-Version": app_version,
        "Content-Type": "application/json",
    }

    print("\n[验证] 正在向 TeleAI 网关发送测试请求...")
    req = urllib.request.Request(url, data=body.encode(), headers=headers, method="POST")
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            resp_body = json.loads(resp.read().decode())
            content = resp_body.get("choices", [{}])[0].get("message", {}).get("content", "")
            print(f"[验证成功] 网关返回: {content[:200]}")
            print(f"[验证成功] Token 有效！auth.json 可用于巡检判图。")
            return True
    except urllib.error.HTTPError as e:
        err_body = e.read().decode(errors="ignore")
        print(f"[验证失败] HTTP {e.code}: {err_body[:300]}")
        if e.code in (401, 403):
            print("[提示] Token 可能已过期，请打开 TeleAgent Desktop 客户端正常使用一次后重新运行。")
        return False
    except Exception as e:
        print(f"[验证失败] {e}")
        return False


def main():
    parser = argparse.ArgumentParser(
        description="TeleAI 网关 Token 自动获取工具",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog="""
示例:
  python get_teleai_token.py                    # 自动生成 auth.json
  python get_teleai_token.py -o ./my_auth.json  # 指定输出路径
  python get_teleai_token.py --test             # 生成后自动验证
        """,
    )
    parser.add_argument("-o", "--output", default="auth.json", help="输出路径（默认 ./auth.json）")
    parser.add_argument("--test", action="store_true", help="生成后自动验证 token")
    args = parser.parse_args()

    print("=" * 60)
    print("  TeleAI 网关 Token 自动获取工具")
    print("=" * 60)

    dirs = find_teleagent_dirs()
    if not dirs:
        print("[ERROR] 未找到 TeleAgent 数据目录。请确认已安装并登录 TeleAgent Desktop 客户端。")
        sys.exit(1)

    best_info = {"token": "", "installId": "", "deviceId": "", "appVersion": "2.3.1"}
    for ta_dir in dirs:
        print(f"\n[扫描] {ta_dir}")
        info = scan_all(ta_dir)
        if info["token"] and not best_info["token"]:
            best_info = info
        elif info["token"] and best_info["token"]:
            # 取过期更晚的
            e1 = _decode_jwt_exp(info["token"])
            e2 = _decode_jwt_exp(best_info["token"])
            if e1 > e2:
                best_info = info
        if info["installId"] and not best_info["installId"]:
            best_info["installId"] = info["installId"]
            best_info["deviceId"] = info["deviceId"]

        # 新版客户端：尝试读取 app-auth/token.json 的加密 token，与明文比较取最新
        enc = read_encrypted_app_token(ta_dir)
        if enc.get("token"):
            e_enc = _decode_jwt_exp(enc["token"])
            e_cur = _decode_jwt_exp(best_info["token"]) if best_info["token"] else 0
            if e_enc > e_cur:
                best_info["token"] = enc["token"]
                if enc.get("installId"):
                    best_info["installId"] = enc["installId"]
                    best_info["deviceId"] = enc["deviceId"]

    if not best_info["token"]:
        print("\n[ERROR] 未找到有效 token。请确认：")
        print("  1. TeleAgent Desktop 客户端已安装并登录")
        print("  2. 至少正常使用过一次（客户端会自动获取 token）")
        print("  3. 如果之前用过但 token 过期，打开客户端正常使用一次再跑本脚本")
        sys.exit(1)

    auth_path = generate_auth_json(best_info, args.output)

    print("\n" + "=" * 60)
    print("  使用方法（巡检判图）")
    print("=" * 60)
    print(f"""
  手动命令（分步）:
    # 抽帧
    python run_inspect.py --mode capture --config cred.json --devices-file devices.json --out-dir ./run1

    # 判图（TeleAI 网关，速度快约 1.6 秒/张）
    python run_inspect.py --mode vision --out-dir ./run1 --vl-backend teleai --teleai-auth {auth_path}

    # 出 Excel
    python run_inspect.py --mode report --out-dir ./run1
    """)

    if args.test:
        test_token(auth_path)

    print("\n[完成] 全部操作结束。")


if __name__ == "__main__":
    main()
