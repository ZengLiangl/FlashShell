# 安全与配置

FlashShell 的默认姿势是「数据留在本机，敏感信息加密保存，AI 调用逐层受限」。

## 凭据保险库

- 所有敏感凭据以 **AES-256-GCM** 加密；数据密钥（DEK）优先保存在系统钥匙串，避免明文落盘。
- 可选启用**主密码**：DEK 由 Argon2id 派生的密钥包装，磁盘与钥匙串同时泄露也无法直接还原。
- **空闲自动锁定**：无操作达到设定时长后锁定，断开所有远程会话并清空内存缓存。
- 解锁遮罩、后端闸门与前端 safeInvoke 三重拦截；锁定时仍可浏览界面，但敏感操作全部暂停。

## Host Key 信任

- 首次连接展示指纹，确认后写入 `~/.flashshell/known_hosts.json`。
- 主机密钥变更时拒绝连接，降低中间人风险。
- 支持导入导出与从系统 `~/.ssh/known_hosts` 导入。

## 配置分层

| 配置 | 路径 | 作用 |
| --- | --- | --- |
| 业务配置 | `config.yaml`（可多文件切换） | 项目与可执行流水线，适合进仓库 |
| 全局配置 | `~/.flashshell/global_config.yaml` | 机器清单、分组、账号模板、主题、代理、`workPaths`、MCP / SFTP / 终端偏好 |
| 快捷键 | `~/.flashshell/shortcuts.json` / `keymaps.json` | 系统级快捷键与键位映射 |

业务配置中的机器条目只保存连接元数据；密码等敏感字段由保险库统一加密，全局账号模板可复用于多台主机。

## 代理与网络

HTTP / SOCKS 代理贯通 SSH 连接、SFTP 与应用更新请求；支持每主机代理覆盖（继承全局 / 直连 / 独立代理）。隧道能力详见 [SSH 隧道与网络](/features/tunnel)。

## 导入与模板

Xshell、FinalShell、OpenSSH config、PuTTY、MobaXterm、SecureCRT 一键导入；CSV 与 JSON 连接模板支持团队共享（导出脱敏）。

## MCP 治理

AI 客户端接入、Scoped Token、按主机策略、审批队列与审计详见 [MCP 与审计](/features/mcp)。

## 体验相关

- 亮 / 暗 / 跟随系统主题，主题色、字体与终端配色可定制
- 快捷键可录制、可重置（macOS 展示 ⌘，Windows / Linux 展示 Ctrl）
- 多窗口、Shell 内存节省模式
- 应用内检查更新 / 下载安装包

## 相关页面

- [快速开始](/guide/quick-start)
- [MCP 与审计](/features/mcp)
- [常见问题](/faq)
- [下载](/download)
