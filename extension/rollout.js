// 只读取各页面中明确列出的字段。各类任务与普通上线历史使用独立的记录。
globalThis.opsflowRollout = (() => {
  const views = {
    release_history: {
      path: "/service/online-history",
      columns: ["服务", "命名空间", "时间", "版本", "配置版本"],
    },
    deployment_task: {
      path: "/system-task/deploy",
      columns: ["任务ID", "应用ID", "环境", "目标命名空间", "状态", "结果状态", "更新时间"],
    },
    rollout_pods: {
      path: "/k8s/pods",
      columns: ["名称", "命名空间", "状态", "就绪", "重启次数", "创建时间"],
    },
  };
  const visible = (el) => el.getClientRects().length > 0;
  function scope(c) {
    const page = new URL(location.href);
    if (
      !Object.hasOwn(views, c.resource) ||
      c.origin !== globalThis.opsflowOrigin ||
      page.origin !== c.origin ||
      !Number.isSafeInteger(c.deadline) ||
      Date.now() >= c.deadline
    )
      throw new Error("查询已过期或来源不匹配");
    return page;
  }
  function target(c) {
    scope(c);
    const url = new URL(views[c.resource].path, c.origin);
    for (const [k, v] of [
      ["appId", c.app_id],
      ["env", c.environment],
      ["namespace", c.namespace],
    ])
      url.searchParams.set(k, v);
    if (c.resource === "rollout_pods") url.searchParams.set("service", c.name);
    return url;
  }
  function checkPage(c) {
    const url = scope(c);
    if (url.pathname !== views[c.resource].path) throw new Error("页面已离开查询范围");
    for (const [key, v] of [
      ["appId", c.app_id],
      ["env", c.environment],
      ["namespace", c.namespace],
    ]) {
      const values = url.searchParams.getAll(key);
      if (values.length !== 1 || values[0] !== v) throw new Error("页面范围与请求不一致");
    }
  }
  function timestamp(s) {
    const m = /^(\d{4})[-/](\d{1,2})[-/](\d{1,2})\s+(\d{1,2}):(\d{2}):(\d{2})$/.exec(s);
    if (!m) return null;
    const [, y, mo, d, h, mi, se] = m.map(Number);
    const t = new Date(Date.UTC(y, mo - 1, d, h, mi, se));
    if (
      t.getUTCFullYear() !== y ||
      t.getUTCMonth() + 1 !== mo ||
      t.getUTCDate() !== d ||
      h > 23 ||
      mi > 59 ||
      se > 59
    )
      return null;
    return t.toISOString().slice(0, 19).replace("T", " ");
  }
  function project(c, row) {
    if (c.resource === "release_history") {
      if (row["服务"] !== c.name || row["命名空间"] !== c.namespace) return null;
      return {
        service: c.name,
        released_at: row["时间"],
        image_version: row["版本"],
        config_version: row["配置版本"],
      };
    }
    if (c.resource === "deployment_task") {
      const env = { "test (1)": "test", "prod (2)": "prod" }[row["环境"]] || row["环境"];
      if (
        row["任务ID"] !== c.name ||
        row["目标命名空间"] !== c.namespace ||
        row["应用ID"] !== c.app_id ||
        env !== c.environment
      )
        return null;
      return {
        task_id: c.name,
        status: row["状态"],
        result_status: row["结果状态"],
        updated_at: row["更新时间"],
      };
    }
    const name = row["名称"];
    if (row["命名空间"] !== c.namespace || !name.startsWith(c.name + "-")) return null;
    // Deployment 两段后缀；StatefulSet 使用序号。同前缀的其他工作负载不能算入。
    if (!/^(?:[0-9]+|[a-z0-9]{8,10}-[a-z0-9]{5})$/.test(name.slice(c.name.length + 1))) return null;
    const created = timestamp(row["创建时间"]);
    const relative = !created
      ? "unknown"
      : created === c.released_at
        ? "same_second"
        : created > c.released_at
          ? "after"
          : "before";
    return {
      name,
      created_at: row["创建时间"],
      relative_to_release: relative,
      status: row["状态"],
      ready: row["就绪"],
      restarts: row["重启次数"],
    };
  }
  function readTable(c) {
    const main = document.querySelector("main");
    if (!main || [...main.querySelectorAll(".el-loading-mask,[aria-busy=true]")].some(visible))
      return null;
    if (
      c.resource === "rollout_pods" &&
      main.querySelector("input[placeholder='按名称搜索']")?.value !== c.name
    )
      return null;
    const keys = views[c.resource].columns;
    const candidates = [];
    for (const table of [...main.querySelectorAll(".el-table,table:not(.el-table table)")].filter(
      visible,
    )) {
      const headers = [...table.querySelectorAll("thead th")].map((h) => h.innerText.trim());
      const cols = keys.map((k) => headers.indexOf(k));
      if (cols.some((i, j) => i < 0 || headers.lastIndexOf(keys[j]) !== i)) continue;
      const records = [];
      for (const tr of [...table.querySelectorAll("tbody tr")].filter(visible)) {
        const cells = cols.map((i) => tr.cells[i]?.innerText?.trim());
        if (cells.some((v) => v === undefined)) throw new Error("页面数据列与表头不一致");
        records.push(Object.fromEntries(keys.map((k, j) => [k, cells[j]])));
      }
      if (
        !records.length &&
        ![...table.querySelectorAll(".el-table__empty-text,.el-empty")].some(visible)
      )
        continue;
      candidates.push(records);
    }
    if (candidates.length > 1) throw new Error("页面存在多个可匹配的表格");
    if (candidates.length !== 1) return null;
    const pager = [...main.querySelectorAll(".el-pagination")].filter(visible);
    if (pager.length > 1) throw new Error("无法唯一识别分页控件");
    const page = Number(
      pager[0]?.querySelector(".el-pager .is-active,[aria-current=page]")?.innerText.trim(),
    );
    const next = pager[0]?.querySelector("button.btn-next,button[aria-label='Go to next page']");
    const hasNext = !!next && !next.disabled && next.getAttribute("aria-disabled") !== "true";
    return {
      records: candidates[0],
      page: page || null,
      next: hasNext ? next : null,
      knownEnd: !!next && !hasNext,
    };
  }
  async function stablePage(c, previous) {
    const end = Math.min(c.deadline - 300, Date.now() + 6500);
    let signature,
      since = 0;
    while (Date.now() < end) {
      checkPage(c);
      const state = readTable(c);
      if (
        state &&
        (!previous ||
          (state.page === previous.page + 1 && JSON.stringify(state.records) !== previous.signature))
      ) {
        const key = JSON.stringify([state.page, state.records]);
        if (key === signature && Date.now() - since >= 450) return state;
        if (key !== signature) {
          signature = key;
          since = Date.now();
        }
      } else {
        signature = null;
      }
      await new Promise((resolve) => setTimeout(resolve, 120));
    }
    throw new Error("未能确认表格加载完成或翻页结果已更新");
  }
  async function run(c) {
    let state = await stablePage(c, null);
    const result = { rows: [], pages_read: 0, coverage: "partial" };
    if (c.resource === "rollout_pods") result.released_at = c.released_at;
    const startsAtFirst = state.page === 1;
    for (;;) {
      result.pages_read++;
      for (const row of state.records) {
        const projected = project(c, row);
        if (projected) result.rows.push(projected);
      }
      if (c.resource === "deployment_task" && result.rows.length) break;
      if (!state.next) {
        if (startsAtFirst && state.knownEnd) result.coverage = "all_listed_pages";
        break;
      }
      if (!state.page || result.pages_read >= 8 || Date.now() + 7000 >= c.deadline) break;
      const previous = { page: state.page, signature: JSON.stringify(state.records) };
      checkPage(c);
      state.next.click();
      state = await stablePage(c, previous);
    }
    if (c.resource === "deployment_task" && result.rows.length > 1)
      throw new Error("任务 ID 匹配多个记录");
    checkPage(c);
    return JSON.stringify(result);
  }
  return { target, run };
})();
