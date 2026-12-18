const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const ctx=vm.createContext({URL,opsflowOrigin:"https://opsflow.example.invalid"});
for(const file of ["js-yaml.min.js","inspect.js"]) vm.runInContext(fs.readFileSync(path.join(__dirname,"../extension",file),"utf8"),ctx);
const api=ctx.opsflowInspect;
const cmd={name:"demo",app_id:"1",environment:"test",namespace:"team",resource:"pods"};
const pod={kind:"Pod",apiVersion:"v1",metadata:{name:"demo",namespace:"team"},
  spec:{containers:[{name:"srv",image:"repo:tag",env:[{name:"TOKEN",value:"private-value"}],volumeMounts:[{name:"v",subPath:"server.yaml"}]}],
    volumes:[{name:"v",configMap:{name:"cfg",items:[{key:"active",path:"server.yaml"},{key:"other",path:"unused"}]}}]},
  status:{containerStatuses:[{name:"srv",imageID:"repo@sha256:abc"}]}};
test("使用运行状态的容器 ID 和实际挂载的键，排除容器环境变量",()=>{
 const v=api.project(pod,cmd); assert.equal(v.image,"repo:tag");assert.equal(v.image_id,"repo@sha256:abc");assert.deepEqual(Array.from(v.refs[0].keys),["active"]);
 assert.ok(!JSON.stringify(v).includes("private-value"));
 assert.equal(api.project({...pod,status:{}},cmd).image_id,"");
 assert.throws(()=>api.project(pod,{...cmd,container:"wrong"}));
 assert.throws(()=>api.project(pod,{...cmd,namespace:"other"}));
 const dynamic=structuredClone(pod);
 dynamic.spec.containers[0].volumeMounts[0].subPathExpr="$(CONFIG_FILE)";
 assert.equal(api.project(dynamic,cmd).incomplete,true);
 assert.equal(api.target(cmd).searchParams.get("from"),"pod-management");
});
test("兼容平台 YAML 的下划线字段，读取目标容器的运行镜像与投射挂载", () => {
  const spec = structuredClone(pod);
  spec.status = {container_statuses:[{name:"srv", image_id:"registry/demo@sha256:123"}]};
  spec.spec.containers[0].volumeMounts = undefined;
  spec.spec.containers[0].volume_mounts = [{name:"v", sub_path:"app.yaml"}];
  spec.spec.volumes = [{name:"v", projected:{sources:[{config_map:{
    name:"actual-config", items:[{key:"selected", path:"app.yaml"}]
  }}]}}];
  const result = api.project(spec, cmd);
  assert.equal(result.image_id, "registry/demo@sha256:123");
  assert.equal(result.refs[0].name, "actual-config");
  assert.deepEqual(Array.from(result.refs[0].keys), ["selected"]);
});
test("ConfigMap 摘要只接受核实的资源，空数据和权限错误可区分", async () => {
  const c = {...cmd, resource:"configmaps", action:"read_configmap"};
  const cm = {apiVersion:"v1",kind:"ConfigMap",metadata:{name:c.name,namespace:c.namespace},
    data:{"app.yaml":"timeout: 30s\npassword: fake-secret", PORT:"8080"}};
  const result = api.project(cm,c);
  assert.match(result,/timeout: 30s/);
  assert.match(result,/PORT=8080/);
  assert.doesNotMatch(result,/fake-secret/);
  assert.equal(api.project({...cm,data:{}},c),"");
  assert.throws(()=>api.project(cm,{...c,namespace:"wrong"}),/身份/);
  ctx.location={href:api.target(c).href};
  for (const notice of ["K8s API 调用失败: Not Found", "获取详情失败"]) {
    ctx.document={querySelectorAll(selector) {
      return selector.includes(".el-message--error") ? [{innerText:notice,getClientRects:()=>[{}]}] : [];
    }};
    await assert.rejects(api.run(c),notice.includes("Not Found") ? /Not Found/ : /权限/);
  }
});

test("连续读取仅在本次打开的只读弹窗完成退出后返回", async () => {
  const c = {...cmd,resource:"configmaps",action:"read_configmap"};
  ctx.location = {href:api.target(c).href};
  ctx.setTimeout = setTimeout;
  let open = false, closing = false;
  const raw = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: demo, namespace: team}\ndata: {PORT: '8080'}";
  const rect = () => [{}];
  const btn = (innerText,click) => ({innerText,click,getClientRects:rect,getAttribute:()=>null});
  const view = btn("查看 YAML",()=>{open=true;});
  const cancel = btn("取消",()=>{
    closing=true;
    setTimeout(()=>{open=false;closing=false;},15);
  });
  const dialog = {getClientRects:()=>open?[{}]:[],
    querySelectorAll:()=>[cancel],
    querySelector:s=>s.includes("title")?{textContent:"查看 YAML - demo"}:{value:raw}};
  const side = {getClientRects:rect,querySelectorAll:()=>[view]};
  ctx.document = {querySelectorAll:s=>{
    if(s.includes("role=dialog")) return open?[dialog]:[];
    return s === ".resource-sidebar" ? [side] : [];
  }};
  for (let i=0;i<2;i++) {
    assert.equal(await api.run(c),"PORT=8080");
    assert.equal(open,false);
    assert.equal(closing,false);
  }
  open=true;
  await assert.rejects(api.run(c),/关闭已有弹窗/);
  assert.equal(open,true);
  open=false;
  ctx.document.hidden=true;
  assert.equal(await api.run(c),"PORT=8080");
  assert.equal(api.hasBlockingDialog(),false);
  dialog.querySelector=()=>({textContent:"编辑 YAML - demo"});
  assert.equal(api.hasBlockingDialog(),true);
  ctx.document.hidden=false;
});
