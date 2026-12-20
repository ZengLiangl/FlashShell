# MCP 与审计

FlashShell 内置 MCP（Model Context Protocol）服务，把你的服务器、终端、文件、Docker 与 Nginx 工具暴露给 AI 客户端——但**不把 SSH 密钥交给模型**。每一次调用都经过 Token 作用域、主机策略与审批队列三层约束。

## 接入

- **一键接入**：检测已安装的客户端（Cursor、Claude Code、Codex、OpenCode 等），自动签发 Token 并写入配置；Cursor 还可一键写入使用规则。
- **手动接入**：支持 stdio 与 HTTP 两种方式。stdio 适合本地 CLI；HTTP 适合浏览器或隧道场景，通道仅绑定 `127.0.0.1` 或私网 CIDR。
- **Scoped Token**：Token 只保存 SHA-256 摘要，明文仅在签发时展示一次；每个 Token 可限定可见主机范围与 IP 白名单（CIDR）。

## 按主机的 AI 策略

每台主机独立设置策略档位，默认 `disabled`（不会出现在 AI 的服务器列表中）：

| 档位 | 行为 |
| --- | --- |
| `disabled` | AI 无法看到或使用该主机 |
| `readonly` | 仅允许只读命令 |
| `approval` | 高危操作进入审批队列 |
| `allowlist` | 命令前缀 / 正则命中则自动放行，否则审批 |
| `trusted` | 自动放行（含 sudo 需显式开启 `AIAllowSudo`） |

策略实时生效：修改后无需重连，后续 MCP 调用立即按新档位裁决。

## 审批与拦截

- **审批队列**：命中审批的操作会弹出确认卡，标明工具、服务器、来源、命令摘要与完整参数 JSON；5 分钟未响应自动拒绝，支持批量处理与「批准并加白名单」。
- **危险黑名单**：内置危险命令模式，命中直接 `[blocked]`；可自定义补充规则。
- **出站白名单**：检测违规出站端点（如反弹 shell 目标），首次出现需要你确认是否加白。

## 审计与脱敏

- **审计日志**：记录每次调用的工具、类别、服务器、来源、决策（auto / approved / denied / blocked / cancelled）与时间，支持按工具、决策、服务器与时间范围检索，可导出 CSV。
- **敏感库与脱敏**：识别命令输出与参数中的敏感信息（密码、Token、密钥），按规则脱敏后再返回给 AI；内置规则测试器与自定义正则。
- **服务凭据台账**：集中登记服务器凭据元数据，敏感字段值由保险库加密保存，AI 全程不可见明文。

## 凭据保险库

所有敏感凭据（密码、密钥、Token 值）以 **AES-256-GCM** 加密存储：

- 数据密钥（DEK）优先保存在系统钥匙串（macOS Keychain / Windows Credential Manager / Linux Secret Service），避免明文落盘。
- 可选启用**主密码**：DEK 由 Argon2id 派生的密钥包装，即使磁盘与钥匙串同时泄露也需要爆破主密码。
- 支持**空闲自动锁定**：达到设定时长后锁定保险库、断开所有远程会话并清空内存缓存；解锁前敏感操作全部被闸门拦截。

## 相关页面

- [安全与配置](/features/security)
- [Docker / 监控 / 证书](/features/operations)
- [SSH 隧道与网络](/features/tunnel)
