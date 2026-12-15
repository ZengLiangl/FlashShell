# FlashDock Docker 管理复刻报告 v2

- 日期：2026-12-15
- 依据：用户提供的终端界面截图（1552×680，仅一张静态图）
- 范围：把截图中的 Docker 管理界面复刻到 FlashDock 终端工作区。本报告负责拆解、落位、数据与交互设计，不含实现代码。
- 结论：**可行性高，建议先做只读容器管理，再补操作与日志，镜像/占用放最后。** 现有 `ShellAuxManager` 已具备独立于终端 PTY 的 SSH 执行通道，可直接跑 `docker` CLI；主要风险在采集格式、权限/daemon 状态、操作安全和日志流回收，不在界面。

> 截图只覆盖一个正常状态（Docker 可用、容器页签激活、全部项目、全部状态）。菜单、未展开页签、空态、失败态、hover 样式均不可见，下文对这类内容标注「推断」。

**v2 相对 v1 的优化**

1. 数据接口由「一次大快照」拆成按页签懒加载，首屏只拉容器，镜像/占用打开时才采。
2. 采集避开对 `docker ps --format '{{json .}}'` 的版本依赖，也避开解析 `Labels`/`Ports` 人读字符串；结构化字段统一从 `docker inspect` 取。
3. 明确字段精度：镜像/磁盘/内存的展示优先用 Docker 原文，字节数只作近似排序值，不再承诺精确。
4. 轮询改成「固定 5 秒 tick，在途跳过」，并补充按机器/按页签缓存、先展示缓存再后台刷新。
5. `docker stats` 与 inspect 并行采集；stats 失败只降级指标，不拖垮列表；运行时长用远端时钟计算。
6. 降低操作摩擦：启动/重启/暂停/继续直接执行，只有停止和删除需要确认。
7. 日志打开先一次性读 tail=200，用户显式开启「跟随」才建立持续流；同一接口用 `follow` 参数区分，避免打开弹窗就长期占用远端日志流。
8. 范围纠正为 P0 容器只读、P1 操作/日志、P2 镜像/占用，并补自动测试与退出条件。

---

## 0. 关键决策

| 决策 | 选择 | 理由 |
|---|---|---|
| 界面落位 | 终端工作区的主区独立视图，不是左侧监控栏 | 6 列表格需要宽度；打开时终端会话保活 |
| 数据通道 | SSH 上执行 `docker` CLI | 复用现有辅助连接，不新增 Docker SDK / socket 依赖 |
| 数据组织 | 按页签拆分接口、按需加载 | 容器首屏不被镜像、磁盘采集拖慢 |
| 容器字段 | `docker inspect` 结构化数据 + `docker stats` 指标 | 避免解析 Labels、Ports、中文时长的显示字符串 |
| 轮询 | 5 秒固定 tick，在途跳过，隐藏/断线即停 | 语义清晰，不重叠，不偷跑后台请求 |
| 操作确认 | 启动/重启/暂停/继续直接执行；停止/删除确认 | 常用动作零额外点击，高风险动作保留确认 |
| 日志 | 首屏一次性读取 + 显式开启跟随；单条流 + 客户端有界缓冲 | 避免打开弹窗即长期占用 `docker logs -f`，同时保持跟随无重复 |
| v1 范围外 | 创建容器、Compose、网络/卷管理、Docker socket 直连、Podman | 控制复杂度，先把查询与常用操作做稳 |

截图里的一级 `文件`、`命令 (0)` 是原产品的导航；FlashDock 已有文件面板、命令面板和终端，不重复造。顶部命令输入栏同理，直接用现有终端。

---

## 1. 截图内容拆解

### 1.1 区域划分

1. **命令输入栏**：输入框提示「命令输入（回车发送，↑↓ 翻历史，Ctrl+滚轮缩放字号，支持选中自动 Ctrl+C 复制）」，右侧「发送 / 历史 / 查找 / 清屏 / 重连」。
2. **页签栏**：
   - `文件`、`命令 (0)`、`Docker`；Docker 前有绿色状态点，为当前入口。
   - Docker 下是二级页签 `容器 (8/8)`（选中，黄色描边）、`镜像 (11)`、`占用`。
3. **Docker 工具条 + 容器表**：
   - 工具条：`全部状态`、`全部项目`、搜索框「过滤容器/镜像/端口...」、`5s`、`刷新`。
   - 表头：`容器`、`镜像`、`CPU / 内存`、`端口`、`运行`、`操作`。

这是占据主区的工作区页面，不是侧栏工具页；因此落位选择见第 2 节。

### 1.2 容器表逐行转录

| 容器 | 项目 / 目录 | 镜像 | CPU / 内存 | 端口 | 运行 | 操作 |
|---|---|---|---|---|---|---|
| n8n | docker · `/root/docker` | `n8n:2.30.6` | 0.08% · 353.6MiB | — | 7周 | 终端 日志 重启 … |
| rocket_linux | docker · `/root/docker` | `rocket-linux:latest` | 0.37% · 214MiB | — | 4周 | 终端 日志 重启 … |
| teye_watch | docker · `/root/docker` | `sha256:3e6ef24e3a...` | 0.12% · 20.8MiB | — | 5天 | 终端 日志 重启 … |
| mongodb | root · `/root` | `mongodb-community-server:8...` | 0.46% · 556.4MiB | 27017→27017 | 7周 | 终端 日志 重启 … |
| nginx-ui | root · `/root` | `nginx-ui-fp:1.31.1` | 0.16% · 238.1MiB | 80→80, 443... | 41时 | 终端 日志 重启 … |
| redis | root · `/root`（裁切） | `redis:8` | 0.35% · 24.44MiB | 6379→6379 | 7周 | 终端 日志 重启 … |

表头为 8/8 但截图只看到 6 行，说明有 2 行在视口外。行首绿点、项目徽标、目录、两行 CPU/内存、端口箭头、相对运行时长、文字操作按钮 + 更多菜单是复刻的关键形态。

### 1.3 元素语义

| 元素 | 截图表现 | 复刻语义 | 确认度 |
|---|---|---|---|
| 容器计数 | `容器 (8/8)` | 运行中 / 总数；筛选不改变它 | 中 |
| 镜像计数 | `镜像 (11)` | 本地镜像总数 | 高 |
| 项目徽标 | `docker` / `root` | Docker Compose 项目名；无 Compose 标签时显示「—」 | 中 |
| 目录 | `/root/docker`、`/root` | Compose `working_dir` 标签 | 中 |
| 镜像 | 完整 tag 或截断的 sha256 | 镜像引用，截断时 tooltip 给全 | 高 |
| CPU / 内存 | 橙色 CPU、下一行内存；MiB | `docker stats` 的 CPU 百分比与内存用量 | 高 |
| 端口 | `27017→27017`、`80→80, 443...` | 宿主端口 → 容器端口；多值省略可展开 | 高 |
| 运行 | `7周` / `5天` / `41时` | 运行中容器启动至今，中文单位；停止容器不显示时长 | 高 |
| 状态点 | 行首绿点 | 运行状态；非运行态需区分颜色与提示 | 中 |
| 命令 (0) | 数字 0 | 很可能是命令历史条数，与 Docker 无关 | 低 |
| 占用 | 未展开 | 预计为 Docker 磁盘占用（镜像/容器/卷/缓存） | 低 |
| 刷新 `5s` | 下拉样式 | 自动刷新间隔 | 高 |
| 搜索 | 占位明确规定范围 | 只匹配容器/镜像/端口 | 高 |
| 更多菜单 | `…` | 菜单不可见；推断为启动/停止/暂停/删除/检查 | 低 |

---

## 2. 现状对照与落位

### 2.1 FlashDock 已有能力

- 主工作区：`frontend/src/views/ShellWorkspace.vue`，左侧监控/文件栏 + 会话页签 + 终端主区。
- 监控栏 `ShellMonitorPanel.vue` 只有 **概览 / 磁盘 / 进程 / 端口**，无 Docker。
- `machine/shell_aux.go` 的 `ShellAuxManager` 有独立 SSH 辅助连接，`Exec` / `ExecBash` 每次新建 SSH session，可安全承接 Docker 查询。`app.App.GetShellMonitor` 是现成的 Wails 接口范式。
- 仓库内 Docker 相关只有 MCP 部署脚本的 `docker compose up -d` 和命令识别里的 `docker` 前缀；**没有 Docker 类型、接口、界面、测试**。
- `docs/netcatty-to-flashshell-sync.md` 已把 Docker/systemd 监控列为 P1，并要求做成交互面板。

### 2.2 差距清单

| 能力 | 现状 | 新增内容 |
|---|---|---|
| 容器只读列表 | 无 | 类型、采集解析、Wails 接口、主区视图 |
| 容器操作 | 无 | 白名单动作、超时、确认策略 |
| 容器日志 | 无 | 流式接口、事件推送、取消与缓冲 |
| 容器终端 | 无 | 复用新会话流程并传入进入命令 |
| 镜像/占用 | 无 | 懒加载接口与页签 |
| Docker 状态 | 无 | 未安装/daemon 不可用/无权限/超时分支 |

### 2.3 落位建议

**放在终端工作区主区，作为与终端并列的 Docker 视图。**

- 在会话页签栏右侧增加 Docker 入口，只在「活动会话为远端且已连接」时可用；本地终端首版禁用并说明。
- 主区在「终端 | Docker」间切换。切换不关闭 PTY、不改变分屏状态；切回终端保持原内容。
- Docker 视图绑定**活动机器的配置名**，不是会话 ID（同一机器可能有多个会话，监控侧已经踩过这个坑）。切换会话时更新机器上下文。
- 顶部显示机器名 + `容器 / 镜像 / 占用` 二级页签。P0 只显示 `容器`，P2 再把另外两个页签接上，避免空壳。
- 机器断开或辅助连接不可用时立即停轮询并显示空态；重连后恢复。退出 Docker 视图或应用窗口隐藏时也停止轮询。

---

## 3. 复刻范围

### P0：容器只读（先交付）

- Docker 入口、主区视图、容器页签。
- 容器采集：名称、项目/目录、镜像、CPU、内存、端口、运行时长、状态。
- 状态筛选、项目筛选、搜索、5 秒刷新（可调）、手动刷新。
- 首屏骨架、空容器、筛选无结果、Docker 不可用、无权限、超时、缓存过期提示。
- 容器计数 `运行中/总数` 与已有缓存。

### P1：操作、日志、终端

- 启动、重启、暂停、继续、停止、删除（仅停止的容器）。
- 日志弹窗：tail=200、跟随开关、复制、时间戳。
- 「终端」进入容器 shell。
- 操作忙态、错误回显、成功后刷新；日志关闭即停止远端进程。

### P2：镜像与占用

- 镜像页签：仓库、tag、ID、大小、创建时间、使用中的容器。
- 占用页签：镜像/容器/卷/构建缓存的总量、活跃量、占用、可回收。
- 清理入口如需要，单独确认并单独评审；不进入 P0/P1。

### v1 明确不做

- 创建/运行容器、编辑 Compose、`compose up/down`、拉取/推送镜像、网络和卷管理。
- Docker API / Unix socket 直连；统一走 SSH + docker CLI。
- Docker context 切换、远程 Docker host、rootless 特殊配置、Podman。
- 每台非活动机器后台轮询。

---

## 4. 数据契约

类型放在 `define/shell_docker.go`，接口挂在 `app.App`，前端只调用生成的 `wailsjs/go/app/App`。不要手改生成文件。

```go
type ShellDockerPort struct {
    HostIP        string `json:"hostIp"`
    HostPort      int    `json:"hostPort"`
    ContainerPort int    `json:"containerPort"`
    Protocol      string `json:"protocol"`
}

type ShellDockerContainer struct {
    ID             string            `json:"id"`        // 完整 ID
    Name           string            `json:"name"`
    Image          string            `json:"image"`     // Config.Image，如 n8n:2.30.6
    ImageID        string            `json:"imageId"`   // sha256:...
    State          string            `json:"state"`     // running/exited/created/paused/restarting/dead
    Health         string            `json:"health,omitempty"`
    Project        string            `json:"project,omitempty"`
    WorkDir        string            `json:"workDir,omitempty"`
    CPUPercent     float64           `json:"cpuPercent"`
    MemUsageText   string            `json:"memUsageText"` // 例：353.6MiB（展示用）
    MemUsedBytes   uint64            `json:"memUsedBytes"` // 近似换算，仅排序/比较
    MemPercent     float64           `json:"memPercent"`
    Ports          []ShellDockerPort `json:"ports"`        // 仅已发布端口
    UptimeSec      int64             `json:"uptimeSec"`    // 非运行态为 0
}

type ShellDockerImage struct {
    ID           string   `json:"id"`
    Repository   string   `json:"repository"`
    Tag          string   `json:"tag"`
    SizeText     string   `json:"sizeText"`     // Docker 原文，如 1.2GB
    SizeBytes    uint64   `json:"sizeBytes"`    // 近似值，仅排序
    CreatedText  string   `json:"createdText"`  // 展示原文
    InUse        bool     `json:"inUse"`
    Containers   []string `json:"containers"`   // 使用它的容器名
}

type ShellDockerDiskRow struct {
    Type             string `json:"type"` // images/containers/volumes/buildCache
    TotalCount       int    `json:"totalCount"`
    ActiveCount      int    `json:"activeCount"`
    SizeText         string `json:"sizeText"`
    ReclaimableText  string `json:"reclaimableText"`
    SizeBytes        uint64 `json:"sizeBytes"` // 近似
    ReclaimBytes     uint64 `json:"reclaimBytes"` // 近似
}
```

每个查询结果统一带 `Available bool`、`Error string`、`Warning string`、`UpdatedAt int64`。`Warning` 用于「列表正常、CPU/内存采样失败」这类部分成功，不能把可用的行清空。结果不包含展示无关的远端字段。

**精度约定（重要）**

- `docker images`、`docker system df`、`docker stats` 输出的 size 都是带单位的人读字符串，且镜像用十进制 MB、stats 用二进制 MiB。**界面展示原文，解析出的字节数只用于排序，不反推展示。**
- CPU 是数值，前端固定两位小数显示为百分比；解析失败显示「—」。
- 内存从 `docker stats` 的 `MemUsage` 拆出使用值原文（如 `353.6MiB`）展示，字节数近似解析。
- 运行时长由远端 `StartedAt` 与**远端当前时间**计算，避免本机时钟偏差。非运行容器 `UptimeSec=0`，界面显示本地化的状态而不是 0 秒。
- 未知状态原样保留，筛选「全部状态」时仍显示，不能被静默丢弃。

**Wails 方法**

| 方法 | 用途 |
|---|---|
| `GetShellDockerContainers(machineName string)` | P0 唯一需要的读取接口，返回容器 + 统计 + 可用性 |
| `GetShellDockerImages(machineName string)` | P2，打开镜像页签才调用 |
| `GetShellDockerDiskUsage(machineName string)` | P2，打开占用页签才调用 |
| `ShellDockerAction(machineName, containerID, action string) error` | `start/stop/restart/pause/unpause/remove` 白名单 |
| `StartContainerLogs(machineName, containerID string, opts ShellDockerLogOptions) (streamID string, error)` | 建立日志流；opts 含 `tail/timestamps/follow` |
| `StopContainerLogs(streamID string) error` | 关闭弹窗/断开时结束远端 `docker logs` |
| `OpenContainerTerminal(machineName, containerID string) error` | 复用新会话流程并传入进入命令（推断，见 6.3） |

事件用现有 `域:动作` 约定：`docker:logs`、`docker:logs-end`，负载带 `streamId`。**不提供单独的一次性日志接口**，首屏（`follow=false`）与跟随（`follow=true`）都走同一接口。

---

## 5. 后端采集与运行

### 5.1 容器采集：结构化优先

通过 `a.getShellAux(machineName)`，用一次 `ExecBash` 提交采集脚本，SSH 往返最少：

1. **探测**：`command -v docker`、`docker version --format '{{.Server.Version}}'`；同时取远端 `date +%s`。区分未安装、daemon 未运行、无 socket 权限。探测成功结果按连接缓存，重连或出错时再探测。
2. **容器列表**：`docker ps -a --no-trunc --format '{{.ID}}'` 取得全部容器及默认顺序（ID 是安全字符集）。
3. **结构化字段**：对这批 ID 执行批量 `docker inspect`，只输出需要的字段，避免把 Env 等大字段每个周期都传回来；ID 很多时分批，避免命令行长度超限。模板示意：

   ```text
   docker inspect --format '{{.Id}}\t{{.Name}}\t{{.Config.Image}}\t{{.Image}}\t{{.State.Status}}\t{{.State.StartedAt}}\t{{if .State.Health}}{{.State.Health.Status}}{{end}}\t{{json .Config.Labels}}\t{{json .NetworkSettings.Ports}}' <ids...>
   ```

   - `Name` 去掉前导 `/`；Compose 项目与目录从 `Config.Labels` 的 `com.docker.compose.project`、`com.docker.compose.project.working_dir` 取；标签值用 JSON 解析，不再按逗号切分。
   - 端口从 `NetworkSettings.Ports` 取，只保留有宿主端口的映射；IPv4/IPv6 均保留。不要再解析 `docker ps` 的 `.Ports` 字符串。
4. **指标**：仅对运行中容器执行 `docker stats --no-stream --no-trunc --format '{{.ID}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}'`。tab 分隔输出不依赖 `--format json`，容器 ID 中不含 tab。
5. **并行**：`docker stats` 最慢，拿到运行中 ID 后先放到后台；同时完成 inspect 与远端时间计算；最后等待并收集 stats。整体耗时约等于 `max(stats, inspect)`。
6. **失败隔离**：inspect 或 ps 失败 → 列表失败；只有一个容器 inspect 失败 → 该容器仍可保留最小字段或跳过并在 warning 说明；stats 失败 → 全部行保留、指标显示「—」+ warning。stats 没返回的容器保留原值或「—」，不能消失。
7. 无运行中容器时跳过 stats。

镜像与占用只在对应页签打开时才采：

- 镜像：`docker images --no-trunc --format '{{.ID}}\t{{.Repository}}\t{{.Tag}}\t{{.Size}}\t{{.CreatedAt}}'`。同一 ID 多 tag 时按 ID 归并使用关系，但表格按镜像行展示；`<none>` 按 Docker 原文处理。
- 占用：`docker system df --format '{{.Type}}\t{{.TotalCount}}\t{{.Active}}\t{{.Size}}\t{{.Reclaimable}}'`，把 `Type` 映射为镜像/容器/卷/构建缓存。
- 这两个命令失败只影响各自页签，不影响容器页；占用页签的清理后刷新范围见 5.2。

> 采用 `docker inspect` + 制表符模板，而不是 `docker ps --format '{{json .}}'`：后者的 JSON 支持依赖较新 CLI，且 `.Labels` 是逗号拼接字符串、`.Ports` 是展示字符串，遇到标签值含逗号或新端口格式就会解析错误。

### 5.2 按页签懒加载与缓存

- `GetShellDockerContainers` 只采容器，不阻塞在镜像和磁盘上；镜像/占用只有在用户打开对应页签后才调用。
- 缓存键：`机器配置名 + 页签`。再次进入 Docker 视图先渲染缓存，再后台刷新；缓存超过 30 秒时在数据上标「刷新中」，不清空表格。
- 页面隐藏、视图切走、机器断开时停止对应计时器；切回立即刷一次。新会话接手机器但机器相同可复用缓存，机器不同不得显示旧机器的数据。
- 页签计数 `容器 (x/y)` 随容器数据更新；`镜像 (n)` 在镜像接口首次返回后出现。不要为了首屏显示镜像数量而阻塞容器页。
- 镜像使用关系从当前容器列表的 `ImageID` 反查；容器列表未加载时镜像页签需先补一份轻量容器 ID/镜像 ID 映射，不要把「未加载」误显示为「无容器使用」。
- 动作成功后只失效对应机器的容器缓存；镜像清理/删除后同时失效镜像和占用缓存。

### 5.3 轮询调度

- 容器页 5 秒固定 tick：启动即补一次，之后每 5 秒触发；**如果上次请求仍在途，本次 tick 直接跳过**，不排队、不并发。用户看到的是「最多 5 秒一次采样」，不是「上次完成后等 5 秒」的漂移节奏。
- 镜像/占用页 15 秒 tick；同样在途跳过。
- 失败退避：连续失败后 5 → 10 → 20 → 30 秒，成功恢复 5 秒；手动刷新立即解除退避。连续失败时显示「数据可能已过期」+ 上次成功时间，已有行保持可见。
- 读请求硬超时 8 秒。若 SSH 辅助连接缺失或断开，不发请求，直接展示连接态空态。
- 后端按 `machine + section` 做请求合并：同一时刻只允许一个真实采集，重复调用复用进行中的结果或返回上一次快照；Wails 调用不阻塞 UI 线程。
- 视图隐藏/窗口不可见/机器未连接时取消或忽略响应；旧机器的迟到响应不得写进新机器的缓存（用连接代际或请求序号校验）。

### 5.4 状态与错误映射

| 远端情况 | 界面 |
|---|---|
| 未安装 docker | 空态「目标机器未安装 Docker」 |
| daemon 未启动 | 空态 + 启动 daemon 的提示；Docker 入口状态点置灰/红 |
| 当前用户无 socket 权限 | 明确提示加入 `docker` 组并重新登录；不静默 sudo |
| 正常但无容器 | 空容器态；筛选/搜索仍可用 |
| 筛选无结果 | 与无容器分开显示「没有匹配的容器」+ 清空筛选 |
| stats 部分失败 | 行可见、指标「—」、warning 条；不显示全页失败 |
| 采集超时/SSH 断开 | 旧数据 + 过期提示；重连恢复 |
| 单字段解析失败 | 该字段「—」，该行和其他行保留 |

后端错误文案为可读中文，前端按错误语义分支；不要只显示空数组。

### 5.5 动作与安全

- `action` 在 Go 侧经白名单 map 转为固定 argv；容器 ID 用 `^[a-f0-9]{12,64}$` 校验；**任何容器名、镜像名、项目名都不进入 shell 拼接**。
- 确认策略：启动 / 重启 / 暂停 / 继续立即执行，按钮进入忙态并禁用整行；停止 / 删除先确认（含容器名）；删除只对已停止容器开放，不提供运行中 force 删除。截图的主操作「重启」不弹窗。
- 同一机器同时只允许一个变更动作；动作期间不阻塞只读轮询，但成功后必须立即刷新。动作超时 30 秒（stop/restart 默认可能等 10 秒），超时提示「结果待刷新」，再拉一次快照判定。
- 动作错误展示 Docker stderr 的关键内容；不能用「操作成功」掩盖失败。
- 日志与容器数据都是远端不可信文本：展示用文本插值，不 `v-html`；日志优先纯文本并剥离控制字符，若要保留 ANSI 颜色，复用现有 `ansi-to-html` 并开启转义。
- 同一台机器上同时有终端、监控和 Docker 轮询，`ShellAuxManager` 每次执行各开 session；避免高频请求堆积，前端停表逻辑和后端超时都要兜底。

### 5.6 日志流与容器终端

- 日志打开先调用 `StartContainerLogs(tail=200, follow=false)` 一次性读取，**不默认跟随**；用户显式打开「跟随」后才用 `tail=0, follow=true` 从当前时刻续流，避免打开弹窗就长期占用远端 `docker logs -f`。前端只保留一个有界缓冲（当前实现 5000 行），超出后丢弃最旧内容。关闭跟随/弹窗时调用 `StopContainerLogs`。
- 后端逐行推送日志（当前实现未做 80–100ms 合批）；关闭弹窗、切换容器、窗口隐藏、机器断开时结束 session。远端 wrapper 通过 **stdin EOF watchdog** 杀掉 `docker logs`，不依赖 SSH `session.Close` 向远端发信号（实测仅 Close 会在远端留下 `docker logs -f` 进程）。关闭后必须确认远端没有遗留 `docker logs -f`。
- 日志首屏/跟随不依赖轮询；不要用 5 秒 `docker logs --tail 200` 模拟。
- `终端`：复用现有新会话池，不另造 PTY。若现有 `ConnectShell` 不支持初始命令，给新会话流程补一个受控的 `initialCommand` 入口（或由 `OpenContainerTerminal` 内部完成），会话 ready 后再执行：
  `docker exec -it <容器ID> sh -c 'if command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi'`
  容器无 shell 时保留终端并显示 Docker 报错，不自动关页签。新页签按现有会话恢复/关闭语义处理，不把 `docker exec` 命令写入持久化历史。
- 终端入口需要接入现有会话池与页签列表；这是 P1 的集成风险点，不能只在 Docker 面板里自己开一个 xterm。

---

## 6. 前端交互规格

### 6.1 组件与状态归属

- P0：`ShellDockerPanel.vue`（页签、工具条、轮询、缓存）+ `DockerContainerTable.vue`；纯函数放 `frontend/src/utils/dockerFormat.js`（时长、筛选、字节解析、端口文本）并写 `node:test` 单测。
- P1：`DockerLogDialog.vue`；P2：`DockerImageTable.vue`、`DockerDiskUsage.vue`。避免一开始拆成过多小组件。
- Docker 视图只接收 `machineName / connected` 等属性，数据调用与缓存在自己模块内完成；不把 Docker 数据塞进全局 store。
- P0 只显示 `容器` 页签；P2 才增加 `镜像`、`占用`。入口放在会话页签栏主区 chrome 旁，活动会话为本地或未连接时禁用并给 tooltip。
- 终端页签和 Docker 视图互不销毁；Docker 视图不改变分屏、命令广播、撰写栏等状态。

### 6.2 容器页签

- 工具条：状态、项目、搜索、刷新间隔、刷新。搜索 120ms 防抖。
- 状态选项：全部状态、运行中、已停止（`exited`/`dead`）、已暂停、已创建、重启中。健康状态（healthy/unhealthy）显示在行内提示，不混进状态下拉；未知 `State` 在全部状态中可见。
- 项目选项去重排序，另有「未归属项目」收纳无标签容器；筛选条件按机器记忆。
- 搜索匹配容器名、容器 ID 前缀、镜像引用、宿主/容器端口；不匹配项目、目录，保持截图占位文案的承诺。与下拉取交集。
- 计数用服务端全量的运行中/总数，不随筛选变化；筛选生效时另外显示「已筛选 N 条」，不改变截图里的列结构。
- 行：名称 + 状态点 + 项目徽标 + 目录；CPU 上、内存下；多端口省略并在 tooltip/展开中给全；运行列用中文时长，停止容器显示本地化状态而非时长。状态点必须有 `title`/`aria-label`。
- 第一次进入显示骨架；有缓存则先出旧行，上方细小「刷新中」；错误时不清空旧行。
- 刷新选项 `1 / 2 / 5 / 10 / 30 秒 / 手动`，默认 5 秒；手动刷新只禁用自身并显示旋转，不锁整页。选「手动」时不启动 tick。
- 操作按钮：当前行忙碌时禁用并 loading；`重启` 开始后容器可能短暂从列表消失，下一次成功快照再校正，不把瞬时空列表当失败。停止/删除的确认弹窗必须包含容器名和动作后果。
- 更多菜单按状态给最小项：运行中 → 停止、暂停、重启；已停止/已创建 → 启动；已暂停 → 继续、停止；删除只在已停止时出现。不展示当前状态不支持的项。
- 日志打开弹窗：默认一次性读 200 行，不自动跟随；用户点「跟随」后再建立持续流。关闭/切走窗口即停流；弹窗内「复制全部」复制当前缓冲区，不重新请求。

### 6.3 镜像、占用、终端

- 镜像表：仓库、tag、短 ID、大小原文、创建时间原文、使用中容器；被使用的镜像删除入口禁用并说明。若截图没有操作列，P2 先只读，清理单独评审。
- 占用表：类型、总数、活跃数、占用原文、可回收原文；顶部总计；数值不精准换算成另一种单位展示。清理若做，必须确认并同时刷新占用与镜像缓存。
- 三个页签各自有骨架/空态/错误态；切换页签停掉旧页签 tick、立即拉新页签（镜像/占用可用 30 秒缓存）。
- 终端入口打开的新会话成功后切到终端页签；失败提示留在 Docker 视图，不弹空白终端。

### 6.4 视觉与响应式

- 使用现有深色主题变量和按钮/弹窗规范，不把截图的近似色写死。截图没有 hover、焦点、禁用态，按现有设计体系补齐。
- 数字使用 `font-variant-numeric: tabular-nums`，列宽固定，避免刷新时抖动；表头在滚动容器内吸顶。
- 表头与单元格文字不换行，长镜像/目录截断并提供 tooltip；目录可省略中间部分。
- 小于约 1100px 优先横向滚动表格而不是压缩六列；小于 900px 可切卡片行，但必须保留容器、镜像、CPU/内存、端口、运行、操作六类信息，不能把操作藏到不可达。
- 所有纯图标按钮、状态点、`…` 菜单有键盘可达和可读标签。

---

## 7. 实施、测试与验收

### 7.1 拆分（每步可独立合并）

1. **后端类型与解析**：`define/shell_docker.go`、`machine/shell_docker.go` + 单元测试；先只读 `GetShellDockerContainers`。
2. **P0 界面**：入口、主视图、容器表、筛选、轮询、缓存、各错误态；接真实接口。
3. **P1 动作/日志/终端**：动作白名单、确认、日志流、会话初始命令、资源回收。
4. **P2 镜像/占用**：懒加载接口与页签。
5. **回归与性能**：终端/监控/分屏/重连不受影响，验证轮询不重叠和日志进程回收。

预计改动文件：`define/shell_docker.go`、`machine/shell_docker.go`（及测试）、`app` 侧新方法、`ShellWorkspace.vue` / `ShellTerminalTabs.vue`（入口与主区切换）、`components/shell/ShellDockerPanel.vue` 等、`utils/dockerFormat.js`（及测试）。Wails 绑定通过 `wails dev` / `wails build` 重新生成。

### 7.2 自动测试

- **Go 单测**（建议新增 `machine/shell_docker_test.go`）：CPU/内存/字节解析；inspect JSON（Compose、非 Compose、无端口、IPv6、停止容器、空 StartedAt、含逗号的标签值）；远程时间换算 uptime；动作白名单与 ID 校验；错误映射。fixtures 用录制的 CLI 输出，不依赖真实 Docker。
- **前端单测**（`node --test frontend/src/utils/dockerFormat.test.js`）：筛选组合、计数、搜索、时长中文格式、端口拼接、截断边界、空态/无匹配判定。
- **后端完整测试**：`go test ./...`（Makefile 已定义 `make test`）；前端构建 `cd frontend && npm run build`。
- **手工/联调矩阵**：无 Docker、daemon 停止、无 socket 权限、0/1/8/20+ 容器、Compose/非 Compose、运行/停止/暂停、语言/特殊字符容器名、IPv6 端口、长名称。20+ 容器时观察 stats 等最重路径是否按预期跳过 tick。

### 7.3 验收清单

- [ ] 活动远端会话可进入 Docker 视图；终端 PTY、分屏和会话在切换期间保持存活。
- [ ] Docker 未安装、daemon 未运行、无权限、SSH 断开四种情况有可操作文案；恢复连接后能自愈。
- [ ] 5 秒 tick 不重叠；页面隐藏/视图切走/机器断开无请求；镜像/占用只在打开页签后请求。
- [ ] 容器行字段完整，缺失字段显示「—」不丢行；筛选/搜索后计数和空态语义明确。
- [ ] stats 失败时容器行仍在；inspect 失败时给出错误而不是空列表；旧缓存失败时保留并标过期。
- [ ] 启动/重启/暂停/继续直接执行；停止/删除有确认；删除仅用于已停止容器；动作后刷新。
- [ ] 日志弹窗首屏/跟随/暂停/关闭正确，关闭后无残留 `docker logs -f`。
- [ ] 终端进入容器 shell，bash 不存在回退 sh，失败可见；不破坏现有会话恢复策略。
- [ ] 非 Compose、截断镜像、多端口、IPv6、中文/特殊字符名称、超长名称均不破版、不注入。
- [ ] 1600px 下信息结构匹配截图；1280px 可用；窄屏不遮挡、不丢操作。
- [ ] 新增测试通过，构建通过，Wails 绑定已更新。

### 7.4 需真实环境验证

- 目标主机 Docker CLI 版本和 `docker inspect --format` 可用性；老版本（如 1.13/18.x）上模板与字段的兼容性。
- 无 root 用户的 docker 组权限和 PATH；非交互 SSH shell 是否需要登录 shell 才能找到 docker。
- 20+ 运行容器时 `docker stats --no-stream` 的耗时是否让 5 秒 tick 频繁跳过；若跳过太多，再调大间隔而不是叠加并发。
- 断开 SSH 后远端 `docker logs -f` 是否随 session 关闭退出；必要时用启动包裹命令记录 PID 并回收。

---

## 8. 待确认项（均不阻塞先做 P0）

| # | 问题 | 默认方案 |
|---|---|---|
| 1 | 徽标是 Compose 项目名还是容器用户？目录是 working_dir 还是挂载？ | Compose project + working_dir；无标签「—」。UI 只展示，不写死数据来源 |
| 2 | `容器 (8/8)` 是运行中/总数还是筛选后/总数？ | 运行中/总数，不随筛选变化 |
| 3 | `…` 的具体菜单项和确认级别？ | 按 6.2 的状态菜单；停止/删除确认，其余直接执行 |
| 4 | 镜像/占用具体列及是否要清理？ | 只读，按 6.3；清理不作为 P2 默认项 |
| 5 | 终端按钮是新会话页签还是内嵌终端？ | 新会话页签进入容器；不改现有终端架构 |
| 6 | 刷新间隔可选值和搜索范围？ | 1/2/5/10/30 秒 + 手动；只搜容器/镜像/端口 |
| 7 | 是否支持本地终端、rootless、Podman？ | v1 只支持远端 Docker；其余明确提示不支持 |

---

## 9. 主要风险

- **统计采集偏重**：`docker stats --no-stream` 在容器多时可能耗时明显，5 秒 tick 会跳过，用户感到刷新不规律；需要在真实环境测量后再调间隔，不能靠并发多请求解决。
- **依赖远端 CLI 输出**：模板字段、换行/制表符、版本差异都会影响解析；所有解析都必须有 fixture 单测，并且失败只降级字段，不丢整行。
- **状态竞争**：动作进行中与 5 秒快照可能交错，造成「刚重启完又显示旧状态」；动作完成后强制刷新，并允许短暂过渡态。
- **进程泄漏**：日志跟随是长连接，关闭/断线不清理会堆积 SSH session。已在 196-dev 复现旧的 `session.Close` 残留 `docker logs -f` 进程路径并改为 stdin EOF watchdog；仍应作为回归项持续验证。
- **安全边界**：ID 校验、动作白名单、日志纯文本和新会话初始命令都必须由 Go 侧兜底；前端禁用只是体验。
- **权限与 daemon**：比 UI 更容易失败；错误文案必须给出明确可操作路径，不能显示空列表。
- **不要影响现有监控语义**：Docker 是新增主区视图，不改 `ShellMonitorPanel` 的四类监控和轮询缓存逻辑；共享 `ShellAuxManager` 时控制单机并发。

---

## 10. 196-dev 真实环境验证与高 CPU 复盘（2026-12-15）

**验证通过**：容器列表（5/5 运行中，名称/Compose 项目/镜像/CPU/内存/IPv4+IPv6 端口/运行时长）、镜像（4 个）、磁盘占用（4 类）、日志（tail 读取）均正常。期间修复了 `docker inspect --format` 对无健康检查容器报 `map has no entry for key "Health"` 导致整批 inspect 返回空的问题：改用 `docker inspect <ids>` 全量 JSON + `encoding/json` 解析。

**截图中的 dockerd 178.7% CPU**：

- 截图时刻 daemon 是 PID 937（TIME+ 508:10，运行 509 天）；17:46:32 该进程被 `SIGKILL`，systemd 于 17:46:41 重启为 PID 3521181。高 CPU 的进程已不存在，当前 daemon CPU 约 0–4%。
- 排除容器列表轮询：连续 12 轮 5 秒轮询（每轮 `docker inspect` + `docker stats`，耗时约 2.8s），`/proc` 采样 dockerd 最高 4%，containerd 最高 2%。`docker stats --no-stream` 在这台机器上单次约 2.6s，但不烧 daemon CPU。
- 最可疑的是**容器日志跟随**：daemon 日志在 17:42:59（截图前 26 秒）出现 Docker 25+ 的 `http: superfluous response.WriteHeader call from ...otelhttp...`，该警告只在读取 `docker logs` 时出现（moby#47448）；17:35:40 的同类记录对应验证时的日志读取。另外，旧实现 `StopContainerLogs` 仅关闭 SSH session，实测会在远端留下 `docker logs --tail 200 --follow` 进程，导致多次打开日志后常驻流累积。
- 修复：日志弹窗默认改为一次性读取、跟随显式开启；关闭弹窗/切换容器/窗口隐藏即停流；远端日志 wrapper 读取 stdin 的 EOF 作为客户端存活信号，EOF 后杀掉 `docker logs`；弹出前/停止流程不再依赖 session.Close 回收。改后实测停止后无 `docker logs` 残留，一次性日志自然结束。
- 另按报告要求，Docker 视图现在在窗口不可见时停止轮询，恢复后再刷。

后续若旧 daemon 形态的高 CPU 再出现，优先抓取当刻的 `docker logs -f`/`docker stats` 进程和 daemon 日志，再决定是否重启；不要只凭 top 单帧直接杀 daemon。
