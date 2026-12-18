(() => {
  if (location.origin !== globalThis.opsflowOrigin) return;
  const ROUTES = {
    pods: "/k8s/pods",
    workloads: "/k8s/workloads",
    services: "/k8s/services",
    configmaps: "/k8s/configmaps",
    service_config: "/service/config",
    logs: "/k8s/logs"
  };
  const MAX_TEXT_CHARS = 30000;
  const pendingResults = new Map();
  let port = null;
  let reconnectTimer = null;
  let reconnectDelay = 500;

  let activeCommands = 0;
  let exclusiveRunning = false;
  const draftActions = new Set(["prepare_draft", "create_draft", "draft_status", "draft_conflicts"]);
  connect();

  const pending = sessionStorage.getItem("opsflow-mcp-navigation");
  if (pending) {
    sessionStorage.removeItem("opsflow-mcp-navigation");
    try {
      const command = JSON.parse(pending);
      if (["query", "read_configmap", "search_logs", "prepare_draft", "observe_rollout"].includes(command?.action)) {
        setTimeout(() => handleCommand(command, true), 1800);
      }
    } catch (_error) {
      // 忽略损坏的单次页面导航状态。
    }
  }

  function connect() {
    if (port) return;
    try {
      const nextPort = chrome.runtime.connect({ name: "opsflow-content" });
      port = nextPort;
      nextPort.onMessage.addListener((message) => {
        if (message?.type === "result_ack") {
          pendingResults.delete(message.id);
          return;
        }
        if (message?.type === "retry_results") {
          for (const result of pendingResults.values()) result.sentPort = null;
          flushResults();
          return;
        }
        handleCommand(message);
      });
      nextPort.onDisconnect.addListener(() => {
        if (port === nextPort) port = null;
        scheduleReconnect();
      });
      flushResults();
    } catch (_error) {
      port = null;
      scheduleReconnect();
    }
  }

  function scheduleReconnect() {
    if (reconnectTimer) return;
    const delayMs = reconnectDelay;
    reconnectDelay = Math.min(reconnectDelay * 2, 10000);
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null;
      connect();
    }, delayMs);
  }

  function handleCommand(command, resumed = false) {
    const exclusive = draftActions.has(command?.action) || command?.action === "observe_rollout";
    if (exclusiveRunning || (exclusive && activeCommands > 0)) {
      queueResult({id:command?.id, error:"当前标签页正在处理其他请求，请稍后查询"});
      return;
    }
    if (exclusive) exclusiveRunning = true;
    activeCommands++;
    runCommand(command, resumed).catch((error) => {
      queueResult({ id: command?.id, error: String(error?.message || error) });
    }).finally(() => {
      activeCommands--;
      if (exclusive) exclusiveRunning = false;
    });
  }

  function queueResult(result) {
    if (!result?.id) return;
    pendingResults.set(result.id, { ...result, sentPort: null });
    flushResults();
  }

  function flushResults() {
    if (!port) return;
    for (const result of pendingResults.values()) {
      if (result.sentPort === port) continue;
      try {
        const { sentPort, ...payload } = result;
        port.postMessage({ type: "result", result: payload });
        result.sentPort = port;
      } catch (_error) {
        result.sentPort = null;
        return;
      }
    }
  }

  async function runCommand(command, resumed) {
    if (!command || !command.id) throw new Error("桥接命令缺少请求编号");
    if (command.action === "observe_rollout") {
      const view = globalThis.opsflowRollout;
      if (!resumed) {
        const target = view.target(command);
        if (globalThis.opsflowDraft.hasDialog()) throw new Error("请先关闭当前弹窗，保留未保存的内容");
        sessionStorage.setItem("opsflow-mcp-navigation", JSON.stringify(command));
        location.assign(target.href);
        return;
      }
      const text = await view.run(command);
      queueResult({id:command.id, url:location.href, text});
      return;
    }
    if (draftActions.has(command.action)) {
      if (command.action === "prepare_draft") {
        if (command.origin !== location.origin || !Number.isSafeInteger(command.deadline) || Date.now() >= command.deadline) throw new Error("草稿请求来源不匹配或已过期");
        const target = targetURL(command);
        if (target.href !== location.href) {
          if (globalThis.opsflowDraft.hasDialog()) throw new Error("请先关闭当前弹窗，再切换到服务列表");
          sessionStorage.setItem("opsflow-mcp-navigation", JSON.stringify(command));
          location.assign(target.href);
          return;
        }
        await waitForPageData();
        if (!command.service_id && !globalThis.opsflowDraft.hasDialog()) {
          const inputs = [...document.querySelectorAll("main input")].filter((input) =>
            input.getClientRects().length && /服务名称|名称搜索|搜索名称/.test(input.placeholder || ""));
          if (inputs.length === 1 && inputs[0].value !== command.name) {
            setInputValue(inputs[0], command.name);
            await delay(500);
            await waitForPageData();
          }
        }
      }
      const text = await globalThis.opsflowDraft.run(command);
      queueResult({id:command.id,url:location.href,text});
      return;
    }
    if (command.action !== "query" && command.action !== "search_logs" && command.action !== "read_configmap") {
      throw new Error("不支持的只读操作");
    }
    if (command.action === "read_configmap" && !validResourceName(command.name)) {
      throw new Error("ConfigMap 名称格式无效");
    }
    const target = targetURL(command);
    if (target.href !== location.href) {
      sessionStorage.setItem("opsflow-mcp-navigation", JSON.stringify(command));
      location.assign(target.href);
      return;
    }

    await waitForPageData();
    if (command.action === "search_logs") await searchLogs(command);
    if (command.name && command.action === "query") {
      await filterByName(command.name);
      await waitForPageData();
    }
    if (command.name && command.resource === "service_config") {
      await openServiceConfig(command.name);
      await waitForPageData();
    }

    if (target.href !== location.href) throw new Error("页面查询范围已发生变化，请重试");
    const text = collectPageText(command.max_rows || 30);
    queueResult({ id: command.id, url: location.href, text });
  }

  function targetURL(command) {
    const url = new URL(location.href);
    const resource = command.action === "search_logs" ? "logs" : command.resource;
    const route = ROUTES[resource];
    if (!route) throw new Error("不支持的资源类型");
    const targetPath = command.action === "read_configmap"
      ? `${ROUTES.configmaps}/${encodeURIComponent(command.name)}`
      : route;
    if (url.pathname !== targetPath) {
      url.search = "";
      url.pathname = targetPath;
    }
    url.searchParams.set("appId", safeAppId(command.app_id));
    url.searchParams.set("env", safeEnvironment(command.environment));
    url.searchParams.set("namespace", safeNamespace(command.namespace));
    if (resource === "workloads") url.searchParams.set("tab", "deployments");
    return url;
  }

  function safeAppId(value) {
    const normalized = String(value || "");
    if (!/^\d{1,12}$/.test(normalized)) throw new Error("app_id 格式无效");
    return normalized;
  }

  function safeEnvironment(value) {
    const normalized = String(value || "");
    if (!/^[a-zA-Z0-9_-]{1,40}$/.test(normalized)) throw new Error("environment 格式无效");
    return normalized;
  }

  function safeNamespace(value) {
    const normalized = String(value || "");
    if (!/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(normalized)) {
      throw new Error("namespace 格式无效");
    }
    return normalized;
  }

  function validResourceName(value) {
    return typeof value === "string" && /^[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?$/.test(value);
  }

  async function waitForPageData() {
    const started = Date.now();
    let previousText = "";
    let stableSince = Date.now();
    while (Date.now() - started < 10000) {
      const main = document.querySelector("main");
      const text = main?.innerText || "";
      const loading = /加载中|正在加载|loading\.\.\./i.test(text);
      const empty = /No Data|暂无数据|没有数据|无数据/i.test(text);
      const hasRows = Boolean(main?.querySelector("tr, [role='row']"));
      if (text !== previousText) {
        previousText = text;
        stableSince = Date.now();
      }
      if (!loading && (empty || hasRows || (text.trim() && Date.now() - stableSince >= 750))) break;
      await delay(250);
    }
    const finalText = document.querySelector("main")?.innerText || "";
    if (/加载中|正在加载|loading\.\.\./i.test(finalText)) {
      throw new Error("Opsflow 页面在 10 秒内仍未加载完成");
    }
    await delay(300);
  }

  async function filterByName(name) {
    const candidates = [...document.querySelectorAll("main input[type='text'], main input:not([type])")];
    const input = candidates.find((item) => /名称|搜索/.test(item.placeholder || ""));
    if (!input) throw new Error("当前 Opsflow 页面没有可用的名称筛选框");
    setInputValue(input, name);
    await delay(500);
  }

  async function openServiceConfig(name) {
    const main = document.querySelector("main");
    const row = [...(main?.querySelectorAll("tr, [role='row']") || [])]
      .find((item) => item.innerText.split(/\s+/).includes(name));
    if (!row) throw new Error(`未找到服务配置 ${name}`);
    const action = [...row.querySelectorAll("button, a, [role='button']")]
      .find((item) => /查看配置|配置详情|详情/.test(item.innerText.trim() || item.getAttribute("aria-label") || item.getAttribute("title") || ""));
    if (!action) throw new Error(`服务配置 ${name} 的列表行中没有可识别的详情入口`);
    action.click();
    await delay(500);
  }

  async function searchLogs(command) {
    const query = document.querySelector("main input[placeholder*='查询语句']");
    if (!query) throw new Error("日志查询框未找到，请检查页面版本");
    setInputValue(query, command.query || "");

    const rangeLabels = { "15m": "最近15分钟", "1h": "最近1小时", today: "今天" };
    const rangeText = rangeLabels[command.time_range || "15m"];
    const label = [...document.querySelectorAll("label")].find((item) => item.innerText.trim() === rangeText);
    if (!label) throw new Error("未找到所选时间范围");
    label.click();

    const rowCount = Math.min(Math.max(Number(command.max_rows) || 50, 1), 100);
    const numberInput = document.querySelector("main input[type='number']");
    if (numberInput) setInputValue(numberInput, String(rowCount));

    await delay(100);
    const searchButton = [...document.querySelectorAll("main button")].find((item) => item.innerText.trim() === "检索");
    if (!searchButton || searchButton.disabled) throw new Error("当前 Opsflow 页面没有可用的日志检索按钮");
    const rangeControl = label.control || label.querySelector("input");
    if (query.value !== (command.query || "") || !rangeControl?.checked) {
      throw new Error("页面未确认检索条件或时间范围，请检查日志页面");
    }
    const snapshot = () => [...document.querySelectorAll("main tbody, main [role='rowgroup'], main pre, main .el-empty, main .ant-empty")]
      .map(node => node.innerText).join("\n");
    const isBusy = () => searchButton.disabled || !!document.querySelector("main [aria-busy='true'], main .ant-spin-spinning, main .el-loading-mask")
      || /加载中|正在加载|检索中/.test(document.querySelector("main")?.innerText || "");
    const before = snapshot();
    searchButton.click();
    const deadline = Date.now() + 10000;
    let sawBusy = false;
    while (Date.now() < deadline) {
      const busy = isBusy();
      if (!busy && (sawBusy || snapshot() !== before)) {
        await waitForPageData();
        return;
      }
      sawBusy ||= busy;
      await delay(100);
    }
    throw new Error("未能确认本次日志检索已完成，请在 OpsFlow 页面核对或重试");
  }

  function setInputValue(input, value) {
    const prototype = input instanceof HTMLTextAreaElement
      ? HTMLTextAreaElement.prototype
      : HTMLInputElement.prototype;
    const setter = Object.getOwnPropertyDescriptor(prototype, "value")?.set;
    setter?.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function collectPageText(maxRows) {
    const main = document.querySelector("main");
    if (!main) throw new Error("当前页面缺少数据区域，请确认登录状态");
    const rows = [...main.querySelectorAll("tr, [role='row']")]
      .map((row) => row.innerText.trim())
      .filter(Boolean);
    let text = main.innerText.trim();
    if (rows.length > 0) {
      const limitedRows = rows.slice(0, Math.min(Math.max(maxRows, 1), 100));
      text = limitedRows.join("\n");
    }
    if (text.length > MAX_TEXT_CHARS) text = `${text.slice(0, MAX_TEXT_CHARS)}\n[结果已截断]`;
    return text || "页面尚无可见数据。";
  }

  function delay(milliseconds) {
    return new Promise((resolve) => setTimeout(resolve, milliseconds));
  }
})();
