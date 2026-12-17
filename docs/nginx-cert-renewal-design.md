# FlashShell Nginx 证书续期功能详细设计（手动触发）

- 日期：2026-12-16
- 状态：已实施（2026-12-17 增加非 certbot 证书的签发接管与 certbot 自动安装扩展，见 §16）
- 关联分析：`/Users/ll/Documents/workspace/nginx-ui/nginx-ui-cert-oneclick-renewal-report.md`
- 范围：机器编辑弹窗「连接」字段/区块之后的「Nginx 证书」区块；远端 Nginx 证书盘点与手动续期；非 certbot 证书的显式签发接管；certbot 缺失时的显式自动安装。
- 不在范围：一键 HTTPS、后台定时续期、ACME 账号与 DNS 凭证管理、证书下发到多节点（2026-12-17 扩展只在用户显式确认后，复用主机 certbot 签发新证书并原地接管当前证书路径）。

> 本文把需求中的「连接字段后」落位为
> [frontend/src/components/MachineAsidePanel.vue](../frontend/src/components/MachineAsidePanel.vue)
> 的「连接」区块（第 20–148 行）之后、当前「跳板与代理」区块（第 150 行）之前，
> 新增一个独立的「Nginx 证书」区块。若你指的是「主机列表的连接操作」或首页「快速连接」，
> 只需迁移该组件，后端设计不变。

---

## 0. 结论摘要

| 维度 | v1 决策 |
|---|---|
| 入口位置 | 机器编辑弹窗中，「连接」区块之后新增 `NginxCertSection.vue` 区块 |
| 可见性 | 只在编辑**已保存**机器时可用；能力未知时只显示一个「检测 Nginx」入口，检测为 absent 后整个功能不渲染 |
| 触发方式 | 探测、扫描、续期全部由用户显式点击触发；没有 cron、没有 ticker、没有轮询、没有启动探测 |
| 续期执行 | **复用主机侧已有的 certbot**，按 nginx 实际引用的证书路径精确匹配 certbot lineage；FlashShell v1 不内置 ACME 客户端 |
| 操作对象 | 只处理 `nginx -T` 实际加载的配置里 `ssl_certificate` 指向的证书；不修改任何 Nginx 配置 |
| 到期判定 | 移植 nginx-ui 的「阈值 + 短生命周期半衰期」规则，默认阈值 30 天；按**服务器时间**判定；v1 不使用 ARI |
| 资源模型 | 没有常驻 worker；每次操作只在一个受超时约束的调用内使用临时协程；absent 状态没有远端请求、没有后端 goroutine、没有前端定时器 |
| 缓存 | `~/.flashshell/nginx_cert_state.json`，只存公开元数据；键为 machine ID + 连接指纹，不存密码、私钥、PEM、Nginx 配置正文 |
| 真实续期依赖 | 主机上已有 certbot，并且证书是由 certbot 按默认 `/etc/letsencrypt` 布局管理的；否则只读展示并明确提示 |

**最关键的一条**：「自动续期」在 nginx-ui 中由 30 分钟 cron worker 持续驱动；
本功能只移植「到期判定 + 原地续期 + reload」的逻辑，**不移植调度器**。
UI 上建议命名为「Nginx 证书 / 续期」，副文案写明「到期自动判定，续期由你手动触发」，
避免用户误以为关闭 FlashShell 后仍会自动续期。

---

## 1. 背景与输入

### 1.1 nginx-ui 分析中与本需求直接相关的结论

来自分析报告与源码：

- 自动续期 worker 每 30 分钟扫一次 `auto_cert=1` 的证书记录
  （`internal/cert/auto_cert.go` 的 `AutoCert`，调度入口 `internal/cron/auto_cert.go`）。
- 到期判定由 `internal/cert/lifetime_policy.go` 负责：
  - 常规证书：`renewAt = NotAfter - RenewalInterval`（默认 30 天）；
  - 短生命周期（有效期 ≤ 10 天）或有效期 ≤ 阈值：`renewAt = NotBefore + 有效期/2`；
  - ARI 只用于短生命周期证书，需要查询 CA 调度（`renewal_schedule.go`）。
- 续期复用原证书文件路径，避免域名/密钥类型漂移导致 Nginx 仍加载旧文件
  （`internal/cert/payload.go` 的 `UseExistingCertificatePaths`）。
- 成功后 `nginx -t` + reload；失败记录错误并按 12 小时冷却，不把状态改成永久失败。
- 同一时刻全局只允许一个签发/续期（`internal/cert/mutex.go`），这是该服务的吞吐瓶颈，
  也是 FlashShell 不需要照搬的部分：每台主机相互独立，应按机器隔离。
- 站点被禁用时跳过 HTTP-01 续期（`model.GetAutoCertList`），因为 challenge 路由不可达。

### 1.2 FlashShell 现状

| 能力 | 现状 | 位置 |
|---|---|---|
| 机器连接 | 密码/密钥、跳板、代理、主机密钥信任、全局帐号 | `define/types.go`、`machine/ssh.go` |
| 远端命令通道 | `ShellAuxManager.Exec` / `ExecBash` / `ExecWithTimeout`，复用已连接 PTY 的 SSH 或独立建连 | `machine/shell_aux.go`、`machine/shell_docker.go:87` |
| 表单测试连接 | 用表单草稿连接信息测试，不落盘 | `App.TestMachineDraftConnection`，`app/app.go:583` |
| 机器编辑表单 | 区块：连接、跳板与代理、SFTP 设置、高级选项、SSH 隧道 | `frontend/src/components/MachineAsidePanel.vue` |
| 证书相关代码 | **没有**；只有 MCP 的 `web_issue_ssl` 用主机 certbot 做 `certbot certonly --webroot` | `mcp/tools_web.go:95-102` |
| 既有“证书进工作台”的说法 | MCP skill 文案提到「证书进工作台并续期」，但没有对应 UI/后端实现 | `mcp/skills_builtin.go` |
| 持久化 | `app_data.json` 已管理 knownHosts/history/shortcuts；配置目录 `~/.flashshell/` | `data/app_data.go` |

现有 MCP 已经证明 FlashShell 可以经 SSH 调用主机 `certbot`，这为本设计选择的「委托主机工具」路线提供了先例。

### 1.3 需求约束的精确解释

1. **手动触发**：续期不能由应用启动、机器连接、页面打开、后台定时器或系统服务触发。
2. **没有安装 Nginx 就不显示**：探测到 Nginx 不存在后，UI 中不再出现该功能；后续打开编辑弹窗也不能再发探测请求。
3. **不要占用线程**：
   - 不能因为该功能而常驻 goroutine、定时器、ticker、文件监听或 SSH 长连接；
   - absent 状态下后端任何入口必须本地立即返回，不得创建远端会话或后台任务；
   - UI 不轮询、不常驻事件监听；
   - 用户点击操作期间，允许存在一个受超时约束的临时调用（Wails 调用本身和 SSH 命令执行离不开瞬态协程，这是无法避免的）；
   - “占用线程”按“常驻资源”来验收，不按“调用期间一个瞬态协程”来验收。

---

## 2. 目标与非目标

### 2.1 目标

- G1：在机器编辑弹窗「连接」区块之后出现「Nginx 证书」入口，仅在已保存且检测到 Nginx 的机器上显示。
- G2：对远端主机的 Nginx 做只读探测和证书盘点：证书路径、域名、签发者、有效期、剩余天数、状态。
- G3：提供显式的手动续期操作：续期到期证书、对单张证书强制续期；展示每张证书的成功/失败/跳过原因。
- G4：续期成功后仅在证书确实变化且 `nginx -t` 通过时 reload Nginx；失败不 reload，不破坏现有服务。
- G5：不引入常驻线程/定时器；没有 Nginx 的机器在探测一次后彻底静默。
- G6：不接触私钥内容、不把证书正文/连接密码写进缓存或日志。

### 2.2 非目标（v1 明确不做）

- 首次签发、一键 HTTPS、自动发现站点并改写 Nginx 配置（2026-12-17 扩展只增加针对现有证书行的显式 certbot 签发并原地接管动作；不自动发现站点、不持久改写 Nginx 配置）；
- 后台自动续期、应用内 cron、安装 systemd timer、注册开机任务；
- 内置 ACME 客户端（lego）、ACME 账号/密钥存储、ARI 查询；
- DNS-01 provider 管理、DNS 凭证托管；
- 主机侧 certbot 的自动安装、`apt/yum` 包安装、对 certbot 配置文件的修改（2026-12-17 扩展：仅在用户显式点击“安装 certbot”后，通过 apt-get/dnf/yum/snap 自动安装 certbot 及 nginx 插件；不在探测/扫描时静默安装，也不修改 certbot 配置）；
- 容器内 Nginx/OpenResty、nginx-ui 容器及其数据库中的证书；
- Windows 远端主机、本地终端；
- 续期结果通知到系统通知中心、同步到其他节点、部署目标（CDN/负载均衡）；
- 续期失败后的自动重试队列。

---

## 3. 关键设计决策

### 3.1 为什么「续期」委托给主机 certbot，而不是把 nginx-ui 的 IssueCert 搬进 FlashShell

| 方案 | 优点 | 代价/风险 | 结论 |
|---|---|---|---|
| A. 调用主机 certbot（推荐） | 复用主机已有的账号、私钥、renewal 配置、challenge 配置；FlashShell 不保管 ACME 私钥；与已有 MCP `web_issue_ssl` 一致；改动面可控 | 只能续期 certbot 管理的证书；主机必须安装 certbot；需要 root/免密 sudo | **v1 采用** |
| B. FlashShell 内置 lego（nginx-ui 方案） | 不依赖主机工具；可覆盖更多证书 | 需自己管理 ACME 账号与密钥、HTTP-01 需要让远端 80/443 可达并临时改 Nginx 配置/建反向隧道、DNS-01 需要 provider 插件与凭证；桌面客户端不常驻，作为 CA 客户端可靠性差；工作量与安全面远大于客户端定位 | 不采用（仅作为远期扩展） |
| C. 调 nginx-ui API | 对 nginx-ui 管理的证书最直接 | nginx-ui 没有「立即续期某张证书」的公开 HTTP 接口，自动续期只在内部 cron；调用其签发 API 需要携带证书配置和会话凭据，版本差异大 | 不采用 |

选择 A 的核心理由：Nginx-UI 的 `IssueCert` 是一个完整、常驻的 CA 代理内核，
而 FlashShell 是桌面 SSH 客户端；在客户端里复制一个 ACME 内核会引入私钥存储、
挑战端口/隧道、DNS 插件和 ARI 调度等一整套问题，超出「手动触发」的价值。
**本功能是「在 FlashShell 里检查并触发主机已有的续期能力」，不是替换 nginx-ui。**

### 3.2 不修改 Nginx 配置

- 不重写 `ssl_certificate` 路径；
- 不新增 challenge location；
- 不切换 80/443 server 块；
- 只读取 `nginx -T` 的生效配置进行盘点和路径映射。
- 续期工具自己负责把证书写回原路径（certbot 的 lineage 原地更新），
  FlashShell 只在证书指纹确实变化后做 `nginx -t` + reload。

因此不会出现 nginx-ui onboarding 那种 plan/stage/finalize 事务，也不需要回滚配置。
代价是：只能处理**已经在 Nginx 生效配置里、且有可用续期后端**的证书。

### 3.3 不照搬的 nginx-ui 机制

| nginx-ui 机制 | v1 是否采用 | 说明 |
|---|---|---|
| 30 分钟 cron 调度 | 否 | 需求是手动触发；这是本设计差异最大的一点 |
| 全局证书互斥锁 | 否 | 按机器单飞即可，避免一台慢 CA 阻塞所有机器 |
| `auto_cert` 数据库记录 | 否 | 证书从 Nginx 生效配置发现；不建立第二份证书记录 |
| ARI 调度 | 否 | 只有短生命周期证书才用，且依赖持续调度；手动模式不需要 |
| pending/failure 状态机 | 否 | 无签发记录；只存“上次续期尝试”的结果用于展示/冷却 |
| 12 小时失败冷却 | 是（软约束） | 批量续期默认排除冷却中的证书，行内强制需再次确认；不启后台重试 |
| Challenge 路由探测 | 否 | 不在 FlashShell 里做 HTTP-01 探测；失败时展示 certbot 的原始错误与提示 |
| 证书原地覆盖 | 是（由 certbot 保证，FlashShell 只验证） | 若证书路径或指纹变化异常，不 reload 并报错 |
| reload 前 `nginx -t` | 是 | 与 nginx-ui 的安全顺序一致 |
| 多节点同步/部署目标 | 否 | 非 v1 范围 |
| DNS-01 插件依赖 | 否 | 完全由主机 certbot 的 authenticator 配置决定 |

### 3.4 「自动续期」在产品文案中的含义

- **自动判定**：到没到期、是否可续期、哪些该续，由 FlashShell 按规则计算并标注。
- **手动执行**：只有用户点击按钮才产生远端签发动作。
- 不使用「启用自动续期」开关，因为那会承诺 FlashShell 关闭后仍能续期。
- 主机上的 certbot systemd timer 或 nginx-ui cron 可能本来就在自动续期，这不在本功能控制范围内。
  v1 可以在扫描结果里**只读提示**“主机存在 certbot.timer”（可选，不做启停）。

---

## 4. 交互与界面

### 4.1 落位

```
机器编辑弹窗
├── 连接                       （已有；名称、主机、端口、用户、密码、密钥、标签、备注…）
├── Nginx 证书                 （新增；v-if 控制，检测到才出现）
├── 跳板与代理                 （已有）
├── SFTP 设置                  （已有）
├── 高级选项                   （已有；absent 后可放“重新检测 Nginx”）
└── SSH 隧道                   （已有）
```

- 组件：`frontend/src/components/NginxCertSection.vue`（建议放 `components/machine/` 下，若新增目录）。
- 在 `MachineAsidePanel.vue` 第 148 行 `</section>` 之后插入：
  ```vue
  <NginxCertSection
    v-if="editing && machine?.id"
    :machine-id="machine.id"
    :connection-changed="connectionChanged"
    :saved-connection-fingerprint="savedConnectionFingerprint"
    @capability="onNginxCapability"
  />
  ```
- 使用**已保存**的机器配置进行连接与操作，不使用表单里未保存的草稿。
  当用户修改了连接字段但尚未保存时，区块显示「连接配置已修改，保存后重新检测」，
  并禁用检测/续期按钮，防止在旧主机上误操作。
- 新添加的机器（尚无 ID）不显示该区块；保存后重新打开编辑弹窗即可。
- 该区块不参与表单校验，不影响保存按钮。

### 4.2 可见性状态机

后端为每台机器维护 `capability`：

| 状态 | 含义 | UI 渲染 | 远端行为 |
|---|---|---|---|
| `unknown` | 从未探测，或连接指纹变化后缓存作废 | 只显示一行「Nginx 证书 · 检测」入口 | 打开时只读本地缓存；用户点击检测才发 SSH |
| `present` | 确认存在可用的 Nginx/兼容二进制 | 完整「Nginx 证书」区块；有缓存清单则立即显示（标注扫描时间） | 用户点刷新/续期才发 SSH |
| `absent` | 确认未安装 Nginx | **整个区块不渲染**；仅在「高级选项」里保留“重新检测 Nginx” | **任何入口本地直接返回，不发 SSH** |
| 错误 | SSH/权限/超时导致无法判断 | 不改变上一次的可用性结论；显示一次错误提示；unknown 时显示“检测失败/重试” | 仅在用户再次点击时重试 |

说明：

- 无法在完全不探测的情况下知道主机有没有 Nginx。为了严格满足“不要占用线程”，
  本设计**不做连接时/启动时自动探测**，因此需要一个 `unknown` 状态的显式检测入口。
  一旦判定 `absent`，该入口和整个区块都不再出现；这就是需求里的“不展示出来”。
- 自动探测的替代方案见 §14 待确认问题（把探测挂到「测试连接」上）。
- `absent` 后要重新出现，只有三条路径：
  1. 保存了不同的连接指纹（改了主机/端口/用户等）；
  2. 在「高级选项」点“重新检测 Nginx”；
  3. 删除本地缓存后重新检测（开发/重置场景）。

### 4.3 区块线框（present 态）

```text
┌ Nginx 证书 ────────────────────────────────────────────────────────────┐
│ Nginx 1.24.0 · 运行中 · 已保存配置 · 上次扫描 2026-12-16 21:40 (服务器时间) │
│ 剩余 12 天（按扫描时服务器时间）                         [刷新] [更多 ▾]  │
│                                                                        │
│ ┌──────────────────────┬────────────┬──────────┬──────────┬─────────┐ │
│ │ 域名（主）             │ 到期日      │ 剩余      │ 状态      │ 续期方式 │ │
│ ├──────────────────────┼────────────┼──────────┼──────────┼─────────┤ │
│ │ example.com          │ 2027-01-28 │ 43 天     │ 正常      │ certbot │ │
│ │ api.example.com      │ 2026-12-30 │ 14 天     │ 即将到期   │ certbot │ │
│ │ old.example.com      │ 2026-12-01 │ -15 天    │ 已过期     │ 不可续期  │ │
│ │ static.example.com   │ —          │ —         │ 不可读取   │ —       │ │
│ └──────────────────────┴────────────┴──────────┴──────────┴─────────┘ │
│ 展开行：SAN、server_name、配置文件、证书路径、签发者、序列号、上次尝试失败原因   │
│                                                                        │
│ 建议续期 1 张（阈值 30 天）                   [续期到期证书]   [ ]        │
│ 续期由主机上的 certbot 执行；FlashShell 不创建后台任务，请勿在续期中途关闭应用。│
└────────────────────────────────────────────────────────────────────────┘
```

- 状态标签：
  - `正常`（剩余 > 阈值）
  - `即将到期`（已到建议续期时间但未过期）
  - `已过期`
  - `不可读取`（证书文件权限/格式错误）
  - `不支持续期`（没有匹配到 certbot lineage）
- 每行「操作」：
  - certbot 可匹配：`续期`；若尚未到期，则显示为 `强制续期`，点击后需要二次确认；
  - 无后端/不可读取：只读，不显示可点击按钮，hover 给原因；
  - 冷却中：按钮改为 `冷却中强制续期` 或由批量列表排除。
- 顶部主按钮 `续期到期证书 (n)`：
  - 只纳入「已到建议续期时间 + 可续期 + 未被 12 小时冷却排除」的证书；
  - 没有符合条件的证书时禁用，并提示“没有到期的证书”。
- `更多`：
  - `重新扫描`（present 态下重新 probe+scan）
  - `复制证书路径`
  - `查看最近一次错误`
- 只显示公开信息：证书路径、私钥路径可显示（路径不是秘密），**从不读取/展示私钥内容**。
- 扫描结果超过上限（例如 500 张）时截断并标注“清单已截断”，不做无限加载。

### 4.4 交互流程

**首次检测（unknown → present/absent）**

1. 用户点击「检测 Nginx」。
2. `App.DetectNginxCerts(machineId)`：本地缓存判断 + 读取已保存机器配置 + 单机 single-flight。
3. 建立/复用一个临时 SSH 通道，执行一次轻量探测脚本。
4. 若 absent：写入 `capability=absent`，关闭通道，返回；前端把入口移除。
5. 若 present：同一操作内继续执行一次扫描（`nginx -T`、读证书、读 certbot lineage），
   返回清单并渲染区块。
6. 操作期间显示 loading；无进度条，因为探测/扫描应很快（10–20 秒量级）。
7. 失败：保留旧状态；unknown 时显示 inline 重试。

**刷新扫描**

- 只由用户点击刷新触发。先重新 probe（防止 Nginx 已被卸载），再 scan。
- 若 probe absent，则按 absent 处理并隐藏区块，清除清单。
- 若 scan 失败，保留 capability=present，显示错误和“重试”按钮，不清空旧清单（灰显为上次结果）。

**续期**

1. 用户点击「续期到期证书」或行内「续期/强制续期」。
2. 弹出确认：
   - 批量：列出域名、证书路径、到期日、将使用的 certbot lineage；
   - 单张强制：额外显示 CA 频率限制警告与当前剩余天数；
   - 冷却中：额外显示上次失败时间与错误摘要。
3. `App.RenewNginxCerts(machineId, request)`：
   - 重新确认 Nginx 仍存在（fresh probe）；absent 则隐藏区块并中止；
   - fresh scan，按服务器时间重新判定；
   - 串行执行 certbot；
   - 有证书变化 → `nginx -t` → reload；
   - 重新 scan 更新缓存；
   - 返回结果汇总。
4. 前端通过 Wails 事件收到 `nginx-cert:progress`（每张证书开始/结束），
   在当前区块显示进度；请求返回后展示汇总并刷新清单。
5. 若用户关闭编辑弹窗/应用：
   - 后端操作继续到完成或超时，结果写缓存；
   - 前端在重新打开时读取一次本地状态，**不轮询**；
   - 应用退出时无法保证中止远端 certbot；设计上依赖 certbot 自身的锁与原子更新（见 §8.5）。
6. 续期后不自动再次续期，不排队重试。

### 4.5 无 Nginx 时的界面行为

- 首次点击检测 → 显示 toast「未检测到 Nginx，功能已隐藏」，区块与检测入口从 DOM 移除。
- 之后每次打开同一台机器的编辑弹窗：只读本地缓存 `absent`，**不建立 SSH、不发命令、不创建事件监听**。
- 高级选项中的“重新检测 Nginx”只在用户展开高级选项时显示；它不是主界面入口。
- 若之前为 present，刷新/续期时发现 Nginx 已被卸载：立即转为 absent，关闭操作通道并隐藏。

---

## 5. 系统架构

```text
Vue: MachineAsidePanel.vue
        └── NginxCertSection.vue
                 │  点击检测/刷新/续期
                 ▼
Wails binding: app.App.DetectNginxCerts / RefreshNginxCerts / RenewNginxCerts …
                 │
                 ▼
app/nginx_cert.go
  ├── 本地状态读取（data/nginx_cert_state.go）   ← 无 SSH
  ├── 操作协调：单机 single-flight、超时、进度事件
  ├── 连接选择：复用已有 PTY aux，否则临时 SSH；操作结束即关闭
  └── machine/nginx_cert*.go
            ├── probe      （command -v / 版本 / 运行状态）
            ├── scan       （nginx -T 解析、证书读取、x509 解析）
            ├── backend    （certbot lineage 匹配）
            └── renew      （certbot 命令、指纹比对、nginx -t/reload）
```

### 5.1 模块与文件

| 文件 | 内容 |
|---|---|
| `define/nginx_cert.go` | 前后端共享 DTO：能力、证书项、续期请求/结果、错误码 |
| `machine/nginx_cert_exec.go` | 命令执行抽象（可测试）、脚本构建、引号/参数校验、输出上限 |
| `machine/nginx_cert_probe.go` | Nginx/兼容二进制探测、运行状态、权限探测 |
| `machine/nginx_cert_scan.go` | `nginx -T` 捕获、server block 解析、证书路径收集 |
| `machine/nginx_cert_x509.go` | PEM/x509 解析、域名规范化、到期/半衰期判定 |
| `machine/nginx_cert_certbot.go` | certbot 版本/lineage 发现与路径匹配、renew 命令、失败分类 |
| `machine/nginx_cert_renew.go` | 续期编排、指纹前后比对、nginx test/reload |
| `app/nginx_cert.go` | Wails 导出方法、单机 single-flight、缓存读写、事件推送 |
| `data/nginx_cert_state.go` | 本地状态文件读写、连接指纹、清理 |
| `frontend/src/components/NginxCertSection.vue` | 区块 UI、状态显示、确认框、进度 |
| `frontend/src/components/MachineAsidePanel.vue` | 插入区块、传 machineId、连接修改提示 |
| `frontend/src/utils/vaultSafeInvoke.js`、`app/lock_gate.go` | 新 Wails 方法纳入锁定拦截列表 |
| `frontend/wailsjs/go/app/App.{js,d.ts}` | 生成绑定（Wails 重新生成） |

### 5.2 测试 seam

远端命令统一走一个小接口，便于单测：

```go
type remoteRunner interface {
    Run(ctx context.Context, script string) (out []byte, exit int, err error)
}
```

- 生产实现：已有会话优先使用 `ShellAuxManager`；否则用 `machine.NewSSHClient` 临时连接，`defer Close()`。
- 测试实现：返回固定脚本输出 / 错误；断言 absent 快速路径不触发任何脚本。
- 解析、判定、映射、命令构建全部做成纯函数。

---

## 6. 探测与证书盘点

### 6.1 能力探测（probe）

**前提**：已保存机器；vault 已解锁；连接字段未处于“已修改未保存”状态。

**连接选择**：

1. 若该机器当前有已连接的 Shell 会话且辅助通道可用，复用它执行（避免额外 SSH 握手）；
2. 否则为本次操作建立一条临时 SSH 连接，操作完成立即关闭；
3. 该功能**不向 `ShellAuxPool` 注册只读探测用的常驻连接**，避免弹窗关闭后留下辅助通道；
4. 不使用 `getShellAux` 的“缺则补建”行为，因为那会把临时探测变成常驻辅助连接。

**探测脚本（POSIX sh，`LC_ALL=C`）逻辑**：

```sh
# 1) 找二进制：command -v nginx；常见路径兜底；可选 openresty
# 2) 都没有时，若进程存在（pgrep -x nginx）也先标记 present，扫描阶段再尝试找二进制
# 3) 找到后输出：binary=...、nginx -v 2>&1、nginx -V（解析 --prefix / --conf-path）
# 4) 运行态：pidfile 或 pgrep -x nginx；不是 hide 的依据，只做展示
# 5) 权限：id -u；sudo -n true 是否可用
# 6) 输出固定前缀的键值行，Go 端解析；不依赖 grep/sed 的本地化输出
```

**判定**：

- `absent`：没有任何 Nginx 兼容二进制，也没有运行中的 nginx 进程；
- `present`：找到可用的 `nginx`/`openresty` 二进制（或无法确认二进制但进程存在）；
- 若二进制存在但 `-v` 失败，仍算 present，扫描阶段报告错误，不把“装坏了”误判为“没装”。
- v1 仅支持 POSIX 远端（Linux 为主）；本地终端、Windows 远端直接不显示此区块。

**输出上限/超时**：探测总超时 10 秒（含 SSH 建连）；输出上限 64 KiB。
**absent 快速路径**：写入缓存后立即返回；不继续扫描、不创建任何后续任务。

### 6.2 证书盘点（scan）

**步骤**：

1. 再次运行 probe（同一操作内，用于刷新 present 结论）。
2. 捕获生效配置：
   - 首选 `nginx -T`（合并 include、带 `# configuration file <path>:` 标记、并做配置测试）；
   - 若非 root 导致读私钥/配置失败，而 `sudo -n` 可用，则用 `sudo -n nginx -T`；
   - 若 `-T` 因权限不可用，退回“读取配置文本 + include 展开”的只读回退（可以后续实现；v1 至少报明确错误）；
   - `nginx -T` 因配置本身错误失败时，报告 `nginx_config_invalid`，**不执行续期**。
3. 解析配置：
   - 轻量词法扫描：去注释、处理单/双引号、以 `{`/`}` 维护层级；
   - 只关心 `server` 块内的 `server_name`、`listen`、`ssl_certificate`、`ssl_certificate_key`；
   - `ssl_certificate` 可多次出现（RSA + ECDSA），全部保留；
   - 不解析 location 级证书（v1 不支持），不解析变量路径（`$ssl_server_name` 等标记为动态路径）。
4. 路径解析：
   - 绝对路径直接使用；相对路径按 `nginx -V` 的 `--prefix`（及配置目录）解析；
   - 去重按解析后的绝对路径（必要时远端 `readlink -f`）；
   - 跳过不存在/不可读文件并记录原因。
5. 读取证书（只读公开证书，不读私钥）：
   - 批量执行一个固定脚本，按解析出的路径 `cat` 证书文件，输出用固定分隔符标记；
   - 单文件上限 1 MiB、总输出上限 4 MiB、证书数量上限 500；
   - 用 Go 原生 `encoding/pem` + `crypto/x509` 解析第一个 `CERTIFICATE`：
     `NotBefore`、`NotAfter`、`Subject`、`Issuer`、`DNSNames`、`IPAddresses`、序列号、SHA-256 指纹；
   - 不依赖远端 `openssl`，避免输出日期格式和 locale 问题。
6. 服务器时间：同一次操作获取 `date +%s`（秒）；到期/剩余天数、续期判定一律使用它，
   不使用桌面本机时间，避免本机时钟偏移和跨时区误判。
7. 读取 certbot lineage 元数据（仅在 present 时）：
   - 读取 `/etc/letsencrypt/renewal/*.conf`，解析 `cert` / `fullchain` 路径；
   - 与 Nginx 证书路径按规范化绝对路径精确匹配；
   - 兜底识别 `/etc/letsencrypt/live/<name>/...` 布局；
   - **不按域名猜 lineage**，避免域名相同但证书不同的误续。
8. 生成快照并写入缓存。

**不盘点的对象**：证书文件在磁盘上存在但没有被当前 Nginx 生效配置引用；
磁盘上但 Nginx 未启用的 `sites-available` 站点。这与 nginx-ui 跳过禁用站点的意图一致。

**性能**：

- 读取配置和证书是本地网络 I/O，操作员触发；无并发扫描；
- 证书读取按“一次批量脚本”减少 SSH RTT；
- 不并行启动多个 SSH session，避免触发服务器 MaxSessions。

### 6.3 证书项与派生字段

```go
type NginxCertItem struct {
    ID           string   `json:"id"`            // sha256(规范化证书路径)
    CertPath     string   `json:"certPath"`
    KeyPath      string   `json:"keyPath,omitempty"`
    Domains      []string `json:"domains"`       // 来自证书 SAN（含 IP）
    ServerNames  []string `json:"serverNames"`   // 来自 Nginx 配置
    ConfigFiles  []string `json:"configFiles"`
    Issuer       string   `json:"issuer,omitempty"`
    Serial       string   `json:"serial,omitempty"`
    Fingerprint  string   `json:"fingerprint,omitempty"` // leaf SHA-256
    NotBefore    int64    `json:"notBefore,omitempty"`
    NotAfter     int64    `json:"notAfter,omitempty"`
    DaysLeft     int      `json:"daysLeft"`      // 按扫描时服务器时间；过期可为负
    State        string   `json:"state"`         // valid|expiring|expired|unreadable|dynamic_path
    RenewAt      int64    `json:"renewAt,omitempty"`
    Backend      string   `json:"backend,omitempty"`   // certbot 或空
    Lineage      string   `json:"lineage,omitempty"`   // certbot cert-name
    Renewable    bool     `json:"renewable"`
    Reason       string   `json:"reason,omitempty"`    // 不可续期的原因，展示用
    LastAttemptAt    int64  `json:"lastAttemptAt,omitempty"`
    LastAttemptError string `json:"lastAttemptError,omitempty"`
}
```

`State` / `Renewable` 的派生：

- 证书不可读：`unreadable`、不可续期（除非 certbot 仍可匹配，但无法判断到期时不给续期）；
- 已过期：`expired`，在建议续期列表里；
- `serverNow >= RenewAt`：`expiring`，在建议续期列表里；
- 否则 `valid`；
- `Renewable = backend 匹配成功 && 证书可读`（权限不足在后端执行时再报）；
- 自签名、上传证书、nginx-ui 管理证书等无 certbot lineage 的，一律 `Renewable=false`，仅展示。

### 6.4 到期判定（移植 nginx-ui）

```go
const shortLivedCertificateMaxValidity = 10 * 24 * time.Hour

validity := notAfter.Sub(notBefore)
if validity <= 0 || threshold <= 0 {
    // 无法判定，状态 unknown，不自动选中
}
if validity <= shortLivedCertificateMaxValidity || validity <= threshold {
    renewAt = notBefore.Add(validity / 2)
} else {
    renewAt = notAfter.Add(-threshold)
}
due := !serverNow.Before(renewAt)
```

- 阈值默认 30 天；短生命周期阈值 10 天沿用 nginx-ui 的硬编码；
- `DaysLeft` 以服务器时间向下取整；`expiring` 文案中显示“剩余 X 天”；
- 本规则用于**展示与批量预选**；实际续期由用户点击后执行（force 语义见 §7）；
- 不使用 ARI；无 ACME 调度查询，因此不会产生后台网络请求。

---

## 7. 续期执行

### 7.1 续期后端接口

```go
type renewalBackend interface {
    Name() string
    // 读取主机上该后端的 lineage 元数据（只读）
    Discover(ctx context.Context, r remoteRunner) ([]lineage, error)
    // 按证书路径匹配 lineage
    Match(cert nginxCertPath) (lineage, bool)
    // 执行续期
    Renew(ctx context.Context, r remoteRunner, target lineage, force bool, progress func(event)) (outcome, error)
}
```

- v1 只注册 `certbotBackend`；
- 后续可加 `acmeShBackend`（匹配 `~/.acme.sh/<domain>_ecc/` 等），但不改变 UI 与评估层；
- 后端不可用不影响盘点展示。

### 7.2 certbot lineage 发现与匹配

**发现**：

1. `command -v certbot`；同时检查常见路径（如 `/usr/bin/certbot`、`/usr/local/bin/certbot`、`/snap/bin/certbot`）；
2. 读取 `/etc/letsencrypt/renewal/*.conf`（默认配置目录；v1 不支持自定义 `--config-dir`）；
3. 解析每个 `[renewalparams]` 里的 `cert`、`fullchain`（以及 `privkey`，仅用于展示不读内容）；
4. 对路径做 `readlink -f` 规范化（证书通常是 live 下的符号链接，真实文件在 archive 下）。

**匹配**：

- 将 Nginx 解析出的 `ssl_certificate` 绝对路径与每个 lineage 的 `fullchain`/`cert` 真实路径比较；
- 优先 `fullchain` 匹配；匹配不到再试 `cert`；
- 只做精确路径匹配；不做“域名相同所以应该是它”的模糊匹配；
- 匹配成功后记录 `lineage = <cert-name>`（renewal 配置文件名，或 live 目录名），
  执行时用 `--cert-name` 指定；
- 找不到匹配：`Renewable=false`，原因写“未识别为 certbot 管理的证书”。

> 这意味着 nginx-ui 自己用 lego 签发的证书（数据库记录 + 自定义目录）不会自动被 certbot 接管。
> 这类证书在 v1 只读展示，并提示“由其他工具管理”，避免 UI 给出一个永远不会成功的“续期”按钮。

### 7.3 续期决策与用户确认

- 批量按钮：只选择 `due && Renewable && 不在失败冷却中`；
- 行内按钮：
  - 已到期/建议续期：普通确认；
  - 未到期：显示“强制续期”，确认文本强调“会向 CA 重新签发；可能触发频率限制”；
  - 上次失败在 12 小时内：显示冷却提示；批量排除，行内需要在确认框再次确认。
- v1 **不做**后台重试；`LastAttemptAt/Error` 只用于展示和冷却。
- 不自动勾选“不可续期/不可读取”的证书。
- 如果服务器上有主机侧 certbot timer，FlashShell 不阻止、不修改它；它可能和本次手动操作并发，
  certbot 自带锁会拒绝第二个进程（见 §11 错误映射）。

**为什么使用 `--force-renewal`**：

手动操作语义是“现在就续”，并且到期判定以 FlashShell 展示的规则为准（默认阈值 30 天，
与 certbot 默认接近但不保证一致，例如用户自定义了 certbot 的 `renew_before_expiry`）。
若不带 force，可能出现 UI 标“即将到期”但 certbot 输出 “not due” 的困惑。
因此：

- 用户点击后，对筛选通过的证书执行 `certbot renew --cert-name <lineage> --force-renewal`；
- 这会绕过 certbot 自身的到期判断，必须依靠确认框、单机 single-flight、12 小时失败冷却、
  续期后证书指纹核对来避免重复轰炸 CA；
- 若用户只需要让 certbot 按它自己的时间表续期，不应使用本功能（或使用主机侧 timer）。

### 7.4 执行流程

```text
RenewNginxCerts(machineId, certIds/force)
  ├─ 校验 vault 解锁、参数、连接未修改
  ├─ 单机 single-flight（非阻塞；已有操作则返回 busy）
  ├─ 建立/复用操作专用 SSH 通道
  ├─ fresh probe
  │    └─ absent → 写 absent、关闭通道、返回（前端隐藏区块）
  ├─ fresh scan（服务器时间）
  ├─ 按 certIds 或 due 规则筛选；验证 backend/lineage
  ├─ for each 目标（串行）:
  │    ├─ 记录续期前 leaf fingerprint
  │    ├─ 执行 certbot（带超时）
  │    ├─ emit progress（开始/结束）
  │    ├─ 读取续期后 leaf fingerprint
  │    └─ 分类：updated / unchanged / failed
  ├─ 若任意 updated:
  │    ├─ nginx -t
  │    ├─ t 通过 → reload；t 失败 → 不 reload，记录错误
  │    └─ 汇总 reload 结果
  ├─ 重新 scan 更新清单/缓存
  └─ 写 LastAttempt、返回 summary
```

- 目标之间**串行**执行，单机单飞；不同机器之间可并行（每个机器各自最多一个操作）。
- 每张证书的 certbot 调用超时默认 300 秒（可配置上限），整个操作有总预算；
  超时后关闭 session，标记该证书失败，已成功的仍做 reload/扫描并返回部分成功结果。
- 每个操作最多处理 N 张（默认 50），超过需要用户分批确认，避免一次操作占用过久。

### 7.5 certbot 命令

```sh
LC_ALL=C certbot renew \
  --cert-name '<lineage>' \
  --non-interactive \
  --force-renewal \
  --no-random-sleep-on-renew
```

- 非 root 用户：若 `id -u != 0`，前缀 `sudo -n`（仅免密 sudo；v1 不弹出 sudo 密码输入框）。
- 不修改 renewal 配置，不修改 hooks，不传 `--deploy-hook`；是否已有 reload hook 由主机决定。
- `--cert-name` 的值从 renewal 文件名/元数据取得，先按 `^[A-Za-z0-9._@-]+$` 校验，
  不满足时拒绝执行（防御异常文件名进入 shell）。
- 证书路径只用于读取和比较；命令中只传 lineage 名，减少路径注入面。
- 不自动安装/升级 certbot；找不到时只读展示并给出安装提示（v1 不执行安装）。

### 7.6 续期后的校验与 reload

1. 续期前后都比较**叶子证书指纹**（SHA-256 of DER），不是只看 mtime：
   - 指纹变化 → `updated`；
   - 没变化 → `unchanged`；在 `--force-renewal` 下通常意味着 certbot 没真正签发（输出/CA 限制），
     把 certbot 的 stdout/stderr 摘要展示给用户。
2. 只有至少一张 `updated` 时才执行 Nginx 重载：
   ```sh
   <nginxBin> -t
   <nginxBin> -s reload    # 或系统服务的 reload（见下）
   ```
   - `-t` 失败：**不 reload**，返回 `nginx_test_failed` + 截断后的测试输出；
     证书文件已被 certbot 更新，FlashShell 不回滚（回滚私钥/证书不是本功能的职责），
     但 Nginx 仍服务内存中的旧证书，提示用户处理配置。
   - `-t` 通过而 reload 失败：返回 `nginx_reload_failed`，同样不重试；
   - Nginx 未运行：跳过 reload，返回警告“证书已更新，但 Nginx 未运行，未 reload”；
   - flashshell 不修改配置，所以 reload 失败通常与权限/运行用户有关。
3. reload 命令的选择：
   - 优先使用探测到的二进制 `<nginxBin> -s reload`；
   - 若失败且检测到 systemd 的 nginx 服务处于 active，可回退 `systemctl reload nginx`；
   - v1 只支持单一主机 Nginx 实例，不处理多实例/多 prefix。
4. certbot 自带的 deploy hook 可能已经 reload；FlashShell 的 reload 是幂等的，重复执行可接受。
5. 之后重新 scan 一次，使 UI 的到期时间立即更新。

### 7.7 失败分类与提示

| 类别 | 例子 | UI 提示 |
|---|---|---|
| 无权限 | 非 root 且无免密 sudo、证书/配置不可读 | 需要 root 或免密 sudo；v1 不提示输入 sudo 密码 |
| 无后端 | 未安装 certbot、路径未匹配 lineage | “仅支持查看；该证书未识别为 certbot 管理” |
| 证书已变化/未到期 | certbot 输出 not due（理论上 force 不应出现） | 展示输出摘要，提示刷新 |
| certbot 被锁 | 已有 certbot 进程在运行 | “主机上已有 certbot 在运行，稍后重试” |
| CA 频率限制 | too many certificates / duplicate certificate | 展示原始错误 + 冷却提示；不自动重试 |
| challenge 失败 | webroot 不可访问、DNS 不匹配 | 展示 certbot 输出尾部，提示检查站点/80/443 |
| Nginx 配置问题 | `nginx -t` 失败 | 不 reload，展示测试输出 |
| 超时/取消 | SSH 断开、命令超时 | 证书可能未变或已变；刷新后以实际文件为准 |
| 前置探测失败 | SSH 建连失败 | 保留旧状态，显示错误与重试；不误判为 absent |

- 错误文本截断（例如最后 8 KiB），避免把整段大输出推给前端。
- v1 不实现 nginx-ui 那种完整的 acmehint 诊断；错误信息中保留 certbot 原文和明确 hint。
- 日志/缓存中不保存 `nginx -T` 全文（可能含站点敏感指令）；只保存解析出的路径和证书元数据。

---

## 8. 并发、线程与资源模型（重点）

### 8.1 常驻资源为 0

本功能在以下时刻均**不**创建后台任务：

- 应用启动（`Startup`）不注册任何 worker；
- 机器连接/终端打开不探测；
- 编辑弹窗打开只读本地缓存（若状态 unknown，仅渲染检测入口）；
- 没有 `time.Ticker`、`time.AfterFunc`、cron、fsnotify、WebSocket 订阅、轮询；
- absent 状态下，所有后端入口在加锁读缓存后直接返回，不创建 SSH session，不进入任何脚本；
- 前端 absent 时组件 `v-if` 不渲染，事件监听器不注册；
- 操作结束后删除该机器的 in-flight 记录；临时 SSH 连接被关闭；不留辅助连接池条目。

### 8.2 操作表

| 操作 | 触发 | 协程/连接寿命 | 超时 | 结果 |
|---|---|---|---|---|
| 读取本地状态 | 组件打开/用户展开 | 仅 Wails 调用本身，本地锁内读文件 | — | 无 SSH |
| 检测/首次扫描 | 点击「检测 Nginx」 | 一个操作协程；SSH 命令执行另有超时监看协程；结束后全部退出 | 探测 10s + 扫描 20s（可整体上限） | capability + 快照 |
| 刷新扫描 | 点击刷新 | 同上 | 扫描 20s | 快照 |
| 批量/单张续期 | 点击续期并确认 | 一个操作协程；逐证书串行执行；完成/超时即退出 | 每证书 300s，总预算上限 | 汇总 + 更新快照 |
| 本地状态写入 | 任何操作完成 | 同步在调用内完成 | — | 无后台 |

> Wails 的每个前端调用在 Go 侧本身就以 goroutine 执行；SSH 超时判断也需要
> 一个临时的监看协程（类似现有 `ExecWithTimeout`）。这是瞬态、可控、可回收的，
> 不是“常驻线程”。验收时以此为准。

### 8.3 连接与 single-flight

- 每台机器一把互斥（非阻塞）：`busy` 时新请求立即返回 `operation_in_progress`，不排队；
- 不同机器可以并行；没有 nginx-ui 式的全局证书锁；
- 探测/扫描/续期都通过同一个 `machineOperation` 生命周期；
- 只读的本地快照可以在操作进行中读取（展示上次结果），不会触发远端操作；
- 操作不使用全局或跨机器共享的 SSH 连接；
- 如果操作复用了 PTY 的 aux 连接而终端断开，操作会失败；不自动重试（避免重复签发）；
- 如果独立建连，操作完成后 `Close`，不写入 `ShellAuxPool`。

### 8.4 前端行为

- 不设 `setInterval` / 定时刷新；到期天数不是实时倒计时，而是“截至扫描时服务器时间”的静态值；
- 只监听一个 `nginx-cert:progress` 事件，且仅在组件 `present` 挂载期间注册，`onBeforeUnmount` 取消；
- Wails 调用以 Promise 返回最终结果；进度事件只做展示，不参与状态判定；
- 弹窗关闭后 Promise 仍可完成，但组件不再渲染；重新打开时以缓存/当前操作状态为准，不轮询；
- `absent` 时不注册任何 `EventsOn`。

### 8.5 中断/退出语义

- 操作超时：关闭 SSH session；远端 certbot 可能继续运行或收到 SIGHUP 退出；
  certbot 的锁和“先写 archive 再切 symlink”的机制保证不会留下半张证书；下一次刷新以文件为准。
- 应用退出/关闭弹窗：v1 不提供取消按钮，也不假设能终止远端进程；
  因此 UI 文案明确“续期请等待完成，避免在签发过程中关闭应用”。
  如果后续需要取消，再实现“关闭 session + 远端 watchdog 杀进程”，不在 v1 承诺。
- 每个操作完成后必须删除 in-flight 记录、关闭临时连接、释放锁；
  `runtime.NumGoroutine` 在稳定后应回到基线（测试项）。

---

## 9. 安全设计

1. **不读取私钥**：只读取证书文件（公开信息）；`ssl_certificate_key` 只解析路径用于展示，不 `cat`、不传回、不入缓存。
2. **不保存 ACME 凭证**：v1 不使用 ACME 账号、不存账号私钥、不存 DNS 凭证。
3. **命令注入**：
   - 探测/扫描脚本是固定文本；
   - certbot 的 lineage 名和二进制路径经过白名单/正则校验；
   - 所有路径参数使用现有 `machine.ShellQuotePath` 或安全参数传递，不拼未校验的用户输入；
   - 不把远端命令输出直接当命令执行。
4. **输入来源可信边界**：远端 Nginx 配置与 renewal 配置本身可能被篡改；解析结果只用于展示和传参，
   且对路径、lineage 做格式校验；不执行配置中的任意文本。
5. **输出限制**：证书/配置/命令输出有大小上限，截断；防止恶意大文件/海量证书拖垮内存。
6. **权限**：
   - 只读扫描优先普通用户；需要时 `sudo -n`；
   - 续期/reload 需要 root 或免密 sudo；v1 不收集 sudo 密码，错误可见；
   - v1 不自动安装软件包、不写系统配置。
7. **服务可用性**：
   - 只有 `nginx -t` 通过才 reload；
   - 不重启 Nginx、不修改配置、不改站点启用状态；
   - 每台机器单飞、串行；失败冷却防止短时间重复向 CA 申请。
8. **数据与日志**：
   - 缓存文件只存公开元数据，权限按现有数据目录；
   - 不记录 `nginx -T` 全文；错误只保留尾部摘要；
   - 清除机器时删除对应缓存条目；连接指纹变化时使缓存失效。
9. **vault 锁定**：所有远端操作纳入 `lock_gate` 与前端 `vaultSafeInvoke`；锁定后不可触发。
10. **主机密钥**：复用现有 Host Key 信任链，不绕过校验；新主机首次连接仍走信任对话框流程。
11. **频率风险**：强制续期可能触发 CA 的重复证书限制；通过确认、冷却、single-flight 限制，
    但无法替代操作者判断。

---

## 10. 数据模型与接口

### 10.1 DTO（`define/nginx_cert.go`）

```go
type NginxCertCapability struct {
    State          string `json:"state"`          // unknown|present|absent
    MachineID      string `json:"machineId"`
    Version        string `json:"version,omitempty"`
    Binary         string `json:"binary,omitempty"`
    Running        bool   `json:"running"`
    ServerTime     int64  `json:"serverTime,omitempty"`
    CheckedAt      int64  `json:"checkedAt,omitempty"`
    Privilege      string `json:"privilege,omitempty"` // root|sudo|user
    HasCertbot     bool   `json:"hasCertbot"`
    CertbotVersion string `json:"certbotVersion,omitempty"`
    Error          string `json:"error,omitempty"`
}

type NginxCertView struct {
    MachineID       string              `json:"machineId"`
    Capability      NginxCertCapability `json:"capability"`
    ServerTime      int64               `json:"serverTime,omitempty"`
    ScannedAt       int64               `json:"scannedAt,omitempty"`
    SnapshotTime    int64               `json:"snapshotTime,omitempty"`
    RenewBeforeDays int                 `json:"renewBeforeDays"`
    Certificates    []NginxCertItem     `json:"certificates"`
    Truncated       bool                `json:"truncated,omitempty"`
    Operation       string              `json:"operation,omitempty"` // idle|probe|scan|renew
}

type NginxCertRenewRequest struct {
    MachineID string   `json:"machineId"`
    CertIDs   []string `json:"certIds,omitempty"` // 空 = 所有 due
    Force     bool     `json:"force,omitempty"`   // 行内强制
}

type NginxCertRenewResult struct {
    MachineID string                `json:"machineId"`
    Succeeded []NginxCertRenewOutcome `json:"succeeded,omitempty"`
    Skipped   []NginxCertRenewOutcome `json:"skipped,omitempty"`
    Failed    []NginxCertRenewOutcome `json:"failed,omitempty"`
    Reloaded  bool                  `json:"reloaded"`
    ReloadError string              `json:"reloadError,omitempty"`
    Refreshed bool                  `json:"refreshed"`
}
```

（`NginxCertRenewOutcome` 含 certificateId/domains/lineage/message 等；具体字段实现时定稿。）

### 10.2 Wails 方法（`app/nginx_cert.go`）

| 方法 | 是否发 SSH | 用途 |
|---|---|---|
| `GetNginxCertView(machineID string) *define.NginxCertView` | 否 | 只读本地缓存，组件打开时用；不创建任何后台任务 |
| `DetectNginxCerts(machineID string) (*define.NginxCertView, error)` | 是 | 用户点击检测：probe；present 则继续 scan |
| `RefreshNginxCerts(machineID string) (*define.NginxCertView, error)` | 是 | 用户点击刷新：重新 probe + scan；absent 时隐藏 |
| `RenewNginxCerts(machineID string, req define.NginxCertRenewRequest) (*define.NginxCertRenewResult, error)` | 是 | 用户点击续期（需确认后调用） |
| `RecheckNginxCertCapability(machineID string) (*define.NginxCertCapability, error)` | 是 | 高级选项中的重新检测（未知/absent 时） |
| `ForgetNginxCertState(machineID string) error` | 否 | 删除机器时清理；不暴露为常规 UI |

- 所有涉及 SSH 的方法都要求 vault 解锁，并加入 `vaultGuardedMethods` / `vaultSafeInvoke`；
- machineID 用稳定 ID，不用名称；后端内部再用 ID 取配置、用名称解析已有会话；
- 每个方法只做一次操作；`RenewNginxCerts` 返回最终结果，进度用事件。

**事件**：

- `nginx-cert:progress`：payload `{machineId, certId, phase, message, at}`；
  phase：`starting | renewing | updated | unchanged | failed | reloading | done`。
- 只在用户发起的操作期间发送；没有操作就没有事件；
- 前端可在 present 组件内注册/注销；absent 不注册。

### 10.3 本地状态文件

路径：`~/.flashshell/nginx_cert_state.json`（与 `app_data.json` 分开，避免每次写历史/快捷键时重写证书缓存）。

```json
{
  "version": 1,
  "machines": {
    "<machineId>": {
      "connectionFingerprint": "sha256:…",
      "renewBeforeDays": 30,
      "capability": {
        "state": "absent",
        "version": "",
        "binary": "",
        "running": false,
        "checkedAt": 0,
        "privilege": "",
        "hasCertbot": false,
        "error": ""
      },
      "snapshot": {
        "serverTime": 0,
        "scannedAt": 0,
        "certificates": []
      }
    }
  }
}
```

规则：

- 连接指纹 = sha256(host | port | user | keyFile 路径 | jumpChain | proxy | identityId)，不包含密码/私钥内容；
- machineID 变化/机器删除 → 清理；
- 指纹变化 → capability 置回 `unknown`，清空快照；
- `absent` 永久保留（直到连接变化或手动重检），这保证“重新打开不显示、不探测”；
- 快照只存公开元数据，不存 PEM、私钥、`nginx -T` 全文、完整错误日志；
- 写入采用互斥 + 临时文件 rename（或复用项目现有一致性方法），文件权限遵循应用数据目录；
- 缓存大小有上限（每机器最多 500 张证书，文件最大约数 MB）。

### 10.4 UI 组件接口

`NginxCertSection.vue`：

- props：
  - `machineId: string`
  - `connectionChanged: boolean`（父组件比较保存前后的连接指纹）
  - `savedConnectionFingerprint: string`
- emits：`capability`（unknown/present/absent，供父组件在需要时隐藏）
- 内部状态：`view`（本地缓存）、`loading`、`action`（detect/refresh/renew）、`error`、`progress`、`confirm`；
- 不持有 pinia store；不创建 interval；不保留 Wails 事件监听到 unmount 之后；
- 所有确认使用 `ElMessageBox`，错误展示使用 inline + toast。

---

## 11. 错误码与边界

建议的错误码（展示层映射中文）：

| 错误码 | 触发 | 行为 |
|---|---|---|
| `nginx_absent` | probe 确认无 Nginx | 标记 absent、隐藏 UI |
| `ssh_connect_failed` | 建立临时连接失败 | 保留旧状态，展示可重试错误 |
| `nginx_probe_failed` | probe 命令异常但无法确认 absent | 同错误，不误判 absent |
| `nginx_config_invalid` | `nginx -T` 配置测试失败 | 清单不可用；禁止续期 |
| `nginx_dump_denied` | 权限不足且无 sudo -n | 提示 root/免密 sudo |
| `cert_unreadable` | 证书文件权限/格式错误 | 只读展示该行 |
| `certbot_missing` | 没有 certbot | 只读展示，续期按钮禁用 |
| `lineage_not_found` | 无匹配 lineage | 只读展示，说明由其他工具管理 |
| `operation_in_progress` | 单机已有操作 | 禁用按钮；不排队 |
| `not_privileged` | 非 root 且无免密 sudo | 续期失败，提示 |
| `certbot_locked` | certbot 锁冲突 | 提示稍后重试 |
| `certbot_timeout` | 单证书超时 | 部分成功上报；刷新验证实际状态 |
| `certbot_failed` | certbot 非零退出（含 CA/challenge） | 展示截断输出 + hint |
| `nginx_test_failed` | 续期后 `nginx -t` 失败 | 不 reload；提示处理配置 |
| `nginx_reload_failed` | reload 命令失败 | 报告；证书文件可能已更新 |
| `cancelled` | 按约定不支持 v1 主动取消；仅在超时/断开时出现 | 操作状态以刷新结果为准 |

边界：

- 多 Server 共用同一证书：合并展示配置文件/server_name，只在清单中占一行；
- 同一路径被 RSA/ECDSA 多行引用：去重；
- SAN 与 server_name 不一致：以证书 SAN 为准展示，并可在展开行提示不匹配（可选）；
- 通配符证书：按原样显示；不展开覆盖域名；
- IDN：显示 punycode，必要时前端做展示转换（不参与匹配）；
- 相对证书路径：按 prefix 解析；无法确定则标记 `dynamic_path`/`unresolved` 不参与续期；
- 动态路径变量：不解析，标记不可续期；
- 证书数量很大：截断 + 提示；
- 主机因防火墙/权限无法读配置：仅展示错误，不隐藏（不能确定 absent）；
- 主机 Nginx 刚被卸载但缓存是 present：下一次刷新/续期时 probe 会转为 absent 并隐藏；
- 主机 certbot 路径只在非标准位置（自定义 `--config-dir`）：v1 不识别，显示为不可续期；
- 证书已过期且 Nginx 未运行：续期仍可执行（certbot 使用自己的 challenge 配置），reload 会跳过并警告；
- 未保存的新连接 / 草稿：不显示；检测只针对已保存配置；
- 同一台机器多窗口并发：后端 single-flight 拒绝第二个；不排队；
- 多个 FlashShell 窗口/进程使用同一配置目录：本地缓存文件需要锁；远端 certbot 锁负责跨进程互斥（可接受）。

---

## 12. 测试与验收

### 12.1 自动化测试

**纯函数单测（无需 SSH）**

- `nginx -T` 解析 fixture：`testdata/` 覆盖 include、注释、引号、嵌套、RSA+ECDSA 双证书、
  相对路径、动态路径、重复引用、多 server_name、空 server_name、配置错误输出；
- 证书解析：用 Go 动态生成 x509 证书，覆盖普通/即将到期/过期/短生命周期/通配符/SAN/IP/自签名/
  非法 PEM/大文件截断；
- 到期规则：移植 nginx-ui `lifetime_policy_test.go` 的边界（阈值、半衰期、过期、无效有效期、恰好到期）；
- certbot renewal 配置解析与路径匹配（live 符号链接、fullchain vs cert、非标准目录不匹配）；
- 命令构建与参数校验：lineage 正则、路径引号、`--force-renewal` 条件、shell 注入样例；
- 连接指纹计算与失效（改 host/port/user 使快照作废；改名不失效）；
- 状态机：unknown/present/absent 转换；absent 下 `Detect/Refresh/Renew` 直接返回且不发脚本；删除机器清理缓存。

**集成式测试（fake runner）**

- App 层的 “无 Nginx 不占线程”：
  - fake runner 记录调用次数；缓存 absent 时调用任何入口，断言 remote 调用数为 0；
  - 在稳定后对比 `runtime.NumGoroutine()` 基线（允许测试环境噪声；至少保证新增 goroutine 会退出）；
  - 检查未创建 ticker/定时器（通过代码审查 + 不引入相关依赖断言）。
- 续期编排：三张证书分别 updated/unchanged/failed → reload 仅执行一次；
  `nginx -t` 失败时不 reload；无证书变化不 reload；部分成功结果正确；
- 单机 single-flight：并发调用第二次立即返回 `operation_in_progress`；
- 冷却：12h 内失败项批量排除、强制需确认；
- 缓存：快照不包含 PEM/私钥；连接指纹变更后 capability=unknown。

**构建检查**

- `go test ./machine ./app ./data`、`go build ./...`；
- 前端 `npm run build`（仓库 `.build.prefs.local` 设置了 `SKIP_FRONTEND=1`，改前端后必须手动 build）；
- 重新生成 Wails 绑定，确认 `App.js` / `App.d.ts` 包含新方法；
- 前端无自动化测试框架（当前 `package.json` 只有 build/dev），UI 走手工验收。

### 12.2 手工验收矩阵

| 场景 | 期望 |
|---|---|
| 主机无 Nginx，首次检测 | 显示 absent 提示；区块/入口消失；之后重开编辑弹窗不显示、不建 SSH |
| 主机无 Nginx，缓存为 absent | 打开弹窗无任何 Nginx 元素；进程/连接数无变化 |
| 主机有 Nginx，无证书 | 显示区块，空态“配置中未找到 ssl_certificate”；无续期按钮 |
| 主机有 Nginx + certbot 管理证书，未到期 | 显示剩余天数/正常；批量按钮禁用；行内“强制续期”需确认 |
| 主机有 Nginx + certbot，证书即将到期 | 标“即将到期”；批量可点；续期后证书到期日更新、Nginx reload、清单刷新 |
| 主机有 Nginx + 非 certbot 证书 | 显示清单；Renewable=false；无可用续期按钮 |
| 权限不足（非 root，无 sudo） | 扫描/续期给出明确提示；不误标 absent |
| 续期中关闭弹窗 | 操作继续；重新打开看到最新缓存；不轮询 |
| 续期后 `nginx -t` 失败 | 不 reload；错误可见；不崩溃 |
| 主机 certbot 正在运行 | 报锁冲突；不并发 |
| 刷新时 Nginx 已卸载 | 转为 absent；区块消失 |
| 撤销/删除机器 | 清理缓存，无残留 |
| 编辑连接字段未保存 | 区块提示“保存后重新检测”，按钮禁用 |
| 主机有 certbot.timer（可选） | 只读提示，不更改主机定时器 |

### 12.3 验收标准（Definition of Done）

- [ ] 无 Nginx 主机：检测一次后，区块永久隐藏；应用重启后仍隐藏；无 SSH 调用、无后台 goroutine/定时器。
- [ ] 所有探测/扫描/续期均由显式用户操作触发；代码中无 cron/ticker/interval/poll。
- [ ] 能正确生成远端 Nginx 生效配置对应的证书清单，并按服务器时间计算状态。
- [ ] certbot 匹配仅基于精确路径，不误续其他证书；不匹配时明确禁用。
- [ ] 续期成功后，仅当证书指纹变化且 `nginx -t` 通过才 reload；失败路径不 reload。
- [ ] 不读取、不缓存私钥；不保存配置正文/密码；缓存仅元数据。
- [ ] 原有机器编辑/保存/测试连接/连接流程无回归。
- [ ] 新增 Wails 方法在 vault 锁定时被拒绝。
- [ ] Go 测试通过、前端 build 通过、Wails 绑定已更新。

---

## 13. 实施计划（粗估）

| 里程碑 | 内容 | 粗估 |
|---|---|---|
| M1 | DTO、缓存文件、capability 探测、Wails 方法、UI 区块 + 显隐状态机 | 1.5 天 |
| M2 | `nginx -T` 解析、证书读取与 x509、清单 UI、错误态 | 2.5 天 |
| M3 | certbot lineage 匹配、续期编排、指纹校验、reload、进度事件 | 3 天 |
| M4 | 单测/fixture、权限与错误打磨、手工验收、绑定/构建检查 | 2 天 |

v1 合计约 9 人日（不含容器 Nginx、acme.sh、sudo 密码交互等扩展）。
建议按 M1 → M2 → M3 顺序提交，每一步都可独立验证：
M1 只验证“隐藏/不占线程/探测”，M2 验证清单与判定，M3 才允许真正续期。

主要改动清单见 §5.1；MCP `web_issue_ssl` 不与本功能合并（避免在本次引入新一轮签发逻辑）。

---

## 14. 风险、限制与待确认问题

### 14.1 已知限制（v1 接受）

1. **仅支持主机侧 Nginx 兼容二进制**；Docker/容器内 Nginx、OpenResty 容器、nginx-ui 容器不显示。
   如果目标机器只有容器 Nginx，功能会被判为 absent。
2. **仅续期 certbot 管理的证书**；nginx-ui 用 lego 签发的证书、上传/自签名证书只能查看。
3. **需要 root 或免密 sudo**；普通用户可执行只读扫描（受文件权限限制），但续期大概率失败。
4. **v1 不自动安装 certbot**；没有 certbot 时仅有清单。
5. **不能拿到 nginx-ui 的续期状态/触发其内部 worker**；不存在稳定公开的“立即续期”API。
6. **同时只支持一个 Nginx 实例**；多 prefix/多实例主机可能解析到错误的配置。
7. **无自动重试/取消**；操作依赖超时和 certbot 自身的事务安全性。
8. **客户端时钟不参与判定**；所有到期判断用服务器时间，快照展示的是扫描时刻的“剩余天数”。

### 14.2 待用户确认的问题

1. **落位确认**：「连接字段后」是否就是 `MachineAsidePanel.vue` 的连接区块之后？
   还是首页快速连接/机器列表的连接操作？
2. **续期引擎确认**：v1 走主机 certbot 是否符合预期？
   如果你的目标机由 nginx-ui 管理证书，需要另外设计“对接 nginx-ui”（或扩展 nginx-ui 暴露续期接口），
   这部分不能靠 certbot 直接完成。
3. **目标环境**：需要支持容器内 Nginx / Docker OpenResty（包括现有 MCP `web_issue_ssl` 创建的站点）吗？
   这会影响证书路径映射（容器内路径 ↔ 主机路径）和 reload 方式，需单独立项。
4. **权限交互**：是否接受 v1 只支持 root/免密 sudo，后续再做 sudo 密码输入（不落盘）？
5. **自动探测入口**：unknown 状态是否允许显示一个「检测 Nginx」入口？
   如果连该入口也不能显示，可改为在用户点击“测试连接”成功后顺带探测（仍属于手动触发），
   但首次发现体验会更隐蔽。
6. **阈值配置**：v1 固定 30 天阈值、10 天短生命周期判定是否可接受？
   还是要按机器/全局提供「提前续期天数」输入？
7. **命名**：PRD 叫“自动续期”，但实际是手动触发；UI 是否接受命名为“Nginx 证书 / 续期”，
   避免形成“关闭 FlashShell 后也会自动续期”的预期。

---

## 15. 参考

**FlashShell/FlashDock**

- 机器编辑表单：[frontend/src/components/MachineAsidePanel.vue](../frontend/src/components/MachineAsidePanel.vue)（连接区块 20–148 行）
- 辅助 SSH 执行：[machine/shell_aux.go](../machine/shell_aux.go)、[machine/shell_docker.go](../machine/shell_docker.go)（`ExecWithTimeout`，87 行起）
- 草稿连接测试：`app/app.go:565-612`（`TestMachineConnection` / `TestMachineDraftConnection`）
- 既有 certbot 用法：`mcp/tools_web.go:95-102`（`web_issue_ssl`）
- 本地持久化：`data/app_data.go`（`~/.flashshell/app_data.json`）、`data/config_home.go`
- 机器模型：`define/types.go:60` 起；删除机器：`app/app.go:766`（缓存清理挂点）
- vault 锁定拦截：`app/lock_gate.go`、`frontend/src/utils/vaultSafeInvoke.js`
- 相关文档：`docs/docker-management-replica-report.md`（懒加载/轮询/可见性设计参照）、
  `docs/netcatty-to-flashshell-sync.md`

**Nginx-UI**

- 自动续期 worker：`internal/cert/auto_cert.go`（`AutoCert`，39 行起；12h 冷却、失败处理）
- 到期策略：`internal/cert/lifetime_policy.go`
- 签发内核与原地路径：`internal/cert/issue.go`、`internal/cert/payload.go`
- 调度：`internal/cron/auto_cert.go`（30 分钟任务）
- 模型与站点过滤：`model/cert.go`
- 报告：`/Users/ll/Documents/workspace/nginx-ui/nginx-ui-cert-oneclick-renewal-report.md`
---

## 16. 2026-12-17 扩展：非 certbot 证书的签发接管

### 16.1 背景与 nginx-ui 对照

Nginx UI 的证书自动续期只覆盖它自己通过 ACME 签发、并带有 ACME 账号与 challenge 配置的证书记录。
它可以把现有的 Nginx 证书导入证书管理器（`internal/cert/import.go` 中 `ImportExistingCertificate`
会把 `auto_cert` 设为关闭），但导入的第三方/上传证书不会自动续期；其 `CanSwitchAutoRenewal`
也要求证书记录有 challenge method 与域名。要续期这类证书，Nginx UI 的做法是重新用 ACME
签发一张新证书，再让 Nginx 使用新证书。

实测主机 `43.242.200.48` 的证书为 TrustAsia 颁发的 `/root/aliangv.com_nginx/aliangv.com_bundle.crt`，
虽然已安装 certbot，但 `/etc/letsencrypt/renewal` 下没有任何 lineage，因此原 v1 只能显示
“未发现 certbot renewal 配置，仅支持查看”。这不能靠放宽 lineage 匹配解决，必须显式重新签发。

### 16.2 实现

- DTO 与 Wails 方法：`NginxCertItem` 增加 `CanIssue`/`IssueReason`；新增
  `NginxCertIssueRequest`、`NginxCertIssueResult` 与 `App.IssueNginxCert(machineID, request)`。
- 扫描阶段对“可读取、没有 certbot backend、Nginx 运行中、certbot 可用且权限为 root/免密 sudo、
  域名可做 HTTP-01、路径可安全接管”的证书计算 `CanIssue`。
- 前端在证书行显示「签发」动作，并弹出确认框，明确写出：
  - 当前证书不是 certbot 管理，无法直接续期；
  - 将用主机 certbot 向 ACME CA 签发新证书，通常会切换 CA；
  - 域名 DNS 与 80/443 必须可达，签发过程 certbot nginx 插件会临时修改配置并恢复；
  - 当前证书和私钥会备份，原路径改为指向 certbot live 文件的符号链接；不持久改写 Nginx 配置；
  - `nginx -t` 通过才 reload，失败则恢复原证书文件。
- 后端流程：
  1. 重新 probe + scan，按当前扫描结果重新验证 `CanIssue`；
  2. 运行
     `certbot certonly --nginx --cert-name flashshell-<证书路径哈希> ... --preferred-challenges http`
     （无邮箱注册 ACME 账号）；
  3. 备份 Nginx 当前引用的证书/私钥，在相同路径建立指向
     `/etc/letsencrypt/live/<lineage>/fullchain.pem` 与 `privkey.pem` 的符号链接；
  4. `nginx -t` + reload；测试失败时执行回滚脚本恢复原文件；
  5. 重新 probe + scan，使该证书成为 certbot 管理的可再生证书。
- 生成 lineage 名、接管路径、回滚路径都做绝对路径/换行/重复路径校验；所有路径经 shell quote。
- 这条扩展复用现有 vault 锁定拦截、单机 single-flight、进度事件与缓存结构。

### 16.3 边界

- 只支持非通配符的 DNS 域名，且不支持 IP 证书；通配符需要 DNS-01，v1 扩展不实现。
- 不提供 ACME 邮箱；首次注册由 certbot 以无邮箱方式完成。certbot 缺失时只能在用户显式点击“安装 certbot”后自动安装（见 §16.4），探测/扫描/续期过程中不会静默安装。
- 不会接管 `/etc/letsencrypt` 下的证书路径，避免破坏 certbot 自身布局。
- 符号链接接管是原地替换 Nginx 当前引用的证书文件；旧证书和私钥保留为
  `<原路径>.flashshell-backup-<时间>`，回滚或人工核对后由用户自行删除。
- 实测结果：`flashshell-00c0caebe415` 接管后站点证书变为 Let's Encrypt，
  FlashShell 重新扫描显示 `renewable=true`、`backend=certbot`，后续续期进入原 v1 路径。


### 16.4 certbot 缺失时的自动安装（2026-12-17）

- 当扫描发现 Nginx present 但 `hasCertbot=false`，前端区块显示“未检测到 certbot”横幅和“安装 certbot”按钮；
  按钮只有在主机权限为 root 或免密 sudo 时可用，且用户点击后仍需确认。
- 新增 Wails 方法 `App.InstallNginxCertbot(machineID)`：
  - 重新 probe 后，如果已经安装 certbot，则只刷新扫描；
  - 否则构造主机安装脚本并执行，支持 `apt-get`（Debian/Ubuntu，安装 `certbot` 与 `python3-certbot-nginx`）、
    `dnf`/`yum`（RHEL 系）和 `snap`；不支持未知包管理器；
  - 安装后再次 probe，确认 certbot 可执行并取得版本，然后 scan 更新缓存；
  - 安装命令可能由 certbot 软件包自带系统定时任务（不是 FlashShell 创建的后台任务）；FlashShell 本身仍不自动续期。
- 安装失败输出在 UI 中作为错误提示；没有包管理器时给出明确错误，不会静默跳过。
- 自动安装不会修改 Nginx 配置；但安装 certbot nginx 插件可能依赖或安装系统 nginx 包，属于包管理器行为。
- 已验证：Go fake-runner 测试覆盖“安装→重新探测→清单可签发”；安装脚本用 fake apt-get 测试了主包安装失败后回退仅 certbot 的路径。
