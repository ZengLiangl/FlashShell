# 任务流水线

任务流水线把发布、巡检这类重复操作固化成可审阅的 YAML，用图形化编辑器或直接编辑文件来维护。

## 编排模型

```text
Project（项目）
 └── SubProject（子项目 · 点击「执行」）
      └── Command（命令组 · batch / remote）
           └── steps[]（步骤列表）
```

- **Project / SubProject**：业务维度组织，支持描述与工作目录
- **Command**：本地 `batch` 或远程 `remote`；远程命令绑定全局机器清单中的一台主机，支持 `parallel` 并发
- **Step**：具体命令，字符串或对象写法（对象可带 `when` / `retry` / `on_fail`）

## 执行能力

- `retry`：步骤失败后的重试次数
- `on_fail: abort | continue`：失败策略
- `when`：条件表达式，不满足时跳过
- `parallel`：同一子项目内命令并发执行
- `${KEY}`：全局环境变量替换，业务配置与变量中心分离
- **干跑（Dry Run）**：只展开将执行的步骤，不真正执行
- **单命令执行**：可只运行子项目中的某一个 Command
- 输出实时回传：ANSI 颜色、步骤进度与运行日志搜索
- 运行中可停止；本地任务与远程步骤均支持中断
- 内置远程特殊命令：`upload` / `tar` / `chdir` / 备份 / 清理等

## 工作目录解析优先级

1. `Command.workdir`
2. `SubProject.workdir`
3. `Project.workdir`

解析流程：`${KEY}` 替换 → 展开 `~/` → 展开系统环境变量。

## 和 Shell 的配合

发布失败时，从任务视图一键跳到该主机的终端排查，无需另开客户端。任务是「固化流程」，Shell 是「临场处理」，两者各自保活、互不打断。

## 相关页面

- [快速开始](/guide/quick-start)
- [SFTP 文件管理](/features/sftp)
- [Docker / 监控 / 证书](/features/operations)
- [安全与配置](/features/security)
