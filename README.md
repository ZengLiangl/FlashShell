<p align="center">
  <img src="build/appicon.png" alt="FlashShell" width="132" height="132" />
</p>

<h1 align="center">FlashShell</h1>

<p align="center">
  <strong>把终端、自动化流水线与运维现场，收进一个桌面工作台。</strong><br />
  SSH / SFTP 多会话终端 × YAML 任务编排 × Docker / Nginx 现场诊断 × MCP 受控访问
</p>

<p align="center">
  <a href="https://github.com/ZengLiangl/FlashShell/releases"><img src="https://img.shields.io/github/v/release/ZengLiangl/FlashShell?style=for-the-badge&label=Release&color=2f6df6" alt="release" /></a>
  <a href="#平台与发布"><img src="https://img.shields.io/badge/Release-macOS%20Arm64%20%C2%B7%20Windows%20x64-101c31?style=for-the-badge" alt="release platforms" /></a>
  <a href="#技术架构"><img src="https://img.shields.io/badge/Desktop-Go%201.23%20%C2%B7%20Wails%20v2-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go and Wails" /></a>
  <a href="#技术架构"><img src="https://img.shields.io/badge/UI-Vue%203%20%C2%B7%20xterm.js%20%C2%B7%20Monaco-42b883?style=for-the-badge&logo=vuedotjs&logoColor=white" alt="Vue 3 UI" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-f0c040?style=for-the-badge" alt="MIT License" /></a>
</p>

<p align="center">
  <a href="website/"><b>项目官网 / 文档站</b></a>
  &nbsp;·&nbsp;
  <a href="USAGE.md"><b>任务与 Shell 手册</b></a>
  &nbsp;·&nbsp;
  <a href="#快速开始"><b>快速开始</b></a>
  &nbsp;·&nbsp;
  <a href="#能力全景"><b>能力全景</b></a>
  &nbsp;·&nbsp;
  <a href="https://github.com/ZengLiangl/FlashShell/releases"><b>下载安装</b></a>
</p>

<p align="center">
  <img src="docs/screenshots/desktop-light.png" alt="FlashShell 运维指挥台首页" width="100%" />
</p>

---

## FlashShell 是什么

**FlashShell 是一个本地优先的桌面运维工作台。** 它以多会话 SSH / SFTP 终端为核心，把过去散落在终端、脚本、文件传输工具、容器面板和证书脚本里的操作，放回同一条工作流：

- **连接** — 多会话 SSH、本机 PTY、跳板链、SSH 隧道、连接导入与主机密钥信任。
- **执行** — YAML 任务流水线、可视化流水线编辑器、本地与远程步骤混排、重试、条件与失败策略。
- **排查** — 分屏、广播、实时监控、SFTP 面板、远程文件编辑、Docker 容器终端与日志、Nginx 证书检查与续期。
- **治理** — 凭据保险库、可选主密码与空闲锁定、MCP 接入、按主机 AI 策略、人工审批、调用审计与出站脱敏。

任务视图与 Shell 工作区各自保活，切换页面不会断开正在进行的流水线或终端会话。业务配置和全局数据分开保存，应用没有云端账号体系，凭据默认只留在本机。

> 官网：[website/](website/) · 经典字段说明：[USAGE.md](USAGE.md) · 发布页：[GitHub Releases](https://github.com/ZengLiangl/FlashShell/releases)

---

## 为什么是 FlashShell

| 常见割裂 | FlashShell 的做法 |
|:---|:---|
| 发布脚本在编辑器里，执行结果靠另一个终端，出问题再切 SSH 客户端 | 流水线与多会话终端在同一个窗口；失败后可直接从任务跳到对应主机排查 |
| 终端、SFTP、Docker、证书续期、监控各占一个工具 | 终端工作区内聚合同一台主机的文件、监控、容器、隧道与证书现场 |
| AI 助手要连生产机，只能交出宽权限 SSH 凭据 | MCP 接入使用 Scoped Token、IP 白名单、按主机策略、人工审批和可检索审计 |
| 脚本配置散落各处，生产密钥以明文躺在本机 | YAML 业务配置与环境变量中心分离；敏感字段由保险库统一加密并可按空闲锁定 |
| 桌面工具为了“原生”牺牲透明度 | Go + Wails + Vue 开源实现，MIT 许可；数据目录、执行日志与配置文件均可见 |

---

## 能力全景

| 域 | 已实现的能力 |
|:---|:---|
| **终端与会话** | SSH + 本机 PTY 多标签；最多 4 窗格并行分屏；命令广播；终端搜索、日志高亮、命令面板、历史与命令片段；会话软恢复；多窗口；xterm.js 配色与字体可调 |
| **SSH 连接** | 密码 / 密钥 / 全局账号模板；单跳与有序跳板链；每主机代理覆盖；SSH Agent 转发；旧设备兼容算法；启动命令；本地回显；Host Key 指纹确认、`known_hosts` 导入导出 |
| **连接迁移** | Xshell、FinalShell、OpenSSH config、PuTTY、MobaXterm、SecureCRT 会话导入；CSV 与 JSON 连接模板导入导出 |
| **SFTP 与文件** | 文件面板上传下载、拖拽、复制到另一侧、重命名、权限修改、目录创建；文件夹增量同步；压缩上传与断点/并发队列；内置 Monaco 编辑器与外置应用打开；打开后改动回传；扩展名关联 |
| **任务流水线** | `Project → SubProject → Command → Step` 四级结构；本地 `batch` 与远程 `remote` 混排；`retry`、`on_fail`、`when` 条件；`${KEY}` 变量；GUI 可视化编排与 YAML 同源；干跑；单 Command 执行；运行日志搜索、进度与失败定位 |
| **远程运维命令** | 内置上传、打包、`chdir`、备份、清理、JAR 检查、日志统计等专用远程命令；远程步骤支持停止与状态回传 |
| **监控与现场** | CPU / 内存 / 磁盘 / 进程 / 监听端口 / 系统信息；SSH 隧道与端口转发；Docker 容器列表、启停、重启、暂停、删除、日志跟随、容器终端、镜像与磁盘占用 |
| **Nginx 证书** | 自动盘点 `nginx -T` 实际引用的证书与到期时间；主机 `certbot` 续期；本机 ACME 客户端支持 HTTP-01 与 DNS-01（Cloudflare / 阿里云 DNS / DNSPod），远端零依赖签发并原地部署，执行 `nginx -t` 后重载。**全部操作由用户手动触发，不驻留后台定时器** |
| **MCP 与 AI 治理** | 将服务器、终端、文件、Docker、Nginx 等工具以 MCP 暴露给 AI 客户端；一键接入 Cursor 等客户端；Scoped Token（仅存 SHA-256）、可见主机范围、IP 白名单；每主机 `disabled / readonly / approval / allowlist / trusted` 策略；人工审批队列与超时拒绝；危险命令黑名单；审计查询、导出与脱敏 |
| **凭据安全** | AES-256-GCM 凭据保险库；数据密钥优先存系统钥匙串；主密码模式使用 Argon2id 包装密钥；空闲自动锁定并断开远程会话；锁屏遮罩与后端调用闸门；敏感库与出站白名单 |
| **桌面体验** | 浅色 / 暗色 / 跟随系统；主题色、字体、终端预设；可录制快捷键；HTTP / SOCKS 代理；应用内检查更新与下载；运行日志与前端异常上报；多平台构建脚本 |

### 可选模块，而不是默认打扰

- Docker、Nginx 证书、MCP 服务都在需要时启用；没有 Docker / Nginx 的主机不会平白增加请求。
- 证书检测与续期没有常驻 worker；Docker 指标只在面板可见时按需轮询，隐藏或断线后停止。
- MCP HTTP 通道默认仅监听回环地址或私网 CIDR，且实际工具调用仍受主机策略和审批约束。

---

## 一条典型工作流

```text
① 接入主机             ② 编排发布              ③ 一键执行
   机器配置 / 导入会话  →  可视化流水线 / YAML  →  本地构建 + 远程步骤 + 上传
                                                       │
④ 现场排查             ⑤ 日常巡检              ⑥ 受控 AI 协作
   分屏 / 广播 / SFTP  ←  Docker / 监控 / 隧道   →  审批队列 / 审计 / 脱敏
```

1. **接入**：在「设置 → 机器配置」添加主机，或导入现有客户端会话；首次连接确认 Host Key 指纹。
2. **编排**：用内置可视化编辑器组织项目、子项目、命令与步骤，保存后仍是可审阅、可版本化的 YAML。
3. **执行**：首页打开任务，实时查看 ANSI 输出、步骤进度；失败时查看远程失败上下文，或直接进入终端定位。
4. **排查**：在 Shell 工作区打开同一台主机，使用分屏、广播、SFTP、监控、隧道或 Docker 面板处理现场。
5. **巡检**：按需扫描 Nginx 证书、续期到期证书，或在监控里查看磁盘、进程与监听端口。
6. **协作**：需要 AI 客户端协助时启用 MCP，为它签发受限 Token，审阅高危操作，并在审计页回看每一次决策。

---

## 界面

首页是「运维指挥台」：顶部搜索同时支持主机名、IP、标签、项目名以及 `user@host:port` 快速连接；主区显示实时工作台概况、自动化流水线与常用主机；全部主机按分组折叠，标签可筛选。

<p align="center">
  <img src="docs/screenshots/desktop-dark.png" alt="FlashShell 深色主题" width="100%" />
</p>

- 浅色与深色两套界面共用语义令牌；终端配色独立可选。
- 左侧导航在首页、任务、终端与「审计 / 凭据」之间切换，任务与终端状态不会因切换而丢失。
- 动效只用于状态反馈和空间连续性，并遵循 `prefers-reduced-motion` 与 `prefers-reduced-transparency`。

---

## 快速开始

### 下载安装

前往 [GitHub Releases](https://github.com/ZengLiangl/FlashShell/releases) 获取当前版本：

| 平台 | 发布产物 | 说明 |
|:---|:---|:---|
| macOS Apple Silicon | `FlashShell-<version>-MacOS-Arm64.dmg` | 打开 DMG，将 FlashShell 拖入「应用程序」；CI 产物为 ad-hoc 签名 |
| Windows x64 | `FlashShell-<version>-Windows-Amd64.exe` | 下载后直接运行；Windows 使用无边框窗口与系统托盘行为 |

当前自动发布矩阵只包含以上两项。源码保留了 Linux 以及 macOS Intel 的构建路径，可按下文「从源码运行」自行构建对应产物。

### 第一次启动

1. 启动 FlashShell。首次运行若 `~/.flashshell/config.yaml` 不存在，会自动写入一份示例业务配置。
2. 在「设置 → 机器配置」添加主机并测试连接；也可以导入 Xshell / FinalShell / OpenSSH / PuTTY / MobaXterm / SecureCRT。
3. 在「环境变量」配置 `${WORKSPACE}` 等路径；在首页点击「编辑流水线」编排任务，或直接打开终端。
4. 如需 AI 客户端接入，在「设置 → MCP 接入」启用服务并签发 Token；日常在「审计 / 凭据」查看调用记录。

> 业务配置默认在 `~/.flashshell/config.yaml`，也可在顶部配置文件菜单中切换到其他 YAML 文件。可用 `FLASHSHELL_CONFIG_HOME` 覆盖数据目录（便于便携部署与隔离测试）。

---

## 从源码运行

**环境要求：** Go `1.23+`、Node.js `20`（LTS，CI 使用 20）、npm、[Wails CLI v2](https://wails.io/docs/gettingstarted/installation)。在 Linux 构建还需 GTK 3 与 WebKitGTK 开发包，详见 Wails 平台依赖说明。

```bash
# 1. 安装与 CI 一致的 Wails CLI
go install github.com/wailsapp/wails/v2/cmd/wails@v2.11.0

# 2. 获取源码与依赖
git clone https://github.com/ZengLiangl/FlashShell.git
cd FlashShell
(cd frontend && npm ci)
go mod download

# 3. 开发与构建
wails dev                       # 热重载开发
./dev-noreload.sh               # 改 Go 不自动重启、改前端仍 HMR
./dev-noreload.sh -front        # 只改前端，不重编后端
./dev-reload.sh                 # 手动刷新已运行的开发窗口
wails build                     # 产物在 build/bin/
./build.sh -r                   # 按上次配置打包（dist/、DMG 等，详见脚本 --help）
```

### 验证

```bash
go test ./...
go vet ./...

cd frontend
node --test src/utils/*.test.js  # 前端工具函数测试
npm run build                    # Vite 生产构建
```

### 独立浏览器预览（无需启动 Go 后端）

重构界面或在没有 Wails 环境时查看首页，可以使用内置的浏览器 mock：

```bash
cd frontend
VITE_WAILS_MOCK=1 npm run dev
# 打开 http://127.0.0.1:3000
```

预览脚本位于 [frontend/dev/mock-wails.js](frontend/dev/mock-wails.js)，只在设置 `VITE_WAILS_MOCK=1` 时注入，不会进入生产构建；它提供示例项目、主机、会话和只读状态，不执行真实 SSH 操作。

### 运行参数

| 参数 | 说明 |
|:---|:---|
| `-reg=desk` | 前台运行（默认） |
| `-reg=back` | 后台模式（类 Unix 下派生子进程；输出写入 `/tmp/FlashShell.out`、`/tmp/FlashShell.err`） |
| `--mcp-stdio` | 以 MCP stdio 服务运行（由 MCP 客户端启动，主入口见 `mcp/`） |

---

## 配置与数据目录

FlashShell 将「业务」与「本机」分开保存，互不覆盖：

| 路径 | 内容 |
|:---|:---|
| `~/.flashshell/config.yaml` | 默认业务配置：项目、子项目、命令、步骤；首次启动时生成示例 |
| `~/.flashshell/global_config.yaml` | 全局配置：机器清单、分组、账号模板、外观、代理、`workPaths`、MCP / SFTP / 终端偏好等 |
| `~/.flashshell/shortcuts.json`、`keymaps.json` | 应用快捷键与键位映射 |
| `~/.flashshell/known_hosts.json` | 受信任的 SSH Host Key 指纹库 |
| `~/.flashshell/shell_history.json`、`shell_command_history.json` | 连接历史与终端命令历史 |
| `~/.flashshell/port_forwards.json`、`shell_session_restore.json` | 端口转发配置与会话恢复快照 |
| `~/.flashshell/nginx_cert_state.json`、`nginx_cert_acme_state.json` | 证书盘点缓存与本地 ACME 状态（只含公开元数据与配置） |
| `~/.flashshell/logs/` | 按天滚动的应用运行日志 |
| `~/.flashshell/app_data.json` | 应用内数据（如轻量缓存、界面状态） |

> 敏感凭据不会以明文写入上述 YAML / JSON；它们由保险库加密保存，密钥材料优先交给系统钥匙串。

### 业务配置模型

```yaml
projects:
  - name: 生产发布
    description: 构建并发布订单服务
    workdir: ${WORKSPACE}/order-service
    subprojects:
      - name: 发布到生产
        description: 本地构建、上传并远程重启
        commands:
          - name: 发布
            type: remote
            machine: 生产网关
            steps:
              - cmd: "make build"
                # 对象写法可按需设置 when / retry / on_fail
              - cmd: "systemctl restart order-api"
```

`Step` 支持 `when` 条件、`retry` 重试次数与 `on_fail: abort | continue`；`machine` 引用全局机器配置中的名称。更完整的字段与示例见 [USAGE.md](USAGE.md)。

---

## 技术架构

```mermaid
flowchart LR
    subgraph UI["桌面前端 · frontend/"]
        Home["首页 / 任务 / 审计"]
        Shell["Shell 工作区"]
        Editor["Monaco / 流水线编辑器"]
    end

    subgraph Bridge["Wails v2 · app/"]
        Bind["Go API 绑定 + 事件"]
    end

    subgraph Core["本地引擎"]
        Machine["machine/ · SSH / SFTP / PTY / 步骤执行 / 监控"]
        Cmds["cmds/ · 远程专用命令"]
        MCP["mcp/ · MCP 服务 / 审批 / 审计"]
        Data["data/ · YAML 配置 / 会话 / 导入"]
        Vault["crypto/ · 保险库"]
    end

    Net["netproxy/ · HTTP / SOCKS 代理"]

    UI --> Bind
    Bind --> Machine
    Bind --> MCP
    Bind --> Data
    Machine --> Cmds
    Data --> Vault
    Machine --> Net
    MCP --> Machine
```

| 层 | 选型 | 职责 |
|:---|:---|:---|
| 桌面壳 | Go 1.23 · Wails v2.11 | 原生窗口、系统集成、Go 并发执行、前后端事件 |
| 前端 | Vue 3 · Vite · Element Plus · xterm.js 5 · Monaco Editor | 指挥台、任务视图、终端、编辑器、设置与审计界面 |
| 连接与文件 | `golang.org/x/crypto/ssh` · `pkg/sftp` · creack/pty · conpty | SSH、SFTP / SCP、本机 PTY、跳板与隧道 |
| 任务 | 自研步骤引擎 · YAML v3 · `cmds/` | 本地 / 远程步骤编排、条件、重试、上传与专用命令 |
| AI 接入 | MCP Go SDK · 本地 HTTP / stdio | 工具暴露、Scoped Token、策略决策、审批、审计与脱敏 |
| 凭据 | AES-256-GCM · Argon2id · OS Keychain | 字段加密、主密码包装、空闲锁定与系统钥匙串集成 |

---

## 项目结构

```text
FlashDock/
├── app/                  # Wails 暴露层：API、事件、菜单、更新、审计与各功能编排
├── crypto/               # 凭据保险库：AES-256-GCM、Argon2id、系统钥匙串与回落存储
├── data/                 # 配置、机器、分组、会话、导入导出、ACME 状态等持久化
├── define/               # 领域模型：Project / SubProject / Command / Step / Machine / Tunnel
├── machine/              # SSH、SFTP、PTY、隧道、监控、Docker、Nginx 证书、步骤执行
├── cmds/                 # 远程特殊命令：upload、tar、backup、purge、logstats 等
├── mcp/                  # MCP 协议服务、工具、策略、审批队列、审计与脱敏
├── netproxy/             # HTTP / SOCKS 代理拨号
├── frontend/             # Vue 3 桌面界面；dev/mock-wails.js 为可选浏览器预览
├── website/              # VitePress 官网与文档站
├── docs/                 # 设计记录、截图与内部报告
├── build/                # 图标与平台打包资源
├── main.go               # 应用入口、运行模式与 Wails 配置
├── build.sh              # 交互式多平台构建脚本
└── wails.json            # 应用名称、版本与前端构建配置
```

Go module 名仍为历史遗留的 `FlashDock`，产品名、数据目录与发布产物统一为 **FlashShell**。

---

## 平台与发布

- **自动发布**：推送 `v*` tag 触发 [.github/workflows/release.yml](.github/workflows/release.yml)，构建 macOS Arm64 DMG 与 Windows Amd64 EXE，并自动生成 Release Notes。
- **本机构建**：`./build.sh --os darwin|windows|linux|all` 可构建对应目标；Linux 和 macOS Intel 的 CI 矩阵项目前是注释状态，需要时可在 workflow 中恢复。
- **版本来源**：运行时版本由 `wails.json` 的 `info.productVersion` 与 `app.Version` 注入；当前仓库版本见 [wails.json](wails.json)。
- **日志排障**：全局日志在 `~/.flashshell/logs/`；后台模式 stdout / stderr 在 `/tmp/FlashShell.out`、`/tmp/FlashShell.err`。

---

## 文档

| 文档 | 说明 |
|:---|:---|
| [website/](website/) | VitePress 官网：落地页、安装、快速开始、功能说明与常见问题 |
| [website/README.md](website/README.md) | 官网本地开发与构建方式 |
| [USAGE.md](USAGE.md) | 经典使用手册：YAML 字段、任务执行模型、快捷键、配置示例 |
| [docs/nginx-cert-renewal-design.md](docs/nginx-cert-renewal-design.md) | Nginx 证书盘点、续期与本地 ACME 设计 |
| [docs/docker-management-replica-report.md](docs/docker-management-replica-report.md) | Docker 管理面板的数据采集、轮询与交互设计 |
| [docs/memory-optimization.md](docs/memory-optimization.md) | 内存与启动性能优化说明 |

---

## 许可证

[MIT License](LICENSE) — 可自由使用、修改与分发。

<p align="center">
  <sub><b>FlashShell</b> — 终端是起点，不是全部。把现场留在同一个窗口里。</sub>
</p>
