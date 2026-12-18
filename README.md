# OpsFlow MCP

让 AI 用你已登录的 Chrome 查询 OpsFlow，联调时可以直接找服务地址、查日志、核对上线结果，也可以为指定服务创建配置草稿。

## 可以让 AI 做什么

安装后默认提供以下八个工具。把示例中的服务名、配置名或任务 ID 换成自己的，直接发给 AI 即可。

| 工具 | 用途 | 可以直接对 AI 说 |
| --- | --- | --- |
| `opsflow_list_resources` | 查服务、工作负载、Pod、ConfigMap 列表和服务配置 | 帮我找一下测试环境里 demo-api 的访问地址和端口。 |
| `opsflow_search_logs` | 按关键词和时间范围查日志 | 查最近 15 分钟包含 timeout 的日志，列出相关报错。 |
| `opsflow_read_configmap` | 读指定 ConfigMap 的配置摘要 | 看看 demo-config 里的 TIMEOUT 配成了多少。 |
| `opsflow_release_history` | 查服务上线时间、镜像和配置版本 | demo-api 最近一次上线用了哪个镜像和配置版本？ |
| `opsflow_deployment_task_status` | 按完整任务 ID 查部署状态和结果 | 看看部署任务 deploy-example-123 结束了吗，结果是什么？ |
| `opsflow_verify_rollout_pods` | 对照上线时间核对 Pod 的创建时间、就绪数和重启次数 | 按 demo-api 最近一次上线的时间查一下，新 Pod 都就绪了吗，还有旧 Pod 在跑吗？ |
| `opsflow_inspect_pods` | 核对声明镜像、运行时镜像 ID 和挂载的 ConfigMap 名称 | 找到 demo-api 的两个 Pod，对比镜像和挂载的配置名称。 |
| `opsflow_service_draft` | 为指定服务创建配置草稿、找回草稿、检测冲突 | 给 demo-api 从当前配置版本新建一份草稿，把草稿版本和操作编号告诉我。 |

前七项只读。最后一项会在你请求创建时在 OpsFlow 中写入草稿；正式发布和上线仍在平台完成。

## 快速开始

下载 [OpsFlow-MCP-0.4.1.zip](https://github.com/yuanhuizang-cloud/opsflow-mcp/releases/download/v0.4.1/OpsFlow-MCP-0.4.1.zip) 和 [SHA256SUMS.txt](https://github.com/yuanhuizang-cloud/opsflow-mcp/releases/download/v0.4.1/SHA256SUMS.txt)，放在同一个目录。Windows x64、Apple 芯片和 Intel Mac 共用这一个 ZIP，内含编译好的程序。GitHub 自动生成的 `Source code` 压缩包仅供源码开发。

需要 Google Chrome、允许加载已解压扩展的设备，以及支持本地 stdio MCP 的客户端。使用自己的 OpsFlow 站点时，先确认当前 Chrome 可以登录并打开目标资源页。

**用 AI 安装**　将两个下载文件的路径交给可以执行本机命令的 AI，然后发送下面这段话。

> 帮我校验下载目录里的 OpsFlow MCP 安装包，再按 README 接入当前客户端。用我提供的资源页地址确认站点、appId、env 和 namespace。安装完成后告诉我 Chrome 要加载哪个目录，等我打开资源页，再列出最多三个服务让我核对。

**手动安装**　在下载目录校验 ZIP。Windows PowerShell 执行 `(Get-FileHash .\OpsFlow-MCP-0.4.1.zip -Algorithm SHA256).Hash`，与 `SHA256SUMS.txt` 中的摘要逐位比对，忽略大小写。macOS 执行 `shasum -a 256 -c SHA256SUMS.txt`，应显示 `OK`。

校验通过后解压，进入包含 `README.md`、`bin` 和 `install-mac.sh` 的目录。从 OpsFlow 资源页地址复制站点和查询参数 `appId`、`env`、`namespace`。站点只包含协议、主机和可选端口。按顺序替换下列命令中的四个示例值。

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

## 服务配置草稿怎么用

1. **创建**　对 AI 说“给 demo-api 从当前配置版本新建一份草稿”。工具在安装时选定的站点、应用、环境和命名空间中核对精确名称、服务 ID 和版本。AI 为本次变更生成操作编号，你可以用它继续查这份草稿。
2. **找回**　接着说“刚才连接断了，用原操作编号查一下那份草稿”。同一服务和编号的创建重试会转为查询。
3. **检测冲突**　关闭草稿编辑弹窗后说“检查刚才那份草稿有没有冲突”。工具打开平台的发布面板，选中对应草稿并执行“检测冲突”。

目标名称匹配多条记录或结果仍跨页时，先在服务配置列表按全名筛选。工具使用页面上当前账号可以操作的控件。旧版已绑定单个服务的安装会继续使用原绑定。要改为按名称选择服务，用安装输出的 `Command` 执行 `--enable-drafts`（无参数），再重连客户端。需要只读模式时执行 `--disable-drafts`。

## 查询范围

- **日志**支持最近 15 分钟、最近 1 小时和今天。扩展使用最近连接的 OpsFlow 标签页，建议单独打开一个标签页供 AI 查询。
- **上线核验**每次最多读取 8 页。`coverage=partial` 表示还有页面未核实；空列表表示已扫描的页面没有匹配记录。任务状态需要完整任务 ID。Pod 按 Deployment 或 StatefulSet 的名称格式匹配，创建时间和就绪状态可用于核对更替，业务配置是否生效还需要接口验证。
- **页面适配**使用 OpsFlow 的服务配置、上线历史、部署任务和 Kubernetes 资源页面，以及页面上的 `appId`、`env`、`namespace` 参数。站点的路由、列名或控件不同，可能需要调整页面适配。

### 核对 Pod 和 ConfigMap

先列出 Pod，再把一至两个完整名称传给 `opsflow_inspect_pods`。多容器时用 `container` 指定目标。工具读取容器的直接挂载和投射卷，只返回 ConfigMap 引用。平台省略运行状态时，`imageID` 显示“未返回”，声明镜像单独列出。

查询配置时，用挂载或列表中确认的完整名称调用 `opsflow_read_configmap`。工具会在只读 YAML 中核对对象和命名空间。若平台提示 `Not Found`，请核对名称和范围。读取成功但没有可展示参数时会单独说明。

## 数据与权限

安装器为指定协议和主机生成扩展清单，内容脚本和 MCP 服务端同时核对完整站点来源（含端口）。站点支持 HTTP 或 HTTPS、DNS 主机名或 IPv4 地址。桥接绑定本机回环接口，查询沿用浏览器登录态。查询结果会进入所用 AI 客户端。

ConfigMap 和单项服务配置详情仅展示可识别的简单参数。自由文本和未识别的配置值会省略。日志按常见凭据模式脱敏，仍可能包含业务数据。

## 更新和排错

- **原有草稿设置**　旧版有单服务绑定时继续沿用。旧版关闭草稿会删除绑定文件，升级后没有绑定文件的安装将提供八个默认工具。如果需要只读模式，在新版上执行一次 `--disable-drafts`。
- **从旧版升级**　在新版解压目录运行 `.\bin\windows-amd64\opsflow-mcp.exe --install .`（Windows）或 `/bin/sh ./install-mac.sh`（macOS），复用已有站点和范围。程序路径含版本号，请把客户端条目更新为新输出的 `Command`。Codex 可以用新路径再运行一次上面的 `mcp add`，再用 `codex mcp get opsflow-mcp` 核对。最后在 Chrome 扩展管理页重新加载 OpsFlow MCP、刷新资源页并重连客户端，确认默认可列出八个工具。
- **连接诊断**：保持客户端连接，用已安装的程序运行 `--doctor`。宿主已连接后，用一次服务查询核对站点登录状态和实际结果。
- **查询失败或空结果**：核对页面上的账号、应用、环境和命名空间。若日志控件变化，或工具无法确认新查询完成，会要求在页面中复核。
- **系统限制**：发行包未经企业代码签名或 Apple 公证。在受管设备上，请使用设备管理员支持的分发方式。
- **卸载**：移除客户端的 `opsflow-mcp` 条目和 Chrome 中的 OpsFlow MCP 扩展。Windows 清理 `HKCU\Software\Google\Chrome\NativeMessagingHosts\io.github.yuanhuizang_cloud.opsflow_mcp`、`%LOCALAPPDATA%\OpsFlowMCP-Desktop` 和 `%APPDATA%\OpsFlowMCP-Desktop`。macOS 清理 `~/Library/Application Support/Google/Chrome/NativeMessagingHosts/io.github.yuanhuizang_cloud.opsflow_mcp.json` 和 `~/Library/Application Support/OpsFlowMCP-Desktop`。

开发、构建和测试见 [贡献指南](CONTRIBUTING.md)，安全问题见 [安全报告说明](SECURITY.md)。本项目使用 [MIT 许可证](LICENSE)。发行包的 `licenses/` 目录附有第三方许可文本。
