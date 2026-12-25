"""One Windows UI action per process. No client profile or browser storage access."""
import ctypes
from ctypes import wintypes
import json
import os
from pathlib import Path
import subprocess
import sys
import time
import winreg
from _ctypes import COMError

USER = ctypes.WinDLL("user32", use_last_error=True)
KERNEL = ctypes.WinDLL("kernel32", use_last_error=True)
USER.FindWindowW.restype = USER.GetForegroundWindow.restype = wintypes.HWND
KERNEL.OpenProcess.restype = wintypes.HANDLE
KERNEL.QueryFullProcessImageNameW.argtypes = (
    wintypes.HANDLE, wintypes.DWORD, wintypes.LPWSTR, ctypes.POINTER(wintypes.DWORD)
)
KERNEL.CloseHandle.argtypes = (wintypes.HANDLE,)
TITLE = "TeleAgent 星辰超级智能体"
APP = "TeleAgent.exe"
UNINSTALL = r"SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall"
BLANK = " \t\r\n\u200b\ufeff"


class DesktopError(Exception):
    pass


def installation():
    """Read only the Windows uninstall record for this desktop product."""
    for hive in (winreg.HKEY_CURRENT_USER, winreg.HKEY_LOCAL_MACHINE):
        for prefix in (UNINSTALL, UNINSTALL.replace("SOFTWARE", r"SOFTWARE\WOW6432Node")):
            try:
                with winreg.OpenKey(hive, prefix) as root:
                    for i in range(winreg.QueryInfoKey(root)[0]):
                        try:
                            with winreg.OpenKey(root, winreg.EnumKey(root, i)) as entry:
                                if winreg.QueryValueEx(entry, "DisplayName")[0] != "TeleAgent":
                                    continue
                                icon = winreg.QueryValueEx(entry, "DisplayIcon")[0]
                                path = Path(icon.rsplit(",", 1)[0].strip('"'))
                                if (path.drive and not path.drive.startswith("\\")
                                        and path.name == APP and path.is_file()):
                                    return path, winreg.QueryValueEx(entry, "DisplayVersion")[0]
                        except OSError:
                            continue
            except OSError:
                continue
    for base in ("LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)"):
        if base not in os.environ:
            continue
        folder = Path(os.environ[base])
        if base == "LOCALAPPDATA":
            folder /= "Programs"
        exe = folder / "TeleAgent" / APP
        if exe.is_file():
            return exe, ""
    raise DesktopError("未找到 TeleAgent 安装记录。请确认已在本机安装 Windows 桌面版。")


def window(exe):
    handle = USER.FindWindowW("Chrome_WidgetWin_1", TITLE)
    if not handle:
        return None
    pid = wintypes.DWORD()
    USER.GetWindowThreadProcessId(handle, ctypes.byref(pid))
    process = KERNEL.OpenProcess(0x1000, False, pid.value)  # PROCESS_QUERY_LIMITED_INFORMATION
    if not process:
        raise DesktopError("无法确认窗口身份，请在相同用户和权限下运行客户端与启动器。")
    try:
        buf = ctypes.create_unicode_buffer(32768)
        size = wintypes.DWORD(len(buf))
        if (not KERNEL.QueryFullProcessImageNameW(process, 0, buf, ctypes.byref(size))
                or Path(buf.value) != exe):
            raise DesktopError("窗口与安装记录不匹配，已停止操作。")
    finally:
        KERNEL.CloseHandle(process)
    return handle


def activate(exe):
    handle = window(exe)
    if not handle or not USER.IsWindowVisible(handle):
        subprocess.Popen([str(exe)], cwd=exe.parent, stdin=subprocess.DEVNULL,
                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            handle = window(exe)
            if handle and USER.IsWindowVisible(handle):
                break
            time.sleep(0.4)
    if not handle or not USER.IsWindowVisible(handle):
        raise DesktopError("已请求启动客户端，请确认主窗口已打开并完成登录。")
    if USER.IsIconic(handle):
        USER.ShowWindow(handle, 9)  # SW_RESTORE
    USER.SetForegroundWindow(handle)
    root = ui.ControlFromHandle(handle)
    if USER.GetForegroundWindow() != handle:
        root.SetFocus()
    return handle, root


def controls(root):
    return [node for node, _ in ui.WalkControl(root)]


def composer(nodes):
    edits = [n for n in nodes if n.ControlType == ui.ControlType.EditControl
             and "slate-placeholder" in n.ClassName]
    runs = [n for n in nodes if n.ControlType == ui.ControlType.ButtonControl
            and n.Name == "运行" and not n.IsOffscreen]
    if len(edits) == len(runs) == 1:
        return edits[0], runs[0]
    return None


def empty_task(root):
    deadline = time.monotonic() + 12
    while time.monotonic() < deadline:
        nodes = controls(root)
        form = composer(nodes)
        if form:
            break
        time.sleep(0.35)
    else:
        raise DesktopError("没有找到可用的输入框。请先登录、结束正在执行的任务并关闭弹窗。")
    edit, run = form
    if run.IsEnabled or edit.GetValuePattern().Value.strip(BLANK):
        raise DesktopError("客户端有未提交的内容，请先处理草稿。网页没有覆盖它。")
    create = [n for n in nodes if n.ControlType == ui.ControlType.ButtonControl
              and n.Name == "新建任务" and n.IsEnabled and not n.IsOffscreen]
    if not create:
        raise DesktopError("请展开客户端左侧栏，确认“新建任务”可见。")
    # The global action is the wide labelled button, not a per-workspace icon.
    main = max(create, key=lambda n: n.BoundingRectangle.width())
    if main.BoundingRectangle.width() < 80:
        raise DesktopError("请展开客户端左侧栏后再试。")
    main.GetInvokePattern().Invoke()
    time.sleep(0.6)
    for _ in range(12):
        nodes = controls(root)
        form = composer(nodes)
        if form and not any("markdown-content--assistant" in n.ClassName
                            or n.Name == "编辑" for n in nodes):
            edit, run = form
            if not run.IsEnabled and not edit.GetValuePattern().Value.strip(BLANK):
                edit.SetFocus()
                time.sleep(0.15)
                return edit
        time.sleep(0.25)
    raise DesktopError("不能确认已打开空白任务，未发送。请手动新建空白任务后再试。")


def submit(exe, handle, root, prompt):
    edit = empty_task(root)
    data = prompt.encode("utf-16-le")
    for i in range(0, len(data), 2):
        if i % 64 == 0:
            if (window(exe) != handle or USER.GetForegroundWindow() != handle
                    or not edit.HasKeyboardFocus):
                raise DesktopError("输入焦点已变化，未点击运行。请检查 TeleAgent 草稿。")
            time.sleep(0.025)
        # Direct Unicode WM_CHAR to this window only, never global keys or clipboard.
        unit = int.from_bytes(data[i:i+2], "little")
        if not USER.PostMessageW(handle, 0x102, unit, 1):
            raise DesktopError("文本输入中断，未点击运行。请检查客户端草稿。")
    for _ in range(12):
        time.sleep(0.2)
        form = composer(controls(root))
        if not form:
            continue
        edit, run = form
        if (edit.HasKeyboardFocus and run.IsEnabled and window(exe) == handle
                and USER.GetForegroundWindow() == handle
                and edit.GetValuePattern().Value.strip(BLANK) == prompt):
            run.GetInvokePattern().Invoke()
            return
    raise DesktopError("文本与输入框内容不一致或客户端未就绪，未点击运行。请检查草稿。")


def response(nodes, prompt):
    """Only take the assistant block after our exact question, never sidebar text."""
    matched = False
    for node in nodes:
        if node.ControlType != ui.ControlType.GroupControl:
            continue
        classes = node.ClassName.split()
        if "whitespace-pre-wrap" in classes and "break-words" in classes:
            text = "".join(c.Name for c in controls(node)
                           if c.ControlType == ui.ControlType.TextControl)
            if matched or text.strip() != prompt:
                return None
            matched = True
        if matched and "markdown-content--assistant" in classes:
            parts = []
            for child in controls(node):
                if "markdown-copy-actions" in child.ClassName:
                    return "\n".join(parts).strip() or None
                if child.ControlType == ui.ControlType.TextControl and child.Name:
                    parts.append(child.Name)
    return None


def wait_reply(exe, handle, root, prompt):
    deadline = time.monotonic() + 80
    previous = None
    while time.monotonic() < deadline:
        time.sleep(0.6)
        if window(exe) != handle:
            break
        # React replaces controls while streaming. Drop stale snapshots and
        # retry the read only. Invoking Run a second time could incur charges.
        try:
            nodes = controls(root)
            answer = response(nodes, prompt)
            if answer and answer == previous and composer(nodes):
                return answer
            previous = answer
        except (COMError, OSError, LookupError):
            previous = None
    raise DesktopError("未能确认完整回复。请在 TeleAgent 查看任务状态，避免重复提交。")


def action(request):
    exe, version = installation()
    kind = request["action"]
    result = {"version": version, "running": bool(window(exe))}
    if kind == "status":
        return result
    global ui
    import uiautomation as ui
    previous = USER.GetForegroundWindow()
    handle, root = activate(exe)
    result["running"] = True
    if kind == "ask":
        prompt = request["prompt"]
        submit(exe, handle, root, prompt)
        result["answer"] = wait_reply(exe, handle, root, prompt)
        if previous and previous != handle and USER.GetForegroundWindow() == handle:
            USER.SetForegroundWindow(previous)
    return result


if __name__ == "__main__":
    try:
        output = action(json.load(sys.stdin))
    except DesktopError as exc:
        output = {"error": str(exc)}
    except ImportError:
        output = {"error": "缺少 Windows 界面组件，请按说明安装 requirements.txt 中的依赖。"}
    except Exception as exc:
        output = {"error": f"桌面操作中断（{type(exc).__name__}）。请先检查客户端任务，避免重复提交。"}
    print(json.dumps(output, ensure_ascii=True))
