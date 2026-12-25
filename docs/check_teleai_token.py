#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
TeleAI 网关本地 Token 状态查询工具（只查不改，不落盘任何凭据）

功能：
  1. 列出本地所有 token 存放位置及状态
  2. 解密 users/<uid>/app-auth/token.json（DPAPI+AES-GCM），解析 JWT 明细
  3. 扫描日志/缓存中的散落 JWT（参照 get_teleai_token.py，仅展示不提取写入）
  4. 可选联网验证（--online，调 user_info 轻量接口）

用法：
  python check_teleai_token.py             # 本地查询（默认）
  python check_teleai_token.py --online    # 本地查询 + 联网验证 token 是否真的能用
  python check_teleai_token.py --show      # 额外显示 token 前 60 字符（脱敏预览）

退出码：0=有有效token  1=无token或全部过期
"""
import argparse
import base64
import ctypes
import json
import os
import re
import sys
import time
import uuid
import urllib.request
import urllib.error
from ctypes import wintypes
from pathlib import Path

if sys.platform == "win32":
    try:
        sys.stdout.reconfigure(encoding="utf-8")
        sys.stderr.reconfigure(encoding="utf-8")
    except Exception:
        os.environ.setdefault("PYTHONIOENCODING", "utf-8")

DEFAULT_AUTH = Path(__file__).parent / "auth.json"
UUID_RE = re.compile(r"[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}")
WARN_DAYS = 3.0


# ---------------- JWT 解析 ----------------

def jwt_payload(token: str) -> dict:
    """解码 JWT payload，失败返回 {}。"""
    jwt_part = token.split(":")[-1]
    parts = jwt_part.split(".")
    if len(parts) != 3:
        return {}
    p = parts[1]
    p += "=" * (-len(p) % 4)
    try:
        return json.loads(base64.urlsafe_b64decode(p))
    except Exception:
        return {}


def fmt_ts(ts) -> str:
    if not ts:
        return "-"
    return time.strftime("%Y-%m-%d %H:%M:%S", time.localtime(int(ts)))


def token_report(token: str) -> dict:
    """返回 token 状态摘要。"""
    pl = jwt_payload(token)
    exp = int(pl.get("exp") or 0)
    remaining = (exp - time.time()) / 86400 if exp else -1
    return {
        "payload": pl,
        "exp": exp,
        "remaining_days": remaining,
        "expired": exp and time.time() >= exp,
        "account": pl.get("accountName", "?"),
        "tenant": pl.get("tenant", "?"),
    }


# ---------------- 位置1：app-auth/token.json（新版加密，权威来源） ----------------

def _dpapi_unprotect(data: bytes) -> bytes:
    class DATA_BLOB(ctypes.Structure):
        _fields_ = [("cbData", wintypes.DWORD),
                    ("pbData", ctypes.POINTER(ctypes.c_char))]
    crypt32 = ctypes.windll.crypt32
    inblob = DATA_BLOB(len(data), ctypes.cast(
        ctypes.create_string_buffer(data), ctypes.POINTER(ctypes.c_char)))
    outblob = DATA_BLOB()
    ok = crypt32.CryptUnprotectData(
        ctypes.byref(inblob), None, None, None, None, 0, ctypes.byref(outblob))
    if not ok:
        raise OSError("CryptUnprotectData failed")
    try:
        return ctypes.string_at(outblob.pbData, outblob.cbData)
    finally:
        ctypes.windll.kernel32.LocalFree(outblob.pbData)


def decrypt_app_auth(ta_dir: Path):
    """解密 app-auth/token.json，返回 [(user_dir, token)]。"""
    results = []
    local_state = ta_dir / "Local State"
    if not local_state.is_file():
        return results
    try:
        cfg = json.loads(local_state.read_text(encoding="utf-8", errors="ignore"))
        enc_key = cfg.get("os_crypt", {}).get("encrypted_key", "")
        raw = base64.b64decode(enc_key)
        if raw[:5] != b"DPAPI":
            return results
        aes_key = _dpapi_unprotect(bytes(raw[5:]))
        if len(aes_key) != 32:
            return results
        from cryptography.hazmat.primitives.ciphers.aead import AESGCM
        for token_file in (ta_dir / "users").rglob("app-auth/token.json"):
            try:
                tj = json.loads(token_file.read_text(encoding="utf-8", errors="ignore"))
                blob = base64.b64decode(tj.get("encryptedToken", ""))
                if blob[:3] != b"v10":
                    continue
                plain = AESGCM(aes_key).decrypt(blob[3:15], blob[15:], None)
                token = plain.decode("utf-8", errors="replace").strip()
                if token:
                    # 用户目录名：users/<uid>/app-auth/token.json → 取 uid；直接挂根下则取上级目录名
                    udir = token_file.parent.parent if token_file.parent.name == "app-auth" else token_file.parent
                    results.append((udir, token))
            except Exception:
                continue
    except Exception:
        pass
    return results


# ---------------- 位置2：auth.json（工作区提取产物） ----------------

def check_auth_json(path: Path):
    if not path.is_file():
        return None
    try:
        d = json.loads(path.read_text(encoding="utf-8"))
        tok = d.get("token", "")
        if not tok:
            return None
        return {"path": path, "mtime": path.stat().st_mtime, "token": tok}
    except Exception:
        return None


# ---------------- 位置3：日志/缓存散落 JWT（明文扫描） ----------------

def scan_stray_jwts(ta_dir: Path, max_files=400):
    """快速扫描小文件里的裸 JWT，返回去重列表 [(文件名, token)]。"""
    subs = ["logs", "log", "Local Storage", "Cache/Cache_Data", "im-service"]
    hits = {}
    count = 0
    for sub in subs:
        d = ta_dir / sub
        if not d.is_dir():
            continue
        for f in d.rglob("*"):
            if count >= max_files:
                return list(hits.items())
            if not f.is_file():
                continue
            try:
                size = f.stat().st_size
                if size == 0 or size > 10 * 1024 * 1024:
                    continue
                raw = f.read_bytes()
                count += 1
            except Exception:
                continue
            for m in re.finditer(
                rb"[A-Za-z0-9_-]{2,10}:eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]{20,}", raw
            ):
                tok = m.group(0).decode("latin-1", errors="ignore")
                if tok.count(".") == 2:
                    hits.setdefault(tok, f.name)
    return list(hits.items())


# ---------------- 联网验证（轻量 user_info，不动积分） ----------------

def online_check(token: str) -> tuple:
    url = "https://agent.teleai.com.cn/superCowork/sapi/cowork/user_info"
    headers = {
        "X-Token": token,
        "X-Timestamp": str(int(time.time())),
        "X-Nonce": str(uuid.uuid4()),
        "X-App-Version": "2.3.1",
        "X-OS-Type": "Windows",
        "Content-Type": "application/json",
    }
    req = urllib.request.Request(url, headers=headers, method="GET")
    try:
        with urllib.request.urlopen(req, timeout=20) as resp:
            d = json.loads(resp.read().decode())
            name = d.get("data", {}).get("accountName", "?")
            return True, f"HTTP 200，账号 {name}，token 可用"
    except urllib.error.HTTPError as e:
        return False, f"HTTP {e.code}：{e.read().decode(errors='ignore')[:120]}"
    except Exception as e:
        return False, str(e)


# ---------------- 主流程 ----------------

def main():
    ap = argparse.ArgumentParser(description="TeleAI 网关本地 token 状态查询")
    ap.add_argument("--online", action="store_true", help="联网验证 token")
    ap.add_argument("--show", action="store_true", help="显示 token 前60字符预览")
    args = ap.parse_args()

    print("=" * 62)
    print("  TeleAI 网关本地 Token 状态查询")
    print("=" * 62)

    ta_dir = Path.home() / ".local" / "share" / "TeleAgent"
    best = None  # (来源, token, report)

    # --- 1) app-auth/token.json（权威：客户端当前登录态） ---
    print("\n[1] 客户端登录凭据（app-auth/token.json，加密存储）")
    pairs = decrypt_app_auth(ta_dir) if sys.platform == "win32" else []
    if not pairs:
        print("    - 未找到或解密失败（客户端未登录过？）")
    for user_dir, tok in pairs:
        r = token_report(tok)
        state = "✅ 有效" if not r["expired"] else "❌ 已过期"
        warn = f"⚠ 剩 {r['remaining_days']:.1f} 天（<{WARN_DAYS}天尽快重新登录）" if not r["expired"] and r["remaining_days"] < WARN_DAYS else ""
        print(f"    - {user_dir.name}")
        print(f"      账号: {r['account']}   租户: {r['tenant']}   状态: {state} {warn}")
        print(f"      签发: {fmt_ts(r['payload'].get('iat'))}   过期: {fmt_ts(r['exp'])}   剩余: {r['remaining_days']:.1f} 天")
        if args.show:
            print(f"      预览: {tok[:60]}...")
        if not best or r["exp"] > best[2]["exp"]:
            best = (f"app-auth/{user_dir.name}", tok, r)

    # --- 2) 工作区 auth.json（上次提取产物） ---
    print("\n[2] 工作区提取产物（auth.json）")
    aj = check_auth_json(DEFAULT_AUTH)
    if not aj:
        print(f"    - {DEFAULT_AUTH} 不存在（运行 get_teleai_token.py 可生成）")
    else:
        r = token_report(aj["token"])
        same = best and aj["token"] == best[1]
        state = "✅ 有效" if not r["expired"] else "❌ 已过期"
        tag = "（与客户端凭据相同）" if same else "（≠ 客户端最新，建议重跑提取）"
        print(f"    - {DEFAULT_AUTH.name}  更新于 {fmt_ts(aj['mtime'])}")
        print(f"      账号: {r['account']}   状态: {state}   剩余: {r['remaining_days']:.1f} 天  {tag}")
        if not best or r["exp"] > best[2]["exp"]:
            best = ("auth.json", aj["token"], r)

    # --- 3) 日志/缓存散落 JWT ---
    print("\n[3] 日志/缓存的散落 JWT（明文，历史痕迹，含过期旧 token）")
    strays = scan_stray_jwts(ta_dir)
    if not strays:
        print("    - 无")
    valid_cnt = 0
    seen_exp = set()
    for tok, fname in strays:
        r = token_report(tok)
        if r["exp"] in seen_exp:
            continue
        seen_exp.add(r["exp"])
        if not r["expired"]:
            valid_cnt += 1
            print(f"    - [仍有效 {r['remaining_days']:.1f}天] {fname}")
        if not best or r["exp"] > best[2]["exp"]:
            best = (f"散落文件 {fname}", tok, r)
    if strays:
        print(f"    （共 {len(strays)} 枚，去重后 {len(seen_exp)} 枚，其中仍有效 {valid_cnt} 枚）")

    # --- 4) device-meta（installId/deviceId 辅助信息） ---
    print("\n[4] 设备标识（device-meta.json）")
    roaming = Path.home() / "AppData" / "Roaming" / "TeleAgent" / "app-auth" / "device-meta.json"
    meta_paths = [ta_dir / "app-auth" / "device-meta.json", roaming]
    meta_paths += list((ta_dir / "users").rglob("app-auth/device-meta.json"))
    shown = set()
    found_any = False
    for mf in meta_paths:
        if not mf.is_file() or str(mf) in shown:
            continue
        shown.add(str(mf))
        found_any = True
        try:
            m = json.loads(mf.read_text(encoding="utf-8", errors="ignore"))
            print(f"    - {mf}")
            print(f"      installId={m.get('installId','?')}  deviceId={m.get('deviceId','?')}")
        except Exception:
            print(f"    - {mf}: 读取失败")
    if not found_any:
        print("    - 未找到")

    # --- 5) 汇总 ---
    print("\n" + "=" * 62)
    if best:
        _, tok, r = best
        if r["expired"]:
            print(f"[结论] 本地最新 token 已于 {fmt_ts(r['exp'])} 过期")
            print("       → 打开 TeleAgent Desktop 重新登录，再跑 get_teleai_token.py 提取")
            sys.exit(1)
        print(f"[结论] 本地最新 token 有效，剩余 {r['remaining_days']:.1f} 天（{fmt_ts(r['exp'])} 过期）")
        if args.online:
            print("[联网] 正在验证……")
            ok, msg = online_check(tok)
            print(("[OK] " if ok else "[FAIL] ") + msg)
            sys.exit(0 if ok else 1)
    else:
        print("[结论] 本地未找到任何 token（客户端未登录？）")
        sys.exit(1)


if __name__ == "__main__":
    main()