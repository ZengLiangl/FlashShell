# 快速开始

5 分钟跑通：安装 → 加机器 → 配变量 → 任务或终端开工。

```text
① 添加机器 → ② 配置环境变量 → ③ 编排流水线 → ④ 任务执行 / 终端开工
```

## 前置准备

- 本机：macOS Apple Silicon 或 Windows x64（其余平台可从源码构建）
- 至少一台可 SSH 登录的 Linux（或只用本机 PTY 也行）
- （可选）已有 Xshell / FinalShell / OpenSSH 等会话，可直接导入

## Step 1：安装 FlashShell

从 [下载页](/download) 或 [Releases](https://github.com/ZengLiangl/FlashShell/releases) 拿到安装包，安装后启动。

首次启动：

- 若 `~/.flashshell/config.yaml` 不存在，自动写入示例业务配置
- 全局数据写入 `~/.flashshell/`

## Step 2：添加第一台机器

**设置 → 机器配置**：

1. 新增主机（地址、端口、用户、密码或私钥）
2. 点「测试连接」
3. 首次连接确认 Host Key 指纹

> **Pro Tip：** 已有 Xshell / FinalShell / OpenSSH / PuTTY / MobaXterm / SecureCRT 会话？直接一键导入，跳过手工录入。

## Step 3：配置环境变量

在 **环境变量** 中设置常用路径，例如：

- `WORKSPACE`
- `PROJECT_ROOT`

业务 YAML 里用 `${WORKSPACE}` 引用，执行前自动替换。

## Step 4：选模式开工

| 模式 | 适合 | 入口 |
| --- | --- | --- |
| 任务 | 发布、构建、批量远程步骤 | 首页「自动化流水线」卡片进入，点子项目「执行」 |
| 终端 | 交互运维、分屏、广播、SFTP | 首页「打开终端」，或在常用主机卡片直接连接 |

两边可以同时开着：左边流水线，右边终端，互不打断。

## 接下来

<div class="cta-row">
  <a class="primary" href="/features/shell">Shell 工作台 →</a>
  <a href="/features/tasks">任务流水线 →</a>
  <a href="/features/mcp">MCP 与审计 →</a>
</div>
