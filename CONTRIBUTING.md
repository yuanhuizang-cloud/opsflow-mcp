# 贡献指南

在 Issue 中描述要支持的场景、系统架构、Chrome 版本、使用的 AI 客户端及预期结果。涉及页面适配时，请附虚构数据或简化 HTML。安全问题请使用 [私密报告渠道](SECURITY.md)。

## 本地开发

需要 Go 1.25 或更高版本、Node.js 22 或更高版本，以及 Python 3.10 或更高版本。在仓库根目录运行：

```sh
go test ./...
go vet ./...
node --test tests/logs.test.cjs tests/draft.test.cjs tests/rollout.test.cjs tests/inspect.test.cjs
python scripts/package_release.py
```

安装器及站点清单生成位于 `internal/setup/`，MCP 工具入口位于 `cmd/opsflow-mcp/`。Chrome 页面读取逻辑位于 `extension/content.js`，宿主通信位于 `internal/bridge/` 和 `cmd/opsflow-native-host/`。修改行为时请同步更新对应测试及 README。

扩展在本地使用 js-yaml 4.3.0 解析只读 YAML，发行包包含解析器和 MIT 许可。

打包命令将三个平台的运行文件和许可说明写入 `outputs/` 下的单个 ZIP。推送至 main 或提交 PR 时，CI 构建一次，再分别在 Windows x64、Apple 芯片 Mac 和 Intel Mac 下载同一文件，执行正式安装、核对宿主注册、验证七项只读查询、草稿操作及配置脱敏。

安装测试也可在干净的 Windows 或 macOS 测试账号上运行：

```sh
python tests/installed_release.py <ZIP路径> <amd64或arm64>
```

测试会写入当前用户的宿主注册及安装目录。测试核对默认八个工具，使用虚构服务模拟按名称创建、用原编号重试、检测冲突，并检查关闭草稿后正在运行的客户端能否继续写入。浏览器页面兼容性可用 README 的本地服务示例或获授权的测试环境验证。
