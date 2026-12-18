const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const load = (name) => fs.readFileSync(path.join(__dirname, "../extension", name), "utf8");
const origin = "https://opsflow.example.invalid";
const base = {
  origin,
  app_id: "1",
  environment: "test",
  namespace: "demo",
  name: "demo-api",
  service_id: "12",
  baseline: "4",
  operation_id: "change-0001",
};
const url = origin + "/service/config?appId=1&env=test&namespace=demo";

function element(innerText = "", fields = {}) {
  return {
    innerText,
    getClientRects: () => [{}],
    querySelectorAll: () => [],
    querySelector: () => null,
    getAttribute: () => null,
    classList: { contains: () => false },
    ...fields,
  };
}
function fixture(options = {}) {
  let currentDialog,
    selected = "",
    checked = false,
    count = 0,
    now = 0;
  class Input {
    get value() {
      return this.current;
    }
    set value(v) {
      this.current = v;
    }
    dispatchEvent() {}
    getClientRects() {
      return [{}];
    }
  }
  const description = new Input();
  const makeButton = (label, click) => element(label, { click });
  const draftButton = makeButton("新建草稿", () => {
    count++;
    if (!options.lost) selected = description.value + " - v8";
  });
  const editor = element("", {
    querySelector: () => ({ value: base.name, readOnly: true }),
    querySelectorAll: (s) => {
      if (s === "button,[role='button']") return [draftButton];
      if (s.endsWith("description-input input")) return [description];
      if (s.endsWith(".el-select__selected-item")) return [element(selected)];
      return [];
    },
  });
  const fields = ["服务名称", "命名空间"].map((label, i) =>
    element("", {
      querySelector: (s) =>
        s === "label" ? element(label) : { disabled: true, value: [base.name, base.namespace][i] },
    }),
  );
  const publish = element("", {
    matches: (s) => s === ".publish-draft-dialog",
    querySelectorAll: (s) => {
      if (s === ".el-form-item") return fields;
      if (s.endsWith(".el-select__selected-item")) return [element("服务变更草稿 change-0001 - v8")];
      if (s === "button,[role='button']")
        return [
          makeButton("检测冲突", () => {
            checked = true;
          }),
        ];
      if (s.endsWith("is-warning")) return checked ? [] : [element()];
      if (checked && s.endsWith(options.conflict ? "is-danger" : "is-success")) return [element()];
      return [];
    },
  });
  const row = element("", {
    cells: ["12", "demo-api", options.version || "4"].map((s) => element(s)),
    querySelectorAll: () =>
      options.denied
        ? []
        : [
            makeButton("编辑配置", () => {
              currentDialog = editor;
            }),
            makeButton("发布配置", () => {
              currentDialog = publish;
            }),
          ],
  });
  const table = element("", {
    querySelectorAll: (s) =>
      s === "thead th"
        ? ["服务ID", "服务名称", "配置版本"].map((s) => element(s))
        : options.ambiguous
          ? [row, row]
          : [row],
  });
  const location = { origin, href: options.url || url };
  const context = vm.createContext({
    URL,
    location,
    opsflowOrigin: origin,
    HTMLInputElement: Input,
    Event: class {},
    Date: { now: () => now },
    setTimeout(fn, ms) {
      now += ms;
      return setImmediate(fn);
    },
    document: {
      querySelectorAll(s) {
        if (s === "main .el-pagination") return options.multiPage ? [element()] : [];
        return s.startsWith("main") ? [table] : currentDialog ? [currentDialog] : [];
      },
    },
  });
  vm.runInContext(load("draft.js"), context);
  return {
    run: (action, overrides = {}) =>
      context.opsflowDraft.run({ ...base, deadline: now + 30000, action, ...overrides }),
    count: () => count,
    close() {
      currentDialog = null;
    },
  };
}
test("从准确匹配的服务行创建、查询和检测草稿", async () => {
  const f = fixture();
  assert.equal(await f.run("prepare_draft"), "ready 12 4");
  assert.equal(await f.run("create_draft"), "found 8");
  assert.equal(await f.run("draft_status"), "found 8");
  f.close();
  assert.equal(await f.run("draft_conflicts"), "clear 8");
  assert.equal(f.count(), 1);
});
test("按精确名称解析服务 ID 和当前版本，同名或跨页无法确认时停止", async () => {
  const unbound = {service_id: "", baseline: ""};
  assert.equal(await fixture({version: "v5"}).run("prepare_draft", unbound), "ready 12 5");
  for (const opts of [{ambiguous: true}, {multiPage: true}, {version: "未知"}]) {
    const f = fixture(opts);
    await assert.rejects(f.run("prepare_draft", unbound));
    assert.equal(f.count(), 0);
  }
  await assert.rejects(fixture().run("create_draft", unbound));
});
test("基线、服务、范围、时限、平台权限不符都阻止写入", async () => {
  for (const [options, overrides] of [
    [{ version: "5" }, {}],
    [{ ambiguous: true }, {}],
    [{ denied: true }, {}],
    [{}, { service_id: "13" }],
    [{ url: url + "&namespace=another" }, {}],
    [{}, { origin: "https://other.example.invalid" }],
    [{}, { deadline: 0 }],
  ]) {
    const f = fixture(options);
    await assert.rejects(f.run("create_draft", overrides));
    assert.equal(f.count(), 0);
  }
});
test("草稿未回显时报告未知，冲突由本次检查产生", async () => {
  const f = fixture({ lost: true });
  await assert.rejects(f.run("create_draft"), /未收到/);
  assert.equal(f.count(), 1);
  assert.equal(await fixture({ conflict: true }).run("draft_conflicts"), "conflict 8");
});
test("页面 sessionStorage 中的写请求不会在加载后执行", () => {
  let scheduled = false;
  vm.runInNewContext(load("content.js"), {
    location: { origin },
    opsflowOrigin: origin,
    chrome: {
      runtime: {
        connect: () => ({ onMessage: { addListener() {} }, onDisconnect: { addListener() {} } }),
      },
    },
    sessionStorage: { getItem: () => JSON.stringify({ action: "create_draft" }), removeItem() {} },
    setTimeout() {
      scheduled = true;
    },
  });
  assert.equal(scheduled, false);
});
