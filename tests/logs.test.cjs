const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const test = require("node:test");
const script = fs.readFileSync(require("node:path").join(__dirname, "../extension/content.js"), "utf8");

async function queryLog(scenario) {
  let dispatch, deliver;
  const reply = new Promise(resolve => { deliver = resolve; });
  let now = 0;
  let text = "旧结果";
  class Input {
    get value() { return this.current || ""; }
    set value(value) { this.current = value; }
    dispatchEvent() {}
  }
  const query = new Input();
  const control = {checked: false};
  const label = {innerText: "最近15分钟", control, click() { control.checked = true; }};
  const button = {innerText: "检索", click() {
    if (scenario === "stale") return;
    this.disabled = true;
    setImmediate(() => { text = scenario === "empty" ? "暂无数据" : "新日志"; this.disabled = false; });
  }};
  const main = {get innerText(){return text;}, querySelector(){return {};}, querySelectorAll(){return [{innerText:text}];}};
  const document = {
    querySelector(s) {
      if (s === "main") return main;
      if (s.includes("placeholder")) return scenario === "missing" ? null : query;
      return null;
    },
    querySelectorAll(s) {
      if (s === "label") return scenario === "range" ? [] : [label];
      if (s === "main button") return [button];
      return [{innerText: text}];
    }
  };
  const port = {onMessage:{addListener(fn){dispatch=fn;}}, onDisconnect:{addListener(){}}, postMessage(m){deliver(m.result);}};
  vm.runInNewContext(script, {
    chrome:{runtime:{connect:()=>port}}, sessionStorage:{getItem:()=>null},
    document, opsflowOrigin:"https://opsflow.example.invalid", location:{origin:"https://opsflow.example.invalid",href:"https://opsflow.example.invalid/k8s/logs?appId=1&env=test&namespace=team"},
    URL, HTMLInputElement:Input, HTMLTextAreaElement:class {}, Event:class {}, Date:{now:()=>now},
    setTimeout(fn,ms){now+=ms;return setImmediate(fn);}
  });
  dispatch({id:"fixture",action:"search_logs",app_id:"1",environment:"test",namespace:"team",query:"timeout",time_range:"15m"});
  return reply;
}
test("只接受本次检索结果和已完成的空结果",async()=>{
  assert.equal((await queryLog("ok")).text,"新日志");
  assert.equal((await queryLog("empty")).text,"暂无数据");
});
test("控件缺失和旧结果都会返回错误",async()=>{
  for (const mode of ["missing","range","stale"]) assert.ok((await queryLog(mode)).error);
});


test("同一主机的其他端口不会连接宿主", () => {
  vm.runInNewContext(script, {
    location: {origin: "https://demo.example.invalid:8080"},
    opsflowOrigin: "https://demo.example.invalid"
  });
});
