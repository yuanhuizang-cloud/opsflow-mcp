// 操作仅限页面提供的服务草稿控件。返回给 MCP 的只有状态和数字版本。
globalThis.opsflowDraft = (() => {
  const visible = (element) => element.getClientRects().length > 0;
  const all = (root, selector) => [...root.querySelectorAll(selector)].filter(visible);
  const text = (element) => element.innerText.trim();
  const dialogs = () => all(document, "[role='dialog'],dialog[open]");
  function one(elements, message) {
    if (elements.length !== 1) throw new Error(message);
    return elements[0];
  }
  function button(root, label) {
    const element = one(
      all(root, "button,[role='button']").filter((item) => text(item) === label),
      "找不到唯一的操作按钮：" + label,
    );
    if (
      element.disabled ||
      element.getAttribute("aria-disabled") === "true" ||
      element.classList.contains("is-disabled")
    ) {
      throw new Error("平台未启用此操作：" + label);
    }
    return element;
  }
  function checkScope(c) {
    const page = new URL(location.href);
    if (Date.now() >= c.deadline || !Number.isSafeInteger(c.deadline)) throw new Error("请求已过期");
    if (
      c.origin !== globalThis.opsflowOrigin ||
      page.origin !== c.origin ||
      page.pathname !== "/service/config"
    ) {
      throw new Error("请打开授权站点的服务配置列表");
    }
    for (const [key, value] of [
      ["appId", c.app_id],
      ["env", c.environment],
      ["namespace", c.namespace],
    ]) {
      const values = page.searchParams.getAll(key);
      if (values.length !== 1 || values[0] !== value) throw new Error("当前页面范围与请求不一致");
    }
  }
  async function wait(c, predicate, message) {
    const until = Math.min(c.deadline, Date.now() + 8500);
    do {
      checkScope(c);
      const result = predicate();
      if (result) return result;
      await new Promise((resolve) => setTimeout(resolve, 100));
    } while (Date.now() < until);
    throw new Error(message);
  }
  function findRow(c) {
    if (c.match_name || !c.service_id) {
      for (const pager of all(document, "main .el-pagination")) {
        const ends = [pager.querySelector(".btn-prev"), pager.querySelector(".btn-next")];
        if (!ends.every((b) => b && (b.disabled || b.getAttribute("aria-disabled") === "true")))
          throw new Error("服务列表有多页，请按服务全名筛选，直到能确认唯一匹配");
      }
    }
    const matches = [];
    for (const table of all(document, "main .el-table,main table:not(.el-table table)")) {
      const headers = [...table.querySelectorAll("thead th")];
      const indices = ["服务ID", "服务名称", "配置版本"].map((label) => {
        const hits = headers
          .map((h, i) => (text(h).replace(/\s/g, "") === label ? i : -1))
          .filter((i) => i >= 0);
        return hits.length === 1 ? hits[0] : -1;
      });
      if (indices.includes(-1)) continue;
      for (const row of all(table, "tbody tr")) {
        const values = indices.map((i) => row.cells[i]?.innerText?.trim());
        if (values[1] === c.name && (c.match_name || !c.service_id || values[0] === c.service_id))
          matches.push({ row, id: values[0], version: values[2]?.replace(/^v/, "") });
      }
    }
    const match = one(matches, "当前列表没有唯一匹配服务 ID 和名称的可见行，请检查范围、筛选和分页");
    if (!/^[1-9][0-9]{0,17}$/.test(match.id) || !/^(0|[1-9][0-9]{0,8})$/.test(match.version))
      throw new Error("服务 ID 或配置版本无法识别");
    if (c.service_id && match.id !== c.service_id) throw new Error("服务 ID 已变化");
    if (c.baseline && match.version !== c.baseline)
      throw new Error("服务配置版本与预期基线不一致");
    return match;
  }
  function editor(c) {
    const ds = dialogs();
    if (ds.length !== 1) return null;
    const name = ds[0].querySelector(".basic-info-section-service-name input");
    return name?.readOnly && name.value === c.name ? ds[0] : null;
  }
  function publishDialog(c) {
    const ds = dialogs();
    if (ds.length !== 1 || !ds[0].matches(".publish-draft-dialog")) return null;
    const field = (label) => {
      const forms = all(ds[0], ".el-form-item").filter(
        (item) => item.querySelector("label")?.innerText.trim() === label,
      );
      if (forms.length !== 1) return null;
      const input = forms[0].querySelector("input");
      return input?.disabled ? input.value : null;
    };
    return field("服务名称") === c.name && field("命名空间") === c.namespace ? ds[0] : null;
  }
  function marker(c) {
    return "服务变更草稿 " + c.operation_id;
  }
  function selected(root, selector, c) {
    const prefix = marker(c) + " - v";
    const labels = all(root, selector + " .el-select__selected-item").map(text);
    const versions = labels
      .filter((s) => s.startsWith(prefix))
      .map((s) => s.slice(prefix.length))
      .filter((v) => /^(0|[1-9][0-9]{0,8})$/.test(v));
    return versions.length === 1 ? versions[0] : null;
  }
  async function selectDraft(c, dialog, publish) {
    const selector = publish ? ".publish-draft-select" : ".draft-selector-select";
    const version = selected(dialog, selector, c);
    if (version !== null) return version;
    const picker = one(all(dialog, selector), "页面缺少草稿选择器");
    picker.click();
    const list = publish ? ".publish-draft-select-dropdown" : ".draft-select-dropdown";
    const title = publish ? ".publish-draft-option__title" : ".draft-list-panel-title";
    const choices = await wait(
      c,
      () => {
        const options = all(document, list + " [role='option']").filter(
          (o) => o.querySelector(title)?.innerText.trim() === marker(c),
        );
        return options.length && options;
      },
      "未找到此编号的草稿，请在平台按操作编号核对，避免重复新建",
    );
    one(choices, "存在相同操作编号的多个草稿").click();
    return wait(c, () => selected(dialog, selector, c), "无法核对选中的草稿版本");
  }
  async function run(c) {
    checkScope(c);
    if (!/^[a-z0-9][a-z0-9-]{7,47}$/.test(c.operation_id)) throw new Error("操作编号无效");
    if (c.action !== "prepare_draft" && !c.service_id) throw new Error("缺少已核对的服务 ID");
    const {row, id, version: currentVersion} = findRow(c);
    if (c.action === "prepare_draft") return "ready " + id + " " + currentVersion;
    if (c.action === "draft_conflicts") {
      if (dialogs().length) throw new Error("请先关闭已有编辑弹窗，再检测冲突");
      button(row, "发布配置").click();
      const dialog = await wait(c, () => publishDialog(c), "无法核对发布面板上的服务名称和命名空间");
      const v = await selectDraft(c, dialog, true);
      const current = () =>
        publishDialog(c) === dialog && selected(dialog, ".publish-draft-select", c) === v;
      if (!current() || !all(dialog, ".publish-draft-conflict-state.is-warning").length)
        throw new Error("无法确认新的冲突检测起点");
      button(dialog, "检测冲突").click();
      const state = await wait(
        c,
        () => {
          if (!current()) throw new Error("检测期间所选草稿已变更");
          if (all(dialog, ".publish-draft-conflict-state.is-danger").length) return "conflict";
          if (all(dialog, ".publish-draft-conflict-state.is-success").length) return "clear";
        },
        "平台未返回本次冲突检测结果",
      );
      return state + " " + v;
    }
    if (c.action !== "create_draft" && c.action !== "draft_status") throw new Error("未知草稿操作");
    if (c.action === "create_draft" && (!/^\d+$/.test(c.baseline) || dialogs().length))
      throw new Error("创建草稿需要明确基线，并从无弹窗的服务列表开始");
    const openedHere = !dialogs().length;
    if (openedHere) button(row, "编辑配置").click();
    const dialog = await wait(c, () => editor(c), "无法核对编辑器中的服务名称");
    if (c.action === "draft_status") {
      if (!openedHere && selected(dialog, ".draft-selector-select", c) === null)
        throw new Error("请先关闭已有草稿编辑窗口，以保留未保存内容");
      return "found " + (await selectDraft(c, dialog, false));
    }
    const desc = one(all(dialog, ".basic-info-section-description-input input"), "未找到配置描述");
    const value = marker(c);
    if (desc.disabled || desc.readOnly) throw new Error("平台未开放草稿描述编辑");
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(desc, value);
    desc.dispatchEvent(new Event("input", { bubbles: true }));
    await Promise.resolve();
    checkScope(c);
    if (editor(c) !== dialog || desc.value !== value || findRow(c).row !== row)
      throw new Error("编辑目标或版本发生变化");
    button(dialog, "新建草稿").click();
    const version = await wait(
      c,
      () => editor(c) === dialog && selected(dialog, ".draft-selector-select", c),
      "未收到带操作编号的新草稿版本，请查询原操作编号",
    );
    return "found " + version;
  }
  return { run, findRow, hasDialog: () => dialogs().length > 0 };
})();
