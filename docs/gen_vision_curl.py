#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
生成"判图接口"可直接复制执行的 curl 命令（body 落盘 + --data-binary 引用）
用法: python gen_vision_curl.py <图片路径> [提问] [--run]
  --run: 生成后立即执行验证
"""
import base64, hashlib, hmac, json, sys, time, uuid, io, os
import urllib.parse
sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding="utf-8")

WORKDIR = r"换成自己的工作目录"
PATH = "/superCowork/sapi/api/v1/chat/completions"

auth = json.load(open(os.path.join(WORKDIR, "auth.json"), encoding="utf-8"))
token = auth["token"]; install_id = auth["installId"]; device_id = auth["deviceId"]
app_version = auth.get("appVersion", "2.3.1")

img = sys.argv[1] if len(sys.argv) > 1 else os.path.join(WORKDIR, "34130201021322002240_1776138129_人头标注.jpg")
question = sys.argv[2] if len(sys.argv) > 2 and not sys.argv[2].startswith("--") else "描述这张图片的内容"
run = "--run" in sys.argv

# 1. 拼 body 并落盘
ext = os.path.splitext(img)[1].lstrip(".").lower()
mime = {"jpg": "jpeg", "jpeg": "jpeg", "png": "png", "webp": "webp"}.get(ext, "jpeg")
b64 = base64.b64encode(open(img, "rb").read()).decode()
body = {
    "model": "vision-standard",
    "messages": [{
        "role": "user",
        "content": [
            {"type": "image_url", "image_url": {"url": f"data:image/{mime};base64,{b64}"}},
            {"type": "text", "text": question},
        ],
    }],
    "max_tokens": 800,
}
body_file = os.path.join(WORKDIR, ".temp", "vision_body.json")
os.makedirs(os.path.dirname(body_file), exist_ok=True)
body_str = json.dumps(body, ensure_ascii=False)
open(body_file, "w", encoding="utf-8").write(body_str)

# 2. 对 body 文件内容签名（与网关校验逻辑一致）
body_hash = hashlib.sha256(body_str.encode("utf-8")).hexdigest()
timestamp = str(int(time.time()))
nonce = str(uuid.uuid4())
jwt_third = token.split(".")[-1]
basic = f"superagent-auth-v1/{token}/{install_id}/{timestamp}/{nonce}"
derived_key = hmac.new(jwt_third.encode(), basic.encode(), hashlib.sha256).hexdigest()
req_str = "\n".join(["superagent-auth-v1", "POST", PATH, timestamp, nonce, app_version, body_hash])
signature = hmac.new(derived_key.encode(), req_str.encode(), hashlib.sha256).hexdigest()

# 3. 生成可复制的单条 curl（PowerShell 可直接粘贴执行；body 用 @file 引用，绕开命令行长度/转义问题）
url = f"https://agent.teleai.com.cn{PATH}"
body_ps = body_file.replace("'", "''")
cmd = (
    f'curl.exe -sS -X POST "{url}" '
    f'-H "X-Token: {token}" '
    f'-H "X-SuperAgent-Timestamp: {timestamp}" '
    f'-H "X-SuperAgent-Nonce: {nonce}" '
    f'-H "X-SuperAgent-Device-Id: {device_id}" '
    f'-H "X-SuperAgent-Install-Id: {install_id}" '
    f'-H "X-SuperAgent-Sign-Version: v1" '
    f'-H "X-SuperAgent-Signature: {signature}" '
    f'-H "X-App-Version: {app_version}" '
    f'-H "Content-Type: application/json" '
    f'--data-binary "@{body_ps}"'
)

print(f"body 文件: {body_file} ({os.path.getsize(body_file)//1024}KB)")
print(f"图片: {os.path.basename(img)}  提问: {question}\n")
print("===== 可复制的完整 curl 命令 =====")
print(cmd)

if run:
    print("\n===== 立即执行验证 =====")
    os.system(cmd)