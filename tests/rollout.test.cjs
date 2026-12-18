const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");
const test = require("node:test");
const source = fs.readFileSync(path.join(__dirname, "../extension/rollout.js"), "utf8");
const history = ["服务", "命名空间", "时间", "版本", "配置版本", "配置备注"];
const pods = ["名称", "命名空间", "状态", "就绪", "重启次数", "创建时间"];
const tasks = ["任务ID", "应用ID", "环境", "目标命名空间", "状态", "结果状态", "更新时间"];
const origin = "https://opsflow.example.invalid";
function fixture(resource, headers, pages, options = {}) {
  let index = 0,
    now = 0;
  class Clock extends Date {
    static now() {
      return now;
    }
  }
  const visible = { getClientRects: () => [{}] };
  const next = {
    get disabled() {
      return index + 1 >= pages.length;
    },
    getAttribute: () => null,
    click() {
      index++;
    },
  };
  const pager = {
    ...visible,
    querySelector: (s) => (s.startsWith(".el-pager") ? { innerText: String(index + 1) } : next),
  };
  const table = {
    ...visible,
    querySelectorAll: (s) => {
      if (s === "thead th") return headers.map((innerText) => ({ innerText }));
      if (s === "tbody tr")
        return pages[options.stale ? 0 : index].map((values) => ({
          ...visible,
          cells: values.map((innerText) => ({ innerText })),
        }));
      return [visible];
    },
  };
  const main = {
    querySelector: () => ({ value: options.search || "demo-api" }),
    querySelectorAll: (s) =>
      s.startsWith(".el-loading") ? [] : s === ".el-pagination" ? [pager] : [table],
  };
  const location = { href: origin + "/" };
  const c = {
    app_id: "1",
    environment: "test",
    namespace: "demo",
    origin,
    resource,
    deadline: 29000,
    name: resource === "deployment_task" ? "deploy-17" : "demo-api",
    released_at: "2026-01-15 09:30:00",
  };
  const ctx = vm.createContext({
    location,
    URL,
    Date: Clock,
    document: { querySelector: () => main },
    opsflowOrigin: origin,
    setTimeout(fn, ms) {
      now += ms;
      return setImmediate(fn);
    },
  });
  vm.runInContext(source, ctx);
  const target = ctx.opsflowRollout.target(c);
  location.href = target.href + (options.query || "");
  return { run: async () => JSON.parse(await ctx.opsflowRollout.run(c)), target };
}
test("跨页查询历史，只输出同服务、同命名空间的版本字段", async () => {
  const row = ["demo-api", "demo", "2026-01-15 09:30:00", "v1", "5", "PRIVATE"];
  const f = fixture("release_history", history, [
    [["demo-api-v2", ...row.slice(1)]],
    [row, [row[0], "other", ...row.slice(2)]],
  ]);
  const result = await f.run();
  assert.equal(result.pages_read, 2);
  assert.equal(result.rows.length, 1);
  assert.equal(result.rows[0].config_version, "5");
  assert.equal(result.coverage, "all_listed_pages");
  assert.ok(!JSON.stringify(result).includes("PRIVATE"));
});
test("任务 ID、范围都匹配才返回状态", async () => {
  const row = ["deploy-17", "1", "test (1)", "demo", "完成 (100)", "success", "2026-01-15 09:30:00"];
  const result = await fixture("deployment_task", tasks, [
    [
      ["deploy-170", ...row.slice(1)],
      row.map((v, i) => (i === 1 ? "2" : v)),
      row.map((v, i) => (i === 2 ? "prod (2)" : v)),
      row.map((v, i) => (i === 3 ? "other" : v)),
      row,
    ],
  ]).run();
  assert.equal(result.rows.length, 1);
  assert.equal(result.rows[0].result_status, "success");
});
test("旧 Pod 仍可就绪，同秒和非法时间单独报告", async () => {
  const row = (name, at) => [name, "demo", "Running", "1/1", "0", at];
  const f = fixture("rollout_pods", pods, [
    [
      row("demo-api-645dfbc45f-abcde", "2026/1/15 9:29:59"),
      row("demo-api-0", "2026/1/15 09:30:00"),
      row("demo-api-1", "2026/1/15 09:30:01"),
      row("demo-api-2", "2026/2/31 09:00:00"),
      row("demo-api-worker-645dfbc45f-abcde", "2026/1/15 09:30:01"),
    ],
  ]);
  assert.equal(f.target.searchParams.get("service"), "demo-api");
  const result = await f.run();
  assert.deepEqual(
    result.rows.map((p) => p.relative_to_release),
    ["before", "same_second", "after", "unknown"],
  );
  assert.equal(result.rows[0].ready, "1/1");
});
test("错范围、停在旧页和未生效的名称筛选均不返回结论", async () => {
  const row = ["any", "demo", "t", "v", "1", "-"];
  await assert.rejects(
    fixture("release_history", history, [[row]], { query: "&env=prod" }).run(),
    /范围/,
  );
  await assert.rejects(
    fixture("release_history", history, [[row], [row]], { stale: true }).run(),
    /翻页/,
  );
  await assert.rejects(fixture("rollout_pods", pods, [[]], { search: "other" }).run(), /加载/);
});
test("八页扫描预算耗尽时返回部分覆盖，空表可明确区分", async () => {
  const result = await fixture(
    "release_history",
    history,
    Array.from({ length: 9 }, (_, i) => [["demo-api", "demo", "t", "v", String(i), ""]]),
  ).run();
  assert.equal(result.pages_read, 8);
  assert.equal(result.coverage, "partial");
  assert.deepEqual((await fixture("release_history", history, [[]]).run()).rows, []);
});
