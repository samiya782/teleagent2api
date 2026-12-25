"""Serve the local HTML interface for one interactive Windows session."""
import json
import secrets
import subprocess
import sys
import threading
import webbrowser
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

HERE = Path(__file__).resolve().parent
PAGES = {"/": ("index.html", "text/html"), "/app.js": ("app.js", "text/javascript")}
ACTIONS = {"/api/status": "status", "/api/launch": "launch", "/api/ask": "ask"}
BUSY = threading.Lock()


def desktop(request):
    try:
        worker = subprocess.run(
            [sys.executable, "-B", "-X", "utf8", str(HERE / "desktop.py")],
            input=json.dumps(request), capture_output=True, encoding="utf-8",
            cwd=HERE, timeout=125 if request["action"] == "ask" else 30, check=True,
        )
        return json.loads(worker.stdout)
    except subprocess.TimeoutExpired:
        return {"error": "等待桌面端超时。请检查原任务状态，避免重复提交。"}
    except (OSError, ValueError, subprocess.CalledProcessError):
        return {"error": "本机组件没有正常返回，请检查启动器及客户端状态。"}


def normalize(value):
    if not isinstance(value, str) or len(value) > 1000:
        return ""
    text = " ".join(value.splitlines()).replace("\t", " ").strip()
    if any(ord(c) < 32 or 0xD800 <= ord(c) <= 0xDFFF or c == "\x7f" for c in text):
        return ""
    return text


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass  # No prompt, response, or session logging.

    def setup(self):
        super().setup()
        self.connection.settimeout(8)

    def send_data(self, status, data, kind="application/json"):
        if isinstance(data, dict):
            data = json.dumps(data, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", f"{kind}; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header("Referrer-Policy", "no-referrer")
        self.send_header("Content-Security-Policy",
                         "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; "
                         "connect-src 'self'; img-src data:; frame-ancestors 'none'; "
                         "form-action 'none'; base-uri 'none'")
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        if self.headers.get("Host") != self.server.host or self.path not in PAGES:
            return self.send_data(404, {"error": "页面不存在"})
        name, kind = PAGES[self.path]
        self.send_data(200, (HERE / name).read_bytes(), kind)

    def do_POST(self):
        key = self.headers.get("X-Session", "")
        if (self.headers.get("Host") != self.server.host
                or self.headers.get("Origin") != "http://" + self.server.host
                or not key.isascii() or not secrets.compare_digest(key, self.server.key)):
            return self.send_data(403, {"error": "会话已失效，请用 start.cmd 重新打开网页。"})
        action = ACTIONS.get(self.path)
        if not action:
            return self.send_data(404, {"error": "未知操作"})
        try:
            size = int(self.headers.get("Content-Length", "0"))
            if (not 0 < size <= 8192 or self.headers.get("Transfer-Encoding")
                    or self.headers.get_content_type() != "application/json"):
                raise ValueError
            data = json.loads(self.rfile.read(size))
            if not isinstance(data, dict):
                raise ValueError
        except (ValueError, RecursionError):
            return self.send_data(400, {"error": "请求格式有误。"})
        request = {"action": action}
        if action == "ask":
            request["prompt"] = normalize(data.get("prompt"))
            if not request["prompt"]:
                return self.send_data(400, {"error": "请输入 1 到 1000 字的纯文本。"})
        if not BUSY.acquire(blocking=False):
            return self.send_data(409, {"error": "已有操作进行中，请稍后再试。"})
        try:
            result = desktop(request)
        finally:
            BUSY.release()
        self.send_data(502 if "error" in result else 200, result)


def make_server():
    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    server.host = "127.0.0.1:" + str(server.server_port)
    server.key = secrets.token_urlsafe(32)
    return server


if __name__ == "__main__":
    if sys.platform != "win32":
        sys.exit("请在安装 TeleAgent 的 Windows 上启动。")
    with make_server() as httpd:
        address = f"http://{httpd.host}/#{httpd.key}"
        print("TeleAgent 本机对话已启动。关闭此窗口或按 Ctrl+C 停止服务。")
        print("仅供本机使用，请勿分享下方临时链接。\n" + address, flush=True)
        if "--no-browser" not in sys.argv:
            webbrowser.open(address)
        try:
            httpd.serve_forever()
        except KeyboardInterrupt:
            pass
