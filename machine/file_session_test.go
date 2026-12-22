package machine

import (
	"context"
	"testing"
	"time"

	"FlashDock/define"
)

type fakeFileClient struct {
	closed bool
}

func (f *fakeFileClient) Protocol() string   { return define.FileProtocolFTP }
func (f *fakeFileClient) InitialDir() string { return "/" }
func (f *fakeFileClient) ListDir(string, bool) ([]define.SftpEntry, error) {
	return nil, nil
}
func (f *fakeFileClient) Stat(string) (*define.SftpEntry, error) { return nil, nil }
func (f *fakeFileClient) Mkdir(string) error                     { return nil }
func (f *fakeFileClient) MkdirAll(string) error                  { return nil }
func (f *fakeFileClient) Rename(string, string) error            { return nil }
func (f *fakeFileClient) Chmod(string, uint32) error             { return nil }
func (f *fakeFileClient) Remove(string) error                    { return nil }
func (f *fakeFileClient) ReadFile(string, int64) ([]byte, error) { return nil, nil }
func (f *fakeFileClient) WriteFile(string, []byte) error         { return nil }
func (f *fakeFileClient) DownloadFile(context.Context, string, string, TransferProgressFunc) error {
	return nil
}
func (f *fakeFileClient) UploadFile(context.Context, string, string, bool, TransferProgressFunc) error {
	return nil
}
func (f *fakeFileClient) SetModTime(string, time.Time) error { return nil }
func (f *fakeFileClient) SupportsChmod() bool                { return false }
func (f *fakeFileClient) IsAlive() bool                      { return !f.closed }
func (f *fakeFileClient) Close() error                       { f.closed = true; return nil }

func TestIsFileSessionID(t *testing.T) {
	id := NewFileSessionID()
	if !IsFileSessionID(id) {
		t.Fatalf("expected %q to be file session id", id)
	}
	if IsFileSessionID("abc-123") {
		t.Fatal("terminal session id should not match")
	}
}

func TestFileSessionPoolLifecycle(t *testing.T) {
	pool := NewFileSessionPool()
	a := &fakeFileClient{}
	b := &fakeFileClient{}
	pool.Add(&FileSession{Client: a, Status: define.FileSessionStatus{SessionID: "fs:a", ConnectedAt: 1}})
	pool.Add(&FileSession{Client: b, Status: define.FileSessionStatus{SessionID: "fs:b", ConnectedAt: 2}})
	list := pool.List()
	if len(list) != 2 || list[0].SessionID != "fs:a" || !list[0].Connected {
		t.Fatalf("unexpected list: %+v", list)
	}
	if _, err := pool.Client("fs:a"); err != nil {
		t.Fatalf("client: %v", err)
	}
	if err := pool.Remove("fs:a"); err != nil || !a.closed {
		t.Fatalf("remove should close client")
	}
	if _, err := pool.Get("fs:a"); err == nil {
		t.Fatal("removed session should not exist")
	}
	pool.DisconnectAll()
	if !b.closed || pool.Len() != 0 {
		t.Fatal("disconnect all should close every client")
	}
}

func TestFileAllocateUniqueRemotePathNoConflict(t *testing.T) {
	c := &fakeStatClient{existing: map[string]bool{"/d/a.txt": true, "/d/a (1).txt": true}}
	got, err := FileAllocateUniqueRemotePath(c, "/d/a.txt")
	if err != nil || got != "/d/a (2).txt" {
		t.Fatalf("got %q err %v", got, err)
	}
}

type fakeStatClient struct {
	fakeFileClient
	existing map[string]bool
}

func (f *fakeStatClient) Stat(p string) (*define.SftpEntry, error) {
	if f.existing[p] {
		return &define.SftpEntry{Path: p}, nil
	}
	return nil, errNotExistForTest
}

var errNotExistForTest = &notExistErr{}

type notExistErr struct{}

func (*notExistErr) Error() string { return "no such file" }
