# OpsFlow MCP

用自然语言查询 OpsFlow 中的服务、工作负载、日志和 ConfigMap。MCP 服务在本机运行，通过 Chrome 扩展读取当前账号可以访问的页面。每次查询返回应用、环境、命名空间及页面地址，便于在浏览器中核对。

## 快速开始

从 [Releases](https://github.com/yuanhuizang-cloud/opsflow-mcp/releases) 下载 `OpsFlow-MCP-0.3.0.zip` 和 `SHA256SUMS.txt`。支持 Windows x64、Apple 芯片和 Intel Mac。需要 Google Chrome、能加载已解压扩展的设备，以及支持本地 stdio MCP 的客户端。安装包包含两端程序，无需编译。

**用 AI 安装**：将解压目录交给可以执行本机命令的 AI，发送：

> 按 README 把 OpsFlow MCP 接入当前客户端。先让我确认 OpsFlow 的站点地址、appId、env 和 namespace，再告诉我 Chrome 要加载哪个目录，最后查询三个服务核对安装结果。

**手动安装**：在 OpsFlow 资源页确认四个值。站点地址只包含协议、主机和可选端口。将下列示例值替换为自己的值，在解压目录执行。

Windows PowerShell：

```powershell
.\bin\windows-amd64\opsflow-mcp.exe --install . "https://opsflow.example.invalid" "1" "test" "demo"
```

macOS：

```sh
/bin/sh ./install-mac.sh "https://opsflow.example.invalid" "1" "test" "demo"
```

1. 打开 `chrome://extensions`，启用开发者模式，选择“加载已解压的扩展程序”，选中安装输出 JSON 里 `Extension` 指向的目录。登录配置的站点并打开或刷新资源页。
2. 用安装输出中的 `Command` 绝对路径注册 stdio MCP。Codex 使用 `codex mcp add opsflow-mcp -- "<Command>"`，Claude Code 使用 `claude mcp add --scope user --transport stdio opsflow-mcp -- "<Command>"`。其他客户端将 `command` 设为该路径，启动参数留空。
3. 重新连接客户端，发送“列出当前环境最多三个服务”。核对返回的服务名称、环境和命名空间。

### 在本地体验服务查询

有 Python 3 即可在解压目录运行 `python examples/demo.py`，macOS 也可用 `python3`。打开脚本打印的本机地址。按上述步骤安装时，将站点设为 `http://127.0.0.1:8765`，其余三个参数使用 `1 test demo`。询问“列出当前服务”可看到虚构的 `demo-api` 和 `demo-worker`。示例提供服务列表页面，按 Ctrl+C 停止。要切换到自己的站点，用新参数重新安装，重新加载扩展并重新连接客户端。

## 查询能力和兼容范围

| 工具 | 示例参数 | 用途 |
| --- | --- | --- |
| `opsflow_list_resources` | `{"resource":"services","max_rows":3}` | 查询 Pod、工作负载、服务、ConfigMap 和服务配置列表 |
| `opsflow_search_logs` | `{"query":"timeout","time_range":"15m"}` | 按查询语句检索日志，时间范围支持 `15m`、`1h`、`today` |
| `opsflow_read_configmap` | `{"name":"example-config"}` | 查看指定配置的摘要，如 `TIMEOUT=30s` |

目前适配的资源路径包括 `/k8s/pods`、`/k8s/workloads`、`/k8s/services`、`/k8s/configmaps`、`/k8s/logs` 和 `/service/config`。页面需要支持 `appId`、`env` 和 `namespace` 查询参数。日志检索依赖页面上的查询框、时间范围和检索按钮。其他路由或页面布局需要调整 `extension/content.js`。扩展会导航最近连接的 OpsFlow 标签页，可单独留一个标签页使用。

## 数据与权限

安装器为指定协议和主机生成扩展清单，内容脚本和 MCP 服务端同时核对完整站点来源（含端口）。站点支持 HTTP 或 HTTPS、DNS 主机名或 IPv4 地址。桥接绑定本机回环接口，查询沿用浏览器登录态。查询结果会进入所用 AI 客户端。

ConfigMap 和单项服务配置详情仅展示可识别的简单参数。其他可识别字段的值显示为 `<已脱敏>`，自由文本和多行字段会省略。日志按常见凭据模式脱敏，仍可能包含业务数据。

## 更新和排错

- **升级**：在新版解压目录运行同一安装入口，省略站点及范围参数以复用设置。将客户端指向新返回的 `Command`，重新加载扩展、刷新资源页并重连客户端。
- **连接诊断**：保持客户端连接，用已安装的程序运行 `--doctor`。宿主已连接后，用一次服务查询核对站点登录状态和实际结果。
- **查询失败或空结果**：核对页面上的账号、应用、环境和命名空间。若日志控件变化，或工具无法确认新查询完成，会要求在页面中复核。
- **系统限制**：发行包未经企业代码签名或 Apple 公证。在受管设备上，请使用设备管理员支持的分发方式。
- **卸载**：移除客户端的 `opsflow-mcp` 条目和 Chrome 中的 OpsFlow MCP 扩展。Windows 清理 `HKCU\Software\Google\Chrome\NativeMessagingHosts\io.github.yuanhuizang_cloud.opsflow_mcp`、`%LOCALAPPDATA%\OpsFlowMCP-Desktop` 和 `%APPDATA%\OpsFlowMCP-Desktop`。macOS 清理 `~/Library/Application Support/Google/Chrome/NativeMessagingHosts/io.github.yuanhuizang_cloud.opsflow_mcp.json` 和 `~/Library/Application Support/OpsFlowMCP-Desktop`。

开发、构建和测试见 [贡献指南](CONTRIBUTING.md)，安全问题见 [安全报告说明](SECURITY.md)。本项目使用 [MIT 许可证](LICENSE)。发行包的 `licenses/` 目录附有第三方许可文本。
