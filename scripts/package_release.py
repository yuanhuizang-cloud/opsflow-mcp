"""从当前源码构建三个目标平台，并生成一个可安装的 ZIP。"""
import json
import os
import subprocess
import tempfile
from pathlib import Path
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

ROOT = Path(__file__).resolve().parents[1]
TARGETS = (("windows", "amd64"), ("darwin", "amd64"), ("darwin", "arm64"))


def dependency_notices(files, system, arch):
    env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0")
    template = "{{if .Module}}{{if not .Module.Main}}{{.Module.Path}}|{{.Module.Dir}}{{end}}{{end}}"
    rows = subprocess.check_output(["go", "list", "-deps", "-f", template, "./cmd/..."],
                                   cwd=ROOT, env=env, encoding="utf-8")
    modules = {name: Path(folder) for name, folder in
               (line.split("|", 1) for line in rows.splitlines() if line)}
    goroot = Path(subprocess.check_output(["go", "env", "GOROOT"], env=env, encoding="utf-8").strip())
    modules["Go"] = goroot
    for path in (goroot / "src/vendor").rglob("LICENSE"):
        files["licenses/Go-vendor/" + path.relative_to(goroot / "src/vendor").as_posix()] = path
    for name, folder in modules.items():
        notices = [path for path in folder.iterdir() if path.is_file()
                   and path.name.upper().startswith(("LICENSE", "COPYING", "NOTICE", "PATENTS"))]
        if not notices:
            raise RuntimeError("缺少第三方许可文件: " + name)
        for path in notices:
            files["licenses/" + name + "/" + path.name] = path


def main():
    version = json.loads((ROOT / "extension/manifest.json").read_text("utf-8"))["version"]
    output = ROOT / "outputs" / f"OpsFlow-MCP-{version}.zip"
    output.parent.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory() as temp:
        build = Path(temp)
        files = {}
        for system, arch in TARGETS:
            dependency_notices(files, system, arch)
            for name in ("opsflow-mcp", "opsflow-native-host"):
                filename = name + (".exe" if system == "windows" else "")
                entry = f"bin/{system}-{arch}/{filename}"
                dest = build / entry
                dest.parent.mkdir(parents=True, exist_ok=True)
                subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w",
                                "-o", str(dest), "./cmd/" + name], cwd=ROOT, check=True,
                               env=dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0"))
                files[entry] = dest
        for name in ("README.md", "LICENSE", "SECURITY.md", "CONTRIBUTING.md", "examples/demo.py", "extension/site.js", "install-mac.sh", "extension/manifest.json",
                     "extension/js-yaml.min.js", "extension/js-yaml.LICENSE", "extension/inspect.js", "extension/content.js", "extension/draft.js", "extension/rollout.js", "extension/service_worker.js"):
            files[name] = ROOT / name
        for name in ("go.mod", "go.sum"):
            files["source/" + name] = ROOT / name
        for folder, pattern in (("cmd", "*.go"), ("internal", "*.go"), ("tests", "*.cjs")):
            for path in (ROOT / folder).rglob(pattern):
                files["source/" + path.relative_to(ROOT).as_posix()] = path
        pending = output.with_suffix(".zip.tmp")
        with ZipFile(pending, "w") as bundle:
            for name, path in sorted(files.items()):
                entry = ZipInfo(name)
                entry.create_system = 3
                mode = 0o755 if name.startswith("bin/") or name.endswith(".sh") else 0o644
                entry.external_attr = (0o100000 | mode) << 16
                bundle.writestr(entry, path.read_bytes(), compress_type=ZIP_DEFLATED)
        pending.replace(output)
    print(output)


if __name__ == "__main__":
    main()
