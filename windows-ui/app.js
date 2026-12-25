"use strict";
const $ = id => document.getElementById(id);
const field = $("prompt");
const log = $("questions");
let session = "";
let busy = false;

for (let i = 0; i < 41; i++) {
  const path = document.createElementNS("http://www.w3.org/2000/svg", "path");
  path.setAttribute("d", `M-10 ${172+i*2.6} C180 ${10+i*3.2} 305 ${365-i*3.7} 490 ${122+i*2} S650 ${16+i*6} 740 ${75+i*4}`);
  $("waves").append(path);
}

function notice(message, bad = false) {
  $("notice").textContent = message;
  $("notice").classList.toggle("bad", bad);
  $("notice").hidden = !message;
}

function controls(active) {
  busy = active;
  $("launch").disabled = $("send").disabled = !session || busy;
  $("reset").disabled = busy;
  field.readOnly = busy;
  document.querySelectorAll(".sample").forEach(button => { button.disabled = busy; });
}

function status(label, running = false) {
  $("status").textContent = label;
  $("status").dataset.ok = running ? "yes" : "no";
}

async function request(action, data = {}) {
  const response = await fetch("/api/" + action, {
    method: "POST", credentials: "omit", redirect: "error",
    headers: {"Content-Type": "application/json", "X-Session": session},
    body: JSON.stringify(data)
  }).catch(() => {
    status("启动器未连接");
    throw new Error("本机连接已断开。请先核对 TeleAgent 任务，再使用 start.cmd 重新打开网页。");
  });
  const result = await response.json();
  if (response.status === 403) {
    session = "";
    status("会话失效");
  }
  if (!response.ok) throw new Error(result.error || "客户端没有正常响应。");
  const version = result.version ? " · " + result.version : "";
  status((result.running ? "客户端运行中" : "客户端未启动") + version, result.running);
  return result;
}

async function connect(launch) {
  controls(true);
  notice("");
  if (launch) $("launch").lastElementChild.textContent = "正在唤起…";
  try {
    await request(launch ? "launch" : "status");
    if (launch) notice("已唤起 TeleAgent。请确认已登录，再从此页面发送问题。");
  } catch (error) {
    status("请检查客户端");
    notice(error.message, true);
  } finally {
    $("launch").lastElementChild.textContent = "唤起客户端";
    controls(false);
  }
}

function updateCount() { $("length").textContent = field.value.length; }
function scrollLog() { log.scrollTop = log.scrollHeight; }
function add(tag, className, text) {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}

$("form").addEventListener("submit", async event => {
  event.preventDefault();
  const prompt = field.value.trim();
  if (busy || !session) return;
  if (!prompt) { notice("请先输入问题。", true); field.focus(); return; }
  controls(true);
  notice("");
  $("examples").hidden = $("intro").hidden = true;
  $("log").hidden = false;
  field.value = "";
  field.placeholder = "输入下一个问题，将在客户端新建独立任务…";
  updateCount();
  $("send").firstElementChild.textContent = "等待回复";
  const box = add("article", "answer", "");
  const header = add("div", "row between", "");
  const label = add("span", "row who", "TeleAgent");
  label.insertAdjacentHTML("afterbegin", '<svg class="icon"><use href="#spark"/></svg>');
  header.append(label);
  const answer = add("p", "waiting", "正在唤起客户端，请暂时不要切换窗口…");
  box.append(header, answer);
  log.append(add("div", "question", prompt), box);
  scrollLog();
  const timer = setTimeout(() => {
    answer.textContent = "正在等待桌面端回复，请保持任务窗口打开…";
  }, 4500);
  try {
    const result = await request("ask", {prompt});
    if (!result.answer) throw new Error("没有收到文本回复，请在客户端查看任务。");
    answer.className = "";
    answer.textContent = result.answer;
    const copy = add("button", "row copy", "复制回复");
    copy.insertAdjacentHTML("afterbegin", '<svg class="icon"><use href="#copy"/></svg>');
    copy.onclick = async () => {
      try {
        await navigator.clipboard.writeText(result.answer);
        copy.textContent = "已复制";
      } catch { copy.textContent = "请手动复制"; }
    };
    header.append(copy);
  } catch (error) {
    label.textContent = "调用未确认";
    answer.className = "bad";
    answer.textContent = error.message;
    field.value = prompt;
    updateCount();
  } finally {
    clearTimeout(timer);
    controls(false);
    $("send").firstElementChild.textContent = "发送问题";
    scrollLog();
  }
});

field.addEventListener("input", updateCount);
field.addEventListener("keydown", event => {
  if ((event.ctrlKey || event.metaKey) && event.key === "Enter" && !event.isComposing) {
    event.preventDefault();
    if (!busy && session) $("form").requestSubmit();
  }
});
$("help").onclick = () => $("guide").showModal();
$("close").onclick = () => $("guide").close();
$("reset").onclick = () => {
  log.replaceChildren();
  $("examples").hidden = $("intro").hidden = false;
  $("log").hidden = true;
  field.placeholder = "输入问题，或从下方选择一个示例…";
  notice("");
  field.focus();
};
$("launch").onclick = () => connect(true);
document.querySelectorAll(".sample").forEach(button => {
  button.onclick = () => {
    field.value = button.dataset.text;
    updateCount();
    field.focus();
  };
});

if (location.protocol === "http:" && location.hostname === "127.0.0.1") {
  session = location.hash.slice(1) || sessionStorage.getItem("localSession") || "";
  if (session) {
    sessionStorage.setItem("localSession", session);
    history.replaceState(null, "", "/");
  }
}
if (session) {
  connect(false);
} else {
  controls(false);
  status("未连接启动器");
  notice("请双击同目录的 start.cmd 打开网页。直接打开 HTML 无法操作 Windows 客户端。", true);
}
