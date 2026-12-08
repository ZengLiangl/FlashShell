package cmds

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"FlashDock/define"
)

func TestUploadFileNilSFTPReturnsErrorWithoutPanic(t *testing.T) {
	tmpFile := filepath.Join(t.TempDir(), "sample.jar")
	if err := os.WriteFile(tmpFile, []byte("hello"), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}

	// nil RemoteMachine
	if err := uploadFile(nil, tmpFile, "/tmp/sample.jar", "sample.jar", nil); err == nil {
		t.Fatal("expected error for nil RemoteMachine")
	}

	// RemoteMachine with nil SFTPClient (e.g. borrowed lazy-SFTP Shell connection that is not connected)
	rm := define.NewRemoteMachine()
	err := uploadFile(rm, tmpFile, "/tmp/sample.jar", "sample.jar", nil)
	if err == nil {
		t.Fatal("expected error when SFTPClient is nil and SSH is not connected")
	}
	if !strings.Contains(err.Error(), "SSH客户端未连接") {
		t.Fatalf("unexpected error: %v", err)
	}
}
