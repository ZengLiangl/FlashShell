# 下载

从 GitHub Releases 获取对应平台安装包。

## 官方发布页

**[github.com/ZengLiangl/FlashShell/releases](https://github.com/ZengLiangl/FlashShell/releases)**

打 tag 发布时，CI 自动构建并发布，命名格式：

```text
FlashShell-<version>-MacOS-Arm64.dmg
FlashShell-<version>-Windows-Amd64.exe
```

## 平台支持

| 平台 | 状态 | 产物 |
| --- | --- | --- |
| macOS Apple Silicon | ✅ 自动发布 | `FlashShell-<version>-MacOS-Arm64.dmg` |
| Windows x64 | ✅ 自动发布 | `FlashShell-<version>-Windows-Amd64.exe` |
| Linux / macOS Intel | 🔧 源码构建 | CI 矩阵已预留，可从源码构建 |

## 安装后第一次启动

1. 启动 **FlashShell**
2. 若 `~/.flashshell/config.yaml` 不存在，会自动写入示例业务配置
3. 全局数据写入 `~/.flashshell/`（机器清单、主题、快捷键、known_hosts、保险库等）
4. 在「设置 → 机器配置」添加主机并测试连接，或一键导入现有会话

## 从源码构建

需要 Go `1.23+`、Node.js `20`、Wails CLI v2.11.0：

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.11.0
git clone https://github.com/ZengLiangl/FlashShell.git
cd FlashShell
(cd frontend && npm ci) && go mod download
wails build
```

产物位于 `build/bin/`。开发热重载用 `wails dev`。

详见 [安装与构建](/guide/installation)。
