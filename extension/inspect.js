// 仅读取页面已打开的 Kubernetes 对象。完整 YAML、凭据和环境变量值留在浏览器中。
globalThis.opsflowInspect = (() => {
  const validName = value => typeof value === "string" && /^[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?$/.test(value);
  const validKey = value => typeof value === "string" && /^[a-zA-Z0-9._-]{1,253}$/.test(value);
  const visible = el => el.getClientRects().length > 0;
  const shown = (root, selector) => [...root.querySelectorAll(selector)].filter(visible);
  const unique = items => items.length === 1 ? items[0] : null;
  const button = (root, label) => unique(shown(root, "button,[role=menuitem]").filter(el =>
    el.innerText.trim() === label && !el.disabled && el.getAttribute("aria-disabled") !== "true"));
  const dialogs = () => shown(document, "[role=dialog],dialog[open]");
  // Chrome 在后台可能暂停退出动画。只允许本次已经关闭、标题仍匹配的只读窗口完成导航。
  const closing = new WeakMap();
  globalThis.addEventListener?.("visibilitychange", () => {
    for (const dialog of dialogs()) closing.delete(dialog);
  });
  const titleOf = dialog => dialog.querySelector(".el-dialog__header")?.innerText?.trim() ||
    dialog.querySelector(".el-dialog__title")?.textContent.trim();
  function hasBlockingDialog() {
    return dialogs().some(dialog => {
      const title = closing.get(dialog);
      return !document.hidden || !title || title !== titleOf(dialog);
    });
  }
  async function closeReadDialog(dialog) {
    if (!visible(dialog)) return;
    const close = button(dialog, "关闭") || button(dialog, "取消") ||
      unique(shown(dialog, "button.el-dialog__headerbtn"));
    if (!close) throw new Error("未找到只读窗口的关闭按钮");
    const title = titleOf(dialog);
    close.click();
    await wait(() => !visible(dialog) || document.hidden, "只读窗口尚未关闭，请稍后重试");
    if (document.hidden && title) closing.set(dialog, title);
  }
  function platformError() {
    const notices = shown(document, ".el-message--error,.el-notification,.el-message-box__message");
    const notFound = notices.some(el => /\bNot Found\b|\b404\b|资源不存在/i.test(el.innerText));
    if (notFound) throw new Error("OpsFlow 返回 Not Found，请核对资源名称和命名空间");
    if (notices.some(el => /获取.*失败|加载.*失败|无权|Forbidden/i.test(el.innerText)))
      throw new Error("OpsFlow 未能加载详情，请核对访问权限和资源范围");
  }
  async function wait(check, message, timeout = 5500) {
    const end = Date.now() + timeout;
    do {
      const value = check();
      if (value) return value;
      await new Promise(resolve => setTimeout(resolve, 100));
    } while (Date.now() < end);
    throw new Error(message);
  }
  function target(c) {
    if (!validName(c.name) || !/^\d{1,12}$/.test(c.app_id) || !/^[\w-]{1,40}$/.test(c.environment) ||
        !validName(c.namespace) || !["pods","configmaps","service_config"].includes(c.resource)) throw new Error("核验目标无效");
    const path = c.resource === "pods" ? "/deploy/pod-detail" :
      c.resource === "configmaps" ? "/k8s/configmaps/" + c.name : "/service/config";
    const url = new URL(path, globalThis.opsflowOrigin);
    for (const [key, value] of Object.entries({appId:c.app_id, env:c.environment, namespace:c.namespace})) url.searchParams.set(key,value);
    if (c.resource === "pods") {
      url.searchParams.set("from","pod-management");
      url.searchParams.set("pod_name",c.name);
    }
    return url;
  }
  function checkScope(c) {
    const want = target(c), actual = new URL(location.href);
    if (want.origin !== actual.origin || want.pathname !== actual.pathname || actual.searchParams.size !== want.searchParams.size ||
        [...want.searchParams].some(([k,v]) => actual.searchParams.get(k) !== v)) throw new Error("详情页的对象或范围已改变");
  }
  function parse(text) {
    if (typeof text !== "string" || !text.trim() || text.length > 2e6) throw new Error("YAML 为空或超过读取上限");
    try { return jsyaml.load(text,{schema:jsyaml.JSON_SCHEMA}); }
    catch { throw new Error("无法解析完整的单份 YAML"); }
  }
  function podData(doc, c) {
    const cs = doc.spec?.containers || [];
    const container = c.container ? unique(cs.filter(x => x.name === c.container)) : unique(cs);
    if (!container || !validName(container.name)) throw new Error("容器不存在或有多个容器，请指定 container");
    const status = unique((doc.status?.containerStatuses ?? doc.status?.container_statuses ?? []).filter(x => x.name === container.name));
    const refs = [];
    let incomplete = false;
    for (const mount of container.volumeMounts ?? container.volume_mounts ?? []) {
      const volume = (doc.spec.volumes || []).find(x => x.name === mount.name);
      if (!volume) {
        incomplete = true;
        continue;
      }
      const direct = volume.configMap ?? volume.config_map;
      const sources = direct ? [direct] : (volume?.projected?.sources || []).map(s => s.configMap ?? s.config_map).filter(Boolean);
      const subPath = mount.subPath ?? mount.sub_path;
      for (const cm of sources) {
        if (!validName(cm.name) || mount.subPathExpr || mount.sub_path_expr) {
          incomplete = true;
          continue;
        }
        const keys = (cm.items || []).filter(x => !subPath || x.path === subPath || x.path?.startsWith(subPath + "/")).map(x=>x.key).filter(validKey);
        if (!cm.items?.length && subPath && validKey(subPath)) keys.push(subPath);
        if ((subPath && !keys.length) || (cm.items?.length && !keys.length)) continue;
        refs.push({name:cm.name,keys});
      }
    }
    const id = status?.imageID ?? status?.image_id;
    const imageName = value => typeof value === "string" && /^[\w.:/@-]{1,512}$/.test(value) ? value : "";
    return {container:container.name, image:imageName(container.image), image_id:imageName(id), refs, incomplete};
  }
  function project(doc,c) {
    const pod = c.resource === "pods";
    if (doc?.kind !== (pod ? "Pod" : "ConfigMap") || (doc.apiVersion ?? doc.api_version) !== "v1" ||
        doc.metadata?.name !== c.name || doc.metadata.namespace !== c.namespace) throw new Error("YAML 中的资源身份与请求不一致");
    if (pod) return podData(doc,c);
    if (c.action !== "read_configmap") throw new Error("不支持的配置读取操作");
    const lines = [];
    for (const [key, value] of Object.entries(doc.data || {})) {
      if (typeof value !== "string" || !validKey(key)) continue;
      for (const line of [key + "=" + value, ...value.split("\n")]) {
        if (/^\s*(?:[A-Za-z][\w.-]{0,78}[_.-])?(?:timeout(?:_ms|_seconds)?|(?:max_)?retries|replicas|port|enabled|interval(?:_ms)?|ttl)\s*[:=]\s*(?:true|false|\d{1,9}(?:ms|s|m|h|Ki|Mi|Gi|%)?)\s*$/i.test(line) && !line.includes("\n"))
          lines.push(line.trim());
        if (lines.length >= 40) return lines.join("\n");
      }
    }
    return lines.join("\n");
  }
  async function readYaml(c) {
    const checked = fn => () => { platformError(); return fn(); };
    const side = await wait(checked(() => unique(shown(document, ".resource-sidebar"))), "资源详情未加载");
    let view = button(side,"查看 YAML");
    if (!view) {
      const menu = await wait(checked(()=>button(side,"更多操作")), "没有查看 YAML 的操作入口");
      menu.click();
      view = await wait(checked(()=>button(document,"查看 YAML")), "当前账号无法查看 YAML");
    }
    view.click();
    const dialog = await wait(checked(()=>unique(dialogs().filter(d=>d.querySelector(".el-dialog__title")?.textContent.trim() === "查看 YAML - " + c.name))), "无法确认只读 YAML 对话框");
    try {
      const raw = await wait(checked(()=>dialog.querySelector("textarea.monaco-editor-fallback")?.value), "未读到完整 YAML");
      checkScope(c);
      return project(parse(raw),c);
    } finally { await closeReadDialog(dialog); }
  }
  async function readService(c) {
    const namespaceMatches = () => {
      const item = unique(shown(document, "main .search-item").filter(el =>
        el.querySelector("label")?.textContent.trim() === "命名空间"));
      return item && shown(item, ".el-select__selected-item").some(el => el.innerText.trim() === c.namespace);
    };
    const input = await wait(() => namespaceMatches() && unique(shown(document, "main .search-item input").filter(el =>
      el.placeholder === "input search text" || /服务名称|名称搜索|搜索名称/.test(el.placeholder))),
      "服务配置列表未加载或所选命名空间与请求不符");
    if (input.value !== c.name) {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(input,c.name);
      input.dispatchEvent(new Event("input",{bubbles:true}));
    }
    const find = () => {
      if (!namespaceMatches() || input.value !== c.name) return null;
      try { return globalThis.opsflowDraft.findRow(c); } catch { return null; }
    };
    const match = await wait(find,"服务列表未找到唯一的同名服务，请核对名称、范围和分页");
    const view = button(match.row,"查看配置");
    if (!view) throw new Error("该服务行没有可用的查看配置按钮");
    view.click();
    const dialog = await wait(()=>unique(dialogs().filter(d=>(d.matches(".edit-service-dialog") || d.querySelector(".edit-service-dialog")) &&
      /查看服务配置/.test(d.querySelector(".el-dialog__header")?.innerText || "") &&
      d.querySelector(".basic-info-section-service-name input")?.value === c.name)), "未能确认该服务的只读配置详情", 15000);
    try {
      checkScope(c);
      const latest = find();
      if (latest?.id !== match.id || latest?.version !== match.version) throw new Error("查看期间服务配置版本已变化");
      return {service:c.name,id:match.id,version:match.version,
        summary:dialog.innerText.split("\n").filter(line=>/^\s*(?:timeout(?:_ms|_seconds)?|(?:max_)?retries|replicas|port|enabled|interval(?:_ms)?|ttl)\s*[:=]\s*(?:true|false|\d{1,9}(?:ms|s|m|h|Ki|Mi|Gi|%)?)\s*$/i.test(line)).slice(0,40).join("\n")};
    } finally { await closeReadDialog(dialog); }
  }
  async function run(c) {
    checkScope(c);
    if (dialogs().length) throw new Error("请先关闭已有弹窗");
    try {
      return await (c.resource === "service_config" ? readService(c) : readYaml(c));
    } catch (err) {
      throw new Error(c.resource + "/" + c.name + "（" + c.environment + "/" + c.namespace + "）：" + err.message);
    }
  }
  return {target,run,project,hasBlockingDialog};
})();
