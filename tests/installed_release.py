"""在干净测试账号中，对给定的安装包执行正式安装，并用模拟浏览器数据验证 MCP。"""
import argparse
import base64
import hashlib
import json
import os
import platform
import re
import struct
import subprocess
import sys
import tempfile
from contextlib import ExitStack
from pathlib import Path
from zipfile import ZipFile

WIN = os.name == "nt"
HOST = "io.github.yuanhuizang_cloud.opsflow_mcp"
REG_KEY = r"Software\Google\Chrome\NativeMessagingHosts" + "\\" + HOST
ORIGIN = "https://console.example.invalid:8443"
SCOPE = ["321", "test", "team-example"]
TOOLS = {"opsflow_list_resources", "opsflow_search_logs", "opsflow_read_configmap",
         "opsflow_release_history", "opsflow_deployment_task_status", "opsflow_verify_rollout_pods", "opsflow_inspect_pods", "opsflow_service_draft"}


def registered_manifest():
    if WIN:
        import winreg
        try:
            with winreg.OpenKey(winreg.HKEY_CURRENT_USER, REG_KEY) as key:
                return Path(winreg.QueryValueEx(key, "")[0])
        except FileNotFoundError:
            return None
    path = Path.home() / "Library/Application Support/Google/Chrome/NativeMessagingHosts" / (HOST + ".json")
    return path if path.exists() else None


def process(stack, path):
    proc = subprocess.Popen([str(path)], stdin=subprocess.PIPE, stdout=subprocess.PIPE)
    def stop():
        proc.kill()
        proc.wait(timeout=10)
        proc.stdin.close()
        proc.stdout.close()
    stack.callback(stop)
    return proc


def send(proc, body):
    proc.stdin.write((json.dumps(dict(jsonrpc="2.0", **body)) + "\n").encode())
    proc.stdin.flush()


def receive(proc):
    return json.loads(proc.stdout.readline())["result"]


def mock_page(host, url, text, **fields):
    length = struct.unpack("<I", host.stdout.read(4))[0]
    command = json.loads(host.stdout.read(length))
    assert [command["app_id"], command["environment"], command["namespace"]] == SCOPE
    payload = json.dumps({"id": command["id"], "url": url, "text": text, **fields}).encode()
    host.stdin.write(struct.pack("<I", len(payload)) + payload)
    host.stdin.flush()
    return command


def exercise(info, manifest, version):
    with ExitStack() as stack:
        server = process(stack, info["Command"])
        send(server, {"id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18",
              "capabilities": {}, "clientInfo": {"name": "release-smoke", "version": "1"}}})
        assert receive(server)["serverInfo"]["version"] == version
        send(server, {"method": "notifications/initialized"})
        send(server, {"id": 2, "method": "tools/list", "params": {}})
        tools = receive(server)["tools"]
        assert {tool["name"] for tool in tools} == TOOLS
        assert "include_sensitive" not in json.dumps(tools)
        host = process(stack, manifest["path"])
        cases = [
            ("opsflow_list_resources", {"resource": "services"}, "query", "services", "svc-demo", "svc-demo"),
            ("opsflow_search_logs", {"query": "timeout"}, "search_logs", "logs", "timeout in fixture", "time_range=15m"),
            ("opsflow_read_configmap", {"name": "demo"}, "read_configmap", "configmaps/demo", "TIMEOUT=30s\nAPI_TOKEN=fixture-secret", "TIMEOUT=30s"),
            ("opsflow_read_configmap", {"name": "demo"}, "read_configmap", "configmaps/demo", "API_TOKEN=fixture-secret", None),
        ]
        for ident, (tool, arguments, action, route, body, expected) in enumerate(cases, 3):
            send(server, {"id": ident, "method": "tools/call", "params": {"name": tool, "arguments": arguments}})
            app = "321" if expected else "999"
            url = f"{ORIGIN}/k8s/{route}?appId={app}&env=test&namespace=team-example"
            proof = {"verified_configmap": "demo"} if action == "read_configmap" else {}
            assert mock_page(host, url, body, **proof)["action"] == action
            result = receive(server)
            text = result["content"][0]["text"]
            assert "fixture-secret" not in text
            if expected:
                assert not result.get("isError") and expected in text and "namespace=team-example" in text
            else:
                assert result.get("isError")
        for ident, route, proof in [(31, "configmaps/demo", {}), (32, "configmaps/other", {"verified_configmap": "demo"})]:
            send(server, {"id": ident, "method": "tools/call", "params": {"name": "opsflow_read_configmap", "arguments": {"name": "demo"}}})
            mock_page(host, f"{ORIGIN}/k8s/{route}?appId=321&env=test&namespace=team-example", "", **proof)
            assert receive(server).get("isError")
        send(server, {"id": 7, "method": "tools/call", "params": {"name": "opsflow_list_resources", "arguments": {"resource": "services"}}})
        mock_page(host, "https://console.example.invalid/k8s/services?appId=321&env=test&namespace=team-example", "wrong-port")
        mismatch = receive(server)
        assert mismatch.get("isError") and "wrong-port" not in str(mismatch)
        checks = [
            ("opsflow_release_history", {"name": "demo-api"}, "release_history", "/service/online-history"),
            ("opsflow_deployment_task_status", {"task_id": "deploy-17"}, "deployment_task", "/system-task/deploy"),
            ("opsflow_verify_rollout_pods", {"name": "demo-api", "released_at": "2026-01-15 09:30:00"}, "rollout_pods", "/k8s/pods"),
        ]
        for ident, (tool, args, resource, route) in enumerate(checks, 8):
            send(server, {"id": ident, "method": "tools/call", "params": {"name": tool, "arguments": args}})
            url = f"{ORIGIN}{route}?appId=321&env=test&namespace=team-example"
            command = mock_page(host, url, '{"rows":[],"pages_read":1,"coverage":"all_listed_pages"}')
            assert (command["action"], command["resource"]) == ("observe_rollout", resource)
            assert command["name"] == (args.get("task_id") or args.get("name"))
            result = receive(server)
            assert not result.get("isError") and "all_listed_pages" in result["content"][0]["text"]
        pod = "demo-1234-abcd"
        send(server, {"id": 30, "method": "tools/call", "params": {"name": "opsflow_inspect_pods",
             "arguments": {"pods": [pod]}}})
        pod_url = f"{ORIGIN}/deploy/pod-detail?appId=321&env=test&namespace=team-example&from=pod-management&pod_name={pod}"
        command = mock_page(host, pod_url, json.dumps({"container":"demo","image_id":"sha256:123","refs":[]}))
        assert command["action"] == "inspect_object" and command["name"] == pod
        result = receive(server)
        assert not result.get("isError") and "imageID=sha256:123" in result["content"][0]["text"]
        subprocess.run([info["Command"], "--doctor"], check=True, timeout=15)


def exercise_drafts(info, manifest):
    command = info["Command"]
    with ExitStack() as stack:
        server = process(stack, command)
        send(server, {"id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18",
             "capabilities": {}, "clientInfo": {"name": "draft-smoke", "version": "1"}}})
        receive(server)
        send(server, {"method": "notifications/initialized"})
        send(server, {"id": 2, "method": "tools/list", "params": {}})
        assert {t["name"] for t in receive(server)["tools"]} == TOOLS
        host = process(stack, manifest["path"])
        url = f"{ORIGIN}/service/config?appId=321&env=test&namespace=team-example"
        args = {"operation": "create", "operation_id": "change-0001", "name": "demo-api"}
        def call(i):
            send(server, {"id": i, "method": "tools/call", "params": {
                "name": "opsflow_service_draft", "arguments": args}})
        for i, action in enumerate(["create_draft", "draft_status", "draft_conflicts"], 3):
            if action == "draft_conflicts":
                args["operation"] = "check_conflicts"
            call(i)
            prepare = mock_page(host, url, "ready 12 4")
            assert prepare["action"] == "prepare_draft" and prepare["name"] == "demo-api" and not prepare.get("service_id")
            receipt = "conflict 8" if action == "draft_conflicts" else "found 8"
            msg = mock_page(host, url, receipt)
            assert (msg["action"], msg["service_id"], msg["name"]) == (action, "12", "demo-api")
            assert msg.get("baseline") == ("4" if action == "create_draft" else None)
            result = receive(server)
            assert not result.get("isError") and "v8" in result["content"][0]["text"]
        subprocess.run([command, "--disable-drafts"], check=True, timeout=10)
        call(6)
        assert receive(server).get("isError")


def verify(archive, expected_arch):
    print("ZIP SHA-256", hashlib.sha256(archive.read_bytes()).hexdigest(), flush=True)
    arch = platform.machine().lower()
    assert arch in ({"amd64", "x86_64"} if expected_arch == "amd64" else {"arm64", "aarch64"}), arch
    if not WIN and platform.system() != "Darwin":
        raise RuntimeError("请在 Windows 或 macOS 上运行")
    if registered_manifest() is not None:
        raise RuntimeError("当前账号已有宿主，请使用干净的测试账号")
    profile = Path(os.environ["APPDATA"]) if WIN else Path.home() / "Library/Application Support"
    if (profile / "OpsFlowMCP-Desktop").exists():
        raise RuntimeError("当前账号已有安装配置，请使用干净的测试账号")
    with tempfile.TemporaryDirectory(prefix="OpsFlow 验证 ") as folder:
        root = Path(folder)
        with ZipFile(archive) as bundle:
            assert bundle.testzip() is None
            bundle.extractall(root)
        readme = (root / "README.md").read_text("utf-8").split("## 快速开始")[0]
        documented = re.findall(r"^\| `(opsflow_\w+)` \|", readme, flags=re.MULTILINE)
        assert len(documented) == len(TOOLS) and set(documented) == TOOLS
        install = ([str(root / "bin/windows-amd64/opsflow-mcp.exe"), "--install", str(root)]
                   if WIN else ["/bin/sh", str(root / "install-mac.sh")])
        bad = subprocess.run(install, capture_output=True, timeout=15)
        assert bad.returncode != 0 and registered_manifest() is None
        info = json.loads(subprocess.check_output(install + [ORIGIN] + SCOPE, timeout=30))
        assert json.loads(subprocess.check_output(install, timeout=30)) == info
        assert Path(info["Manifest"]) == registered_manifest()
        manifest = json.loads(Path(info["Manifest"]).read_text("utf-8"))
        assert Path(info["Command"]).is_file() and Path(manifest["path"]).is_file()
        extension = json.loads((Path(info["Extension"]) / "manifest.json").read_text("utf-8"))
        assert extension["host_permissions"] == ["https://console.example.invalid/*"]
        assert extension["content_scripts"][0]["matches"] == extension["host_permissions"]
        assert ORIGIN in (Path(info["Extension"]) / "site.js").read_text("utf8")
        for script in extension["content_scripts"][0]["js"]:
            assert (Path(info["Extension"]) / script).is_file()
        digest = hashlib.sha256(base64.b64decode(extension["key"])).hexdigest()[:32]
        extension_id = "".join(chr(97 + int(char, 16)) for char in digest)
        assert manifest["name"] == HOST and manifest["type"] == "stdio"
        assert manifest["allowed_origins"] == ["chrome-extension://" + extension_id + "/"]
    # 解压目录已移除，可验证运行时只依赖安装目录。
    exercise(info, manifest, extension["version"])
    exercise_drafts(info, manifest)
    print("首装、重复安装、宿主注册、八项默认工具、草稿重试、范围校验、脱敏和健康检查通过", flush=True)


if __name__ == "__main__":
    if not sys.stdout.isatty():
        sys.stdout.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("arch", choices=["amd64", "arm64"])
    args = parser.parse_args()
    verify(args.archive, args.arch)
