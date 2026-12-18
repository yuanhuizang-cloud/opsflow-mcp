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

## 功能分支试用：上线核验

分支包 `0.3.0.2` 默认提供以下三个只读工具，查询安装时选定的应用、环境和命名空间。使用独立的 OpsFlow 标签页，工具会重新打开对应列表，依次读取最多 8 页。

| 工具 | 示例参数 | 返回内容 |
| --- | --- | --- |
| `opsflow_release_history` | `{"name":"demo-api"}` | 精确匹配服务和命名空间，返回站点显示的上线时间、镜像版本、配置版本。 |
| `opsflow_deployment_task_status` | `{"task_id":"deploy-example-123"}` | 按完整任务 ID 查询“系统任务 → 部署任务”，核对应用、环境和目标命名空间，返回平台状态、结果和更新时间。其他类型的任务有独立列表。 |
| `opsflow_verify_rollout_pods` | `{"name":"demo-api","released_at":"2026-01-15 09:30:00"}` | 按工作负载名称筛选，列出符合 Deployment 或 StatefulSet 命名规则的 Pod，核对创建时间、状态、就绪数和重启次数。 |

例如：“查 demo-api 的上线历史，用配置版本 5 对应的上线时间核对 Pod，列出仍在运行的旧 Pod。” 使用同一站点显示的时间。`relative_to_release` 的 `before`、`after`、`same_second`、`unknown` 分别代表之前、之后、同秒和时间无法识别。创建时间和名称用于判断可见 Pod 的更替；配置是否已加载需通过业务验证。Pod 的归属判断依据名称格式，未读取 Kubernetes ownerReferences。

`rows` 为空表示扫描的页面中没有匹配记录。`coverage=partial` 表示只扫描了部分列表或无法确认末页；`all_listed_pages` 表示从第一页扫描到可确认的末页。列表扫描期间数据可能更新。上线历史中缺少任务 ID 时，应将任务状态记为未核实。

## 功能分支试用：服务配置草稿

分支构建 `0.3.0.2` 包含 `opsflow_service_draft`。公开发行包 `0.3.0` 提供资源、日志和 ConfigMap 查询。试用分支可按贡献指南从源码打包，在解压目录按“快速开始”安装，重新加载 Chrome 扩展并刷新页面。

用安装输出的 `Command` 执行一次 `--enable-drafts demo-api 12`，把示例服务名和 ID 换成目标服务，然后重连 MCP 客户端。授权绑定本站点、应用、环境、命名空间和这一个服务。用 `--disable-drafts` 可随时关闭后续调用。客户端可以应用自己的工具审批策略。

在服务配置列表确认目标服务行可见，留一个标签页给 MCP。例如对 AI 说：

> 给 demo-api 从列表中的配置版本 4 新建草稿，本次编号用 change-0001。告诉我草稿版本。若连接中断，沿用原编号查状态。

| operation | 行为 |
| --- | --- |
| `create` | 提供 `operation_id` 和数字 `expected_version`。核对列表中的服务 ID、名称、版本，打开编辑窗口，使用唯一标记创建草稿。返回页面选中草稿的版本。 |
| `status` | 提供原 `operation_id`，在页面查找有相同标记的草稿。 |
| `check_conflicts` | 提供原 `operation_id`，从关闭弹窗的服务列表打开发布面板，选中对应草稿并调用平台的“检测冲突”。 |

操作编号使用 8 至 48 个小写字母、数字或连字符，并以字母或数字开头。MCP 在发送创建命令前将编号持久记在本机；重试同一编号会转为查询。若平台结果未知，请先按“服务变更草稿 + 操作编号”核对，换编号会视为一次新建。基线是点击前观察到的列表版本；草稿版本是创建后页面显示的版本，最终冲突状态以平台检测为准。

此分支目前支持到草稿创建、定位和冲突检测。修改 Secret、保存并核对字段差异、发布、上线和滚动重启尚待接入。测试使用虚构服务和模拟页面。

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
