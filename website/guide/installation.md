# 安装与构建

## 下载安装（推荐）

1. 打开 [GitHub Releases](https://github.com/ZengLiangl/FlashShell/releases)
2. 下载对应平台安装包（macOS DMG / Windows EXE）
3. 安装后启动 **FlashShell**

详见 [下载](/download)。

## 从源码构建

| 依赖 | 版本 |
| --- | --- |
| Go | 1.23+ |
| Node.js | 20（LTS，与 CI 一致） |
| Wails CLI | v2.11.0 |

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.11.0
git clone https://github.com/ZengLiangl/FlashShell.git && cd FlashShell
(cd frontend && npm ci) && go mod download

wails dev                  # 开发 · 热重载
./dev-noreload.sh          # 改 Go 不自动重启（前端仍 HMR）
wails build                # 产出在 build/bin/
./build.sh -r              # 按上次配置打包 dist / DMG

go test ./...              # Go 测试
cd frontend && node --test src/utils/*.test.js   # 前端工具测试
```

Linux 构建还需 GTK 3 与 WebKitGTK 开发包，详见 Wails 平台依赖说明。

## 运行参数

| 参数 | 说明 |
| --- | --- |
| `-reg=desk` | 前台运行（默认） |
| `-reg=back` | 后台守护进程 |
| `--mcp-stdio` | 以 MCP stdio 服务运行（由 AI 客户端启动） |

后台日志路径（类 Unix）：`/tmp/FlashShell.out`、`/tmp/FlashShell.err`。

## 独立浏览器预览

无需启动 Go 后端即可在浏览器中查看界面（使用内置 mock 数据）：

```bash
cd frontend
VITE_WAILS_MOCK=1 npm run dev
# 打开 http://127.0.0.1:3000
```

## 全局数据目录

```text
~/.flashshell/
├── config.yaml                 # 默认业务配置（首次启动生成）
├── global_config.yaml          # 机器、分组、主题、代理、workPaths…
├── shortcuts.json / keymaps.json
├── known_hosts.json            # SSH Host Key 信任库
├── shell_history.json / shell_command_history.json
├── port_forwards.json / shell_session_restore.json
├── nginx_cert_state.json / nginx_cert_acme_state.json
└── logs/                       # 按天滚动的运行日志
```

可用 `FLASHSHELL_CONFIG_HOME` 环境变量覆盖数据目录（便携部署 / 隔离测试）。
