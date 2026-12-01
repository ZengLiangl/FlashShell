package data

import (
	"path/filepath"
	"testing"
)

func TestShellSessionRestoreEnabledDefaultsToOff(t *testing.T) {
	if ShellSessionRestoreEnabled(nil) {
		t.Fatalf("nil 配置应按默认关闭处理")
	}
	if ShellSessionRestoreEnabled(&GlobalConfig{}) {
		t.Fatalf("未设置 shellSessionRestore 时应默认关闭")
	}
	off := false
	if ShellSessionRestoreEnabled(&GlobalConfig{ShellSessionRestore: &off}) {
		t.Fatalf("显式关闭时不应开启")
	}
	on := true
	if !ShellSessionRestoreEnabled(&GlobalConfig{ShellSessionRestore: &on}) {
		t.Fatalf("显式开启时应启用恢复")
	}
}

func TestSaveLoadShellSessionRestoreRoundTrip(t *testing.T) {
	t.Setenv(ConfigHomeEnv, t.TempDir())

	tabs := []ShellSessionRestoreTab{
		{SessionID: "local", ConfigName: "local", Kind: "local", TabLabel: "本机", LastCwd: "/Users/me/project"},
		{SessionID: " web1 ", ConfigName: " web1 ", Kind: "remote", TabLabel: "web1", LastCwd: "/srv/app"},
		{ConfigName: "db1", Kind: "remote", TabLabel: "db1"}, // SessionID 为空，按配置名恢复
		{SessionID: "   "}, // 空条目应被丢弃
	}
	if err := SaveShellSessionRestore(tabs); err != nil {
		t.Fatalf("保存恢复状态失败: %v", err)
	}

	loaded, err := LoadShellSessionRestore()
	if err != nil {
		t.Fatalf("读取恢复状态失败: %v", err)
	}
	if len(loaded) != 3 {
		t.Fatalf("期望 3 个标签，实际 %d: %+v", len(loaded), loaded)
	}
	if loaded[0].Kind != "local" || loaded[0].TabLabel != "本机" || loaded[0].LastCwd != "/Users/me/project" {
		t.Fatalf("本机标签未正确恢复: %+v", loaded[0])
	}
	if loaded[1].SessionID != "web1" || loaded[1].ConfigName != "web1" {
		t.Fatalf("远程标签应去除首尾空白: %+v", loaded[1])
	}
	if loaded[2].ConfigName != "db1" || loaded[2].SessionID != "" {
		t.Fatalf("只有 configName 的远程标签应保留配置名: %+v", loaded[2])
	}
}

func TestSaveShellSessionRestoreKeepsEmptyState(t *testing.T) {
	t.Setenv(ConfigHomeEnv, t.TempDir())

	if err := SaveShellSessionRestore([]ShellSessionRestoreTab{
		{SessionID: "local", ConfigName: "local", Kind: "local", TabLabel: "本机"},
	}); err != nil {
		t.Fatalf("保存恢复状态失败: %v", err)
	}
	// 关闭全部标签后应写空列表，下次启动不再恢复
	if err := SaveShellSessionRestore(nil); err != nil {
		t.Fatalf("清空恢复状态失败: %v", err)
	}
	loaded, err := LoadShellSessionRestore()
	if err != nil {
		t.Fatalf("读取恢复状态失败: %v", err)
	}
	if len(loaded) != 0 {
		t.Fatalf("清空后不应再恢复标签: %+v", loaded)
	}
}

func TestGlobalConfigShellSessionRestoreRoundTrip(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "global_config.yaml")
	manager := NewGlobalConfigManager(configPath)

	// 显式关闭：应落盘为 false，重新加载后仍为关闭
	off := false
	if err := manager.SaveGlobalConfig(&GlobalConfig{WindowsName: "FlashShell", ShellSessionRestore: &off}); err != nil {
		t.Fatalf("保存全局配置失败: %v", err)
	}
	loaded, err := manager.LoadGlobalConfig()
	if err != nil {
		t.Fatalf("加载全局配置失败: %v", err)
	}
	if ShellSessionRestoreEnabled(loaded) {
		t.Fatalf("关闭状态未正确持久化")
	}

	// 显式开启：应落盘为 true
	on := true
	if err := manager.SaveGlobalConfig(&GlobalConfig{WindowsName: "FlashShell", ShellSessionRestore: &on}); err != nil {
		t.Fatalf("保存全局配置失败: %v", err)
	}
	loaded, err = manager.LoadGlobalConfig()
	if err != nil {
		t.Fatalf("加载全局配置失败: %v", err)
	}
	if !ShellSessionRestoreEnabled(loaded) {
		t.Fatalf("开启状态未正确持久化")
	}
}
