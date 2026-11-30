//go:build ignore

// 一次性写入 Cursor mcp.json 并签发 scoped token（不启动 GUI）。
package main

import (
	"fmt"
	"os"

	"FlashDock/data"
	"FlashDock/mcp"
)

func main() {
	cm := data.NewConfigManager("", nil)
	if _, err := cm.LoadConfig(); err != nil {
		fmt.Fprintln(os.Stderr, "加载配置失败:", err)
		os.Exit(1)
	}
	svc := mcp.New(cm)
	st := svc.GetSettings()
	st.Enabled = true
	st.AutoStart = true
	if err := svc.UpdateSettings(st); err != nil {
		fmt.Fprintln(os.Stderr, "保存 MCP 设置失败:", err)
		os.Exit(1)
	}
	issued, err := svc.InstallClientWith("cursor", mcp.InstallOpts{TokenName: "Cursor"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "写入 Cursor 配置失败:", err)
		os.Exit(1)
	}
	status := svc.GetStatus()
	fmt.Println("已写入 ~/.cursor/mcp.json")
	fmt.Println("MCP URL:", status.HTTPURL)
	fmt.Println("Token ID:", issued.ID)
	fmt.Println("请重启 FlashShell 以拉起 MCP HTTP，然后在 Cursor 中 Reload MCP。")
	_ = issued.Plaintext
}