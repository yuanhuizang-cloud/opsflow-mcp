const HOST_NAME = "io.github.yuanhuizang_cloud.opsflow_mcp";
const pages = new Map();
let nativePort = null;
let reconnectTimer = null;

function connectNative() {
  if (nativePort) return;
  try {
    const nextPort = chrome.runtime.connectNative(HOST_NAME);
    nativePort = nextPort;
    nextPort.onMessage.addListener((message) => {
      dispatchCommand(message);
    });
    nextPort.onDisconnect.addListener(() => {
      if (nativePort === nextPort) nativePort = null;
      scheduleReconnect();
    });
    notifyPages({ type: "retry_results" });
  } catch (_error) {
    nativePort = null;
    scheduleReconnect();
  }
}

function scheduleReconnect() {
  if (reconnectTimer) return;
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null;
    connectNative();
  }, 3000);
}

function dispatchCommand(message) {
  const candidates = [...pages.entries()].sort((a, b) => b[1].lastSeen - a[1].lastSeen);
  for (const [pageId, page] of candidates) {
    try {
      page.port.postMessage(message);
      return;
    } catch (_error) {
      pages.delete(pageId);
    }
  }
  nativePort?.postMessage({
    id: message.id,
    error: "扩展当前没有已连接的 Opsflow 页面。若页面仍打开，扩展会自动尝试重连；如果刚重载过扩展，请刷新 Opsflow 页面一次。"
  });
}

function notifyPages(message) {
  for (const [pageId, page] of pages) {
    try {
      page.port.postMessage(message);
    } catch (_error) {
      pages.delete(pageId);
    }
  }
}

chrome.runtime.onConnect.addListener((port) => {
  if (port.name !== "opsflow-content") return;
  const pageId = crypto.randomUUID();
  const entry = { port, lastSeen: Date.now() };
  pages.set(pageId, entry);
  port.onMessage.addListener((message) => {
    entry.lastSeen = Date.now();
    if (message.type === "result") {
      if (!nativePort) return;
      try {
        nativePort.postMessage(message.result);
        port.postMessage({ type: "result_ack", id: message.result?.id });
      } catch (_error) {
        nativePort = null;
        scheduleReconnect();
      }
    }
  });
  port.onDisconnect.addListener(() => {
    if (pages.get(pageId)?.port === port) pages.delete(pageId);
  });
  connectNative();
});

chrome.runtime.onInstalled.addListener(connectNative);
chrome.runtime.onStartup.addListener(connectNative);
connectNative();
