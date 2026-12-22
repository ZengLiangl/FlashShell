package data

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"FlashDock/define"
)

func TestSaveFileServerEncryptsAndKeepsPassword(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "global_config.yaml")
	gcm := NewGlobalConfigManager(configPath)
	if _, err := gcm.LoadGlobalConfig(); err != nil {
		t.Fatalf("LoadGlobalConfig: %v", err)
	}

	form := &define.FileServerForm{
		FileServer: define.FileServer{Name: "ftp-1", Protocol: "FTP", ListHost: "ftp.example.com", ListUser: "bob", FTPTLSMode: "implicit"},
		Password:   "s3cret-pass",
	}
	saved, err := gcm.SaveFileServer(form)
	if err != nil {
		t.Fatalf("SaveFileServer: %v", err)
	}
	if saved.ID == "" || saved.Protocol != define.FileProtocolFTP || saved.ListPort != 990 {
		t.Fatalf("归一失败: %+v", saved)
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cret-pass") {
		t.Fatal("密码不应明文落盘")
	}

	// 编辑时密码留空：保留原密码
	edit := &define.FileServerForm{FileServer: *saved}
	edit.Name = "ftp-renamed"
	if _, err := gcm.SaveFileServer(edit); err != nil {
		t.Fatalf("SaveFileServer edit: %v", err)
	}
	got, err := gcm.GetFileServer(saved.ID)
	if err != nil {
		t.Fatalf("GetFileServer: %v", err)
	}
	if got.Name != "ftp-renamed" || !got.HasPassword {
		t.Fatalf("编辑结果异常: %+v", got)
	}
	s, err := got.GetSensitiveData()
	if err != nil || s.Password != "s3cret-pass" || s.User != "bob" {
		t.Fatalf("解密失败: %+v %v", s, err)
	}

	list, err := gcm.ListFileServers()
	if err != nil || len(list) != 1 {
		t.Fatalf("ListFileServers: %v %d", err, len(list))
	}
	if err := gcm.DeleteFileServer(saved.ID); err != nil {
		t.Fatalf("DeleteFileServer: %v", err)
	}
	list, _ = gcm.ListFileServers()
	if len(list) != 0 {
		t.Fatalf("删除后仍有 %d 条", len(list))
	}
}

func TestFileServerNormalizeDefaults(t *testing.T) {
	s := &define.FileServer{Protocol: "x", ListHost: "h", Encoding: "GBK", FTPTLSMode: "explicit", FTPSkipTLSVerify: true}
	s.Normalize()
	if s.Protocol != define.FileProtocolSFTP || s.ListPort != 22 || s.Encoding != "gb18030" {
		t.Fatalf("SFTP 归一异常: %+v", s)
	}
	if s.FTPTLSMode != "" || s.FTPSkipTLSVerify {
		t.Fatalf("SFTP 不应保留 FTP TLS 字段: %+v", s)
	}
	f := &define.FileServer{Protocol: "ftp", ListHost: "h"}
	f.Normalize()
	if f.ListPort != 21 || f.FTPTLSMode != define.FTPTLSNone || f.Name != "h" {
		t.Fatalf("FTP 归一异常: %+v", f)
	}
}
