# 常见问题

## 安装与启动

### 首次启动后界面是空的？

首页「自动化流水线」读取业务配置 `~/.flashshell/config.yaml`，「主机」读取全局配置中的机器清单。首次启动会生成示例配置；添加主机或编辑流水线后即可看到内容。数据目录可用 `FLASHSHELL_CONFIG_HOME` 环境变量覆盖。

### Windows 提示未知发布者？

安装包若尚未做 EV 代码签名，系统可能弹警告。可在受信任来源（官方 Releases）确认后继续安装。

### macOS 提示「无法验证开发者」？

右键 FlashShell.app → 打开，或在系统设置 → 隐私与安全性中允许。CI 产物使用 ad-hoc 签名。

### 全局配置会被覆盖吗？

不会。`~/.flashshell/global_config.yaml` **仅在文件不存在时**写入默认值；之后只通过 UI 保存或你主动改文件更新。

## 连接与安全

### AI 客户端能直接拿到我的 SSH 密钥吗？

不能。FlashShell 通过 MCP 暴露工具，AI 只能按 Scoped Token 的主机范围与 IP 白名单调用；实际执行受每台主机的 AI 策略（默认 disabled）与审批队列约束，密码与密钥始终由保险库加密保存。

### 证书续期会一直在后台跑吗？

不会。检测、签发与续期全部由你显式点击触发，没有常驻定时器；操作进行中请勿关闭应用。

### SSH 连不上？

1. 设置 → 机器配置 →「测试连接」
2. 检查用户名 / 端口 / 密钥权限（私钥建议 `chmod 600`）
3. 若走代理，确认 HTTP / SOCKS 已启用并测试连通

### Host Key 怎么管理？

首次连接会确认指纹，信任记录保存在 `~/.flashshell/known_hosts.json`。指纹变更时会拒绝连接以防中间人。

### 密码会明文出现在界面吗？

敏感字段由保险库加密保存（AES-256-GCM），列表侧不以明文展示；启用主密码与空闲锁定后，离开电脑也会自动锁定。

## 任务与 Shell

### 任务跑着的时候能开终端吗？

可以。任务视图与终端工作区并行挂载，切换视图不会断掉已有会话或流水线。

### 远程步骤能中断吗？

可以。停止会关闭活跃 SSH session，并中止步骤执行循环。

### 变量 `${KEY}` 从哪来？

来自全局配置里的环境变量表（`workPaths`）。业务 YAML 里写 `${WORKSPACE}` 会在执行前展开。

## 导入与快捷键

### 能导入哪些客户端的会话？

Xshell、FinalShell、OpenSSH config、PuTTY、MobaXterm、SecureCRT 均可一键导入；另有 CSV 与 JSON 连接模板。

### 快捷键不生效？

到设置 → 快捷键保存后再试。输入框聚焦时默认不抢快捷键，避免和编辑冲突。

## 还有问题？

- 仓库手册：[USAGE.md](https://github.com/ZengLiangl/FlashShell/blob/dev/USAGE.md)
- Issues：[GitHub Issues](https://github.com/ZengLiangl/FlashShell/issues)
