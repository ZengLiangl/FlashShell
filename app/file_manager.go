package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"FlashDock/data"
	"FlashDock/define"
	"FlashDock/machine"

	"github.com/google/uuid"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const fileServersChangedEvent = "file-servers:changed"

func (a *App) ensureFileSessions() *machine.FileSessionPool {
	if a.fileSessions == nil {
		a.fileSessions = machine.NewFileSessionPool()
	}
	return a.fileSessions
}

func (a *App) fileClient(sessionID string) (machine.RemoteFileClient, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	return a.ensureFileSessions().Client(sessionID)
}

func (a *App) fileSessionLabel(sessionID string) string {
	if s, err := a.ensureFileSessions().Get(sessionID); err == nil {
		return s.Status.Label
	}
	return ""
}

func (a *App) emitFileServersChanged() {
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, fileServersChangedEvent)
	}
}

// ---------- 文件服务器管理 ----------

// GetFileServers 文件服务器列表（不含凭据）
func (a *App) GetFileServers() ([]define.FileServer, error) {
	return a.configManager.ListFileServers()
}

// GetFileServerDetail 文件服务器详情（编辑表单用，不回传密码）
func (a *App) GetFileServerDetail(id string) (*define.FileServer, error) {
	return a.configManager.GetFileServer(id)
}

// SaveFileServer 新增或更新文件服务器；密码留空表示保留原密码
func (a *App) SaveFileServer(form define.FileServerForm) (*define.FileServer, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	out, err := a.configManager.SaveFileServer(&form)
	if err != nil {
		return nil, err
	}
	a.emitFileServersChanged()
	return out, nil
}

// DeleteFileServer 删除文件服务器
func (a *App) DeleteFileServer(id string) error {
	if err := a.requireUnlocked(); err != nil {
		return err
	}
	if err := a.configManager.DeleteFileServer(id); err != nil {
		return err
	}
	a.emitFileServersChanged()
	return nil
}

// ---------- 会话 ----------

// ConnectFileSession 建立文件会话：已保存服务器 / 已有 SSH 主机（仅 SFTP）/ 快速连接
func (a *App) ConnectFileSession(spec define.FileConnectSpec) (*define.FileSessionStatus, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	status := define.FileSessionStatus{
		SessionID:   machine.NewFileSessionID(),
		ConnectedAt: time.Now().UnixMilli(),
	}
	var client machine.RemoteFileClient
	var err error
	switch {
	case strings.TrimSpace(spec.ServerID) != "":
		client, err = a.connectSavedFileServer(spec, &status)
	case strings.TrimSpace(spec.MachineName) != "":
		client, err = a.connectMachineAsFileServer(spec, &status)
	default:
		client, err = a.connectQuickFileServer(spec, &status)
	}
	if err != nil {
		return nil, err
	}
	status.Protocol = client.Protocol()
	status.InitialDir = client.InitialDir()
	status.HomeDir = status.InitialDir
	status.CanChmod = client.SupportsChmod()
	status.Connected = true
	a.ensureFileSessions().Add(&machine.FileSession{Client: client, Status: status})
	data.AppLogf("文件会话已连接: %s %s@%s:%d", status.Protocol, status.User, status.Host, status.Port)
	return &status, nil
}

func (a *App) connectSavedFileServer(spec define.FileConnectSpec, status *define.FileSessionStatus) (machine.RemoteFileClient, error) {
	server, err := a.configManager.GetFileServer(spec.ServerID)
	if err != nil {
		return nil, err
	}
	sensitive, err := server.GetSensitiveData()
	if err != nil {
		return nil, friendlyVaultErr(err)
	}
	preferred := strings.TrimSpace(spec.RemotePath)
	if preferred == "" {
		preferred = server.RemotePath
	}
	port := sensitive.Port
	if port <= 0 {
		port = define.DefaultFilePort(server.Protocol, server.FTPTLSMode)
	}
	status.Label = server.Name
	status.Host = sensitive.Host
	status.Port = port
	status.User = sensitive.User
	status.ServerID = server.ID
	status.LocalPath = server.LocalPath
	if server.Protocol == define.FileProtocolFTP {
		return machine.DialFTPFileClient(machine.FTPDialOptions{
			Host:         sensitive.Host,
			Port:         port,
			User:         sensitive.User,
			Password:     sensitive.Password,
			TLSMode:      server.FTPTLSMode,
			SkipVerify:   server.FTPSkipTLSVerify,
			DisableEPSV:  server.FTPDisableEPSV,
			Encoding:     server.Encoding,
			ProxyMachine: &define.Machine{ProxyOverride: server.ProxyOverride},
		}, preferred)
	}
	m, err := server.ToMachine()
	if err != nil {
		return nil, friendlyVaultErr(err)
	}
	return machine.DialSFTPFileClient(m, preferred)
}

func (a *App) connectMachineAsFileServer(spec define.FileConnectSpec, status *define.FileSessionStatus) (machine.RemoteFileClient, error) {
	name := strings.TrimSpace(spec.MachineName)
	m := a.configManager.GetMachine(name)
	if m == nil {
		return nil, fmt.Errorf("主机不存在: %s", name)
	}
	cm, err := a.machineForConnect(m)
	if err != nil {
		return nil, err
	}
	if s, err := cm.GetSensitiveData(); err == nil && s != nil {
		status.Host = s.Host
		status.Port = s.Port
		status.User = s.User
	}
	if status.Port <= 0 {
		status.Port = 22
	}
	status.Label = m.Name
	status.MachineName = m.Name
	return machine.DialSFTPFileClient(cm, spec.RemotePath)
}

func (a *App) connectQuickFileServer(spec define.FileConnectSpec, status *define.FileSessionStatus) (machine.RemoteFileClient, error) {
	spec.Host = strings.TrimSpace(spec.Host)
	spec.User = strings.TrimSpace(spec.User)
	if spec.Host == "" {
		return nil, fmt.Errorf("请填写服务器地址")
	}
	protocol := define.NormalizeFileProtocol(spec.Protocol)
	port := spec.Port
	if port <= 0 || port > 65535 {
		port = define.DefaultFilePort(protocol, spec.FTPTLSMode)
	}
	status.Host = spec.Host
	status.Port = port
	status.User = spec.User
	status.Label = spec.Host
	if spec.User != "" {
		status.Label = spec.User + "@" + spec.Host
	}
	if protocol == define.FileProtocolFTP {
		return machine.DialFTPFileClient(machine.FTPDialOptions{
			Host:       spec.Host,
			Port:       port,
			User:       spec.User,
			Password:   spec.Password,
			TLSMode:    spec.FTPTLSMode,
			SkipVerify: spec.FTPSkipVerify,
			Encoding:   spec.Encoding,
		}, spec.RemotePath)
	}
	if spec.User == "" {
		return nil, fmt.Errorf("请填写用户名")
	}
	spec.Port = port
	return machine.DialSFTPFileClient(define.TransientFileMachine(spec), spec.RemotePath)
}

// DisconnectFileSession 断开文件会话
func (a *App) DisconnectFileSession(sessionID string) error {
	if a.externalEdits != nil {
		a.externalEdits.stopForMachine(sessionID)
	}
	return a.ensureFileSessions().Remove(sessionID)
}

// ListFileSessions 当前文件会话
func (a *App) ListFileSessions() []define.FileSessionStatus {
	return a.ensureFileSessions().List()
}

// ---------- 远端操作 ----------

func cleanRemotePath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", fmt.Errorf("路径为空")
	}
	return path.Clean(p), nil
}

// ListFileRemoteDir 列出远端目录
func (a *App) ListFileRemoteDir(sessionID, dir string, showHidden bool) ([]define.SftpEntry, error) {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return nil, err
	}
	return client.ListDir(strings.TrimSpace(dir), showHidden)
}

// StatFileRemotePath 远端路径信息
func (a *App) StatFileRemotePath(sessionID, remotePath string) (*define.SftpEntry, error) {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return nil, err
	}
	p, err := cleanRemotePath(remotePath)
	if err != nil {
		return nil, err
	}
	return client.Stat(p)
}

// FileRemoteDirExists 远端目录是否存在
func (a *App) FileRemoteDirExists(sessionID, remotePath string) (bool, error) {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return false, err
	}
	p, err := cleanRemotePath(remotePath)
	if err != nil {
		return false, err
	}
	ok, e, err := machine.FileRemoteExists(client, p)
	if err != nil || !ok || e == nil {
		return false, err
	}
	return e.IsDir, nil
}

// MkdirFileRemotePath 新建远端目录
func (a *App) MkdirFileRemotePath(sessionID, remotePath string) error {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return err
	}
	p, err := cleanRemotePath(remotePath)
	if err != nil {
		return err
	}
	return client.Mkdir(p)
}

// RenameFileRemotePath 重命名远端路径
func (a *App) RenameFileRemotePath(sessionID, oldPath, newPath string) error {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return err
	}
	src, err := cleanRemotePath(oldPath)
	if err != nil {
		return err
	}
	dst, err := cleanRemotePath(newPath)
	if err != nil {
		return err
	}
	if src == dst {
		return nil
	}
	if ok, _, _ := machine.FileRemoteExists(client, dst); ok {
		return fmt.Errorf("目标已存在: %s", path.Base(dst))
	}
	return client.Rename(src, dst)
}

// ChmodFileRemotePath 修改远端权限（Unix mode，如 0755）
func (a *App) ChmodFileRemotePath(sessionID, remotePath string, mode uint32) error {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return err
	}
	if !client.SupportsChmod() {
		return fmt.Errorf("当前协议不支持修改权限")
	}
	p, err := cleanRemotePath(remotePath)
	if err != nil {
		return err
	}
	return client.Chmod(p, mode)
}

// DeleteFileRemotePath 删除远端文件或目录（目录递归）
func (a *App) DeleteFileRemotePath(sessionID, remotePath string) error {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return err
	}
	p, err := cleanRemotePath(remotePath)
	if err != nil {
		return err
	}
	if p == "/" || p == "." {
		return fmt.Errorf("非法路径")
	}
	return client.Remove(p)
}

// CopyFileRemotePath 同会话复制到目标路径；目标存在时自动改名，返回实际目标
func (a *App) CopyFileRemotePath(sessionID, srcPath, dstPath string) (string, error) {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return "", err
	}
	src, err := cleanRemotePath(srcPath)
	if err != nil {
		return "", err
	}
	dst, err := cleanRemotePath(dstPath)
	if err != nil {
		return "", err
	}
	dst, err = machine.FileAllocateUniqueRemotePath(client, dst)
	if err != nil {
		return "", err
	}
	return dst, machine.FileRemoteCopy(context.Background(), client, src, dst)
}

// MoveFileRemotePath 同会话移动到目标路径
func (a *App) MoveFileRemotePath(sessionID, srcPath, dstPath string) error {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return err
	}
	src, err := cleanRemotePath(srcPath)
	if err != nil {
		return err
	}
	dst, err := cleanRemotePath(dstPath)
	if err != nil {
		return err
	}
	if src == dst {
		return nil
	}
	if strings.HasPrefix(dst+"/", src+"/") {
		return fmt.Errorf("不能移动到自身子目录")
	}
	if ok, _, _ := machine.FileRemoteExists(client, dst); ok {
		return fmt.Errorf("目标已存在: %s", path.Base(dst))
	}
	return machine.FileRemoteMove(context.Background(), client, src, dst)
}

// ReadFileRemoteText 读取远端小文件（内置编辑）
func (a *App) ReadFileRemoteText(sessionID, remotePath string) (string, error) {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return "", err
	}
	p, err := cleanRemotePath(remotePath)
	if err != nil {
		return "", err
	}
	info, err := client.Stat(p)
	if err != nil {
		return "", err
	}
	if info.IsDir {
		return "", fmt.Errorf("不能编辑目录")
	}
	if info.Size > shellRemoteEditMaxSize {
		return "", fmt.Errorf("文件超过 %dMB，请用系统应用打开", shellRemoteEditMaxSize/(1024*1024))
	}
	raw, err := client.ReadFile(p, shellRemoteEditMaxSize)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// SaveFileRemoteText 保存远端小文件
func (a *App) SaveFileRemoteText(sessionID, remotePath, content string) error {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return err
	}
	p, err := cleanRemotePath(remotePath)
	if err != nil {
		return err
	}
	return client.WriteFile(p, []byte(content))
}

// OpenFileRemoteExternal 下载到临时目录并用关联/外置编辑器/系统默认打开
func (a *App) OpenFileRemoteExternal(sessionID, remotePath string) error {
	cfg, _ := a.GetGlobalConfig()
	return a.openFileRemoteExternal(sessionID, remotePath, "", false, data.SftpAutoSyncEnabled(cfg))
}

// OpenFileRemoteWithApp 下载到临时目录并用指定应用打开
func (a *App) OpenFileRemoteWithApp(sessionID, remotePath, appPath string, enableWatch bool) error {
	appPath = strings.TrimSpace(appPath)
	if appPath == "" {
		return fmt.Errorf("请选择应用程序")
	}
	return a.openFileRemoteExternal(sessionID, remotePath, appPath, false, enableWatch)
}

// OpenFileRemoteSystemDefault 下载到临时目录并用系统默认程序打开
func (a *App) OpenFileRemoteSystemDefault(sessionID, remotePath string, enableWatch bool) error {
	return a.openFileRemoteExternal(sessionID, remotePath, "", true, enableWatch)
}

func (a *App) openFileRemoteExternal(sessionID, remotePath, appPath string, forceOSDefault, enableWatch bool) error {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return err
	}
	p, err := cleanRemotePath(remotePath)
	if err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp("", "flashdock-remote-*")
	if err != nil {
		return err
	}
	localPath := filepath.Join(tmpDir, path.Base(p))
	if err := client.DownloadFile(context.Background(), p, localPath, nil); err != nil {
		_ = os.RemoveAll(tmpDir)
		return err
	}
	if enableWatch {
		if err := a.startExternalEditWatch(sessionID, p, localPath); err != nil {
			_ = os.RemoveAll(tmpDir)
			return fmt.Errorf("启动编辑监听失败: %w", err)
		}
	}
	var openErr error
	switch {
	case forceOSDefault:
		openErr = openWithSystemDefault(localPath)
	case appPath != "":
		openErr = openWithApplication(localPath, appPath)
	default:
		openErr = a.openExternalPath(localPath)
	}
	if openErr != nil {
		if enableWatch {
			a.externalEdits.stop(externalEditKey(sessionID, p))
		}
		_ = os.RemoveAll(tmpDir)
		return openErr
	}
	return nil
}

// CheckFileUploadConflict 检测上传到远端目录的同名冲突；无冲突或内容未变返回 nil
func (a *App) CheckFileUploadConflict(sessionID, localPath, remoteDir string) (*define.FileTransferConflict, error) {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return nil, err
	}
	localPath = strings.TrimSpace(localPath)
	dir, err := cleanRemotePath(remoteDir)
	if err != nil {
		return nil, err
	}
	return machine.FileCheckUploadConflict(client, localPath, path.Join(dir, filepath.Base(localPath)))
}

// CheckFileDownloadConflict 检测下载到本地目录的同名冲突
func (a *App) CheckFileDownloadConflict(sessionID, remotePath, localDir string) (*define.FileTransferConflict, error) {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return nil, err
	}
	p, err := cleanRemotePath(remotePath)
	if err != nil {
		return nil, err
	}
	localDir = strings.TrimSpace(localDir)
	if localDir == "" {
		return nil, fmt.Errorf("本地目录为空")
	}
	return machine.FileCheckDownloadConflict(client, p, filepath.Join(localDir, path.Base(p)))
}

// ---------- 传输 ----------

// StartFileUpload 上传本地文件/目录到远端目录（异步）。conflictAction: replace | duplicate | merge
func (a *App) StartFileUpload(sessionID, localPath, remoteDir, conflictAction string) (string, error) {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return "", err
	}
	localPath = strings.TrimSpace(localPath)
	dir, err := cleanRemotePath(remoteDir)
	if err != nil {
		return "", err
	}
	conflictAction = strings.ToLower(strings.TrimSpace(conflictAction))
	switch conflictAction {
	case "":
		conflictAction = "replace"
	case "replace", "duplicate", "merge":
	default:
		return "", fmt.Errorf("不支持的冲突策略: %s", conflictAction)
	}
	info, err := os.Stat(localPath)
	if err != nil {
		return "", fmt.Errorf("本地路径不存在: %w", err)
	}
	remotePath := path.Join(dir, info.Name())
	if conflictAction == "duplicate" {
		if remotePath, err = machine.FileAllocateUniqueRemotePath(client, remotePath); err != nil {
			return "", err
		}
	}
	now := time.Now().Unix()
	rec := &define.SftpTransferRecord{
		ID:             uuid.NewString(),
		MachineName:    sessionID,
		SessionLabel:   a.fileSessionLabel(sessionID),
		Direction:      "upload",
		Name:           path.Base(remotePath),
		LocalPath:      localPath,
		RemotePath:     remotePath,
		IsDir:          info.IsDir(),
		ConflictAction: conflictAction,
		Status:         "pending",
		StartedAt:      now,
		UpdatedAt:      now,
	}
	if !info.IsDir() {
		rec.Total = info.Size()
	}
	a.upsertTransfer(rec)
	a.launchTransfer(rec)
	return rec.ID, nil
}

// StartFileDownload 下载远端文件/目录到本地目录（异步）。conflictAction: replace | duplicate
func (a *App) StartFileDownload(sessionID, remotePath, localDir, conflictAction string) (string, error) {
	client, err := a.fileClient(sessionID)
	if err != nil {
		return "", err
	}
	p, err := cleanRemotePath(remotePath)
	if err != nil {
		return "", err
	}
	if p == "/" {
		return "", fmt.Errorf("不能下载根目录")
	}
	localDir = strings.TrimSpace(localDir)
	if localDir == "" {
		if localDir, err = a.GetShellDownloadDir(); err != nil {
			return "", err
		}
	}
	entry, err := client.Stat(p)
	if err != nil {
		return "", fmt.Errorf("远端路径不存在: %w", err)
	}
	localPath := filepath.Join(localDir, path.Base(p))
	if strings.EqualFold(strings.TrimSpace(conflictAction), "duplicate") {
		localPath = machine.UniqueLocalPath(localPath)
	}
	now := time.Now().Unix()
	rec := &define.SftpTransferRecord{
		ID:             uuid.NewString(),
		MachineName:    sessionID,
		SessionLabel:   a.fileSessionLabel(sessionID),
		Direction:      "download",
		Name:           filepath.Base(localPath),
		LocalPath:      localPath,
		RemotePath:     p,
		IsDir:          entry.IsDir,
		ConflictAction: strings.ToLower(strings.TrimSpace(conflictAction)),
		Status:         "pending",
		StartedAt:      now,
		UpdatedAt:      now,
	}
	if !entry.IsDir {
		rec.Total = entry.Size
	}
	a.upsertTransfer(rec)
	a.launchTransfer(rec)
	return rec.ID, nil
}

// runFileSessionTransfer 文件会话（fs:）传输执行体，由传输队列调度
func (a *App) runFileSessionTransfer(cp *define.SftpTransferRecord) error {
	client, err := a.fileClient(cp.MachineName)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.registerTransferCancel(cp.ID, cancel)
	defer a.unregisterTransferCancel(cp.ID)
	a.updateTransferProgress(cp.ID, cp.Transferred, cp.Total, 0)
	progress := func(transferred, total int64, speedBPS float64) {
		a.updateTransferProgress(cp.ID, transferred, total, speedBPS)
	}
	if cp.Direction == "download" {
		if cp.IsDir {
			return machine.FileDownloadDir(ctx, client, cp.RemotePath, cp.LocalPath, progress)
		}
		return client.DownloadFile(ctx, cp.RemotePath, cp.LocalPath, progress)
	}
	if cp.IsDir {
		// 首次 replace 全量覆盖；merge 或续传时跳过大小与修改时间一致的文件
		overwrite := cp.ConflictAction == "replace" && cp.Transferred == 0
		return machine.FileUploadDir(ctx, client, cp.LocalPath, cp.RemotePath, overwrite, progress)
	}
	if err := client.UploadFile(ctx, cp.LocalPath, cp.RemotePath, false, progress); err != nil {
		return err
	}
	return nil
}

// StartFileFolderSync 文件会话的文件夹同步（upload | download | both；按大小+修改时间跳过未变更）
func (a *App) StartFileFolderSync(sessionID, localDir, remoteDir, direction string) (string, error) {
	if _, err := a.fileClient(sessionID); err != nil {
		return "", err
	}
	localDir = strings.TrimSpace(localDir)
	remoteDir = strings.TrimSpace(remoteDir)
	if localDir == "" || remoteDir == "" {
		return "", fmt.Errorf("请填写本地与远端目录")
	}
	direction = strings.ToLower(strings.TrimSpace(direction))
	switch direction {
	case "":
		direction = "upload"
	case "upload", "download", "both":
	default:
		return "", fmt.Errorf("不支持的同步方向: %s", direction)
	}
	id := uuid.NewString()
	go a.runFileFolderSync(id, sessionID, localDir, path.Clean(remoteDir), direction)
	return id, nil
}

func (a *App) runFileFolderSync(id, sessionID, localDir, remoteDir, direction string) {
	now := time.Now().Unix()
	rec := &define.SftpTransferRecord{
		ID:           id,
		MachineName:  sessionID,
		SessionLabel: a.fileSessionLabel(sessionID),
		Direction:    "sync-" + direction,
		Name:         filepath.Base(localDir) + " ↔ " + remoteDir,
		LocalPath:    localDir,
		RemotePath:   remoteDir,
		IsDir:        true,
		Status:       "running",
		StartedAt:    now,
		UpdatedAt:    now,
	}
	a.upsertTransfer(rec)
	fail := func(err error) {
		rec.Status = "error"
		rec.Error = err.Error()
		rec.FinishedAt = time.Now().Unix()
		a.upsertTransfer(rec)
	}
	client, err := a.fileClient(sessionID)
	if err != nil {
		fail(err)
		return
	}
	skipUnchanged := true
	if cfg, err := a.GetGlobalConfig(); err == nil {
		skipUnchanged = data.SftpSkipUnchangedEnabled(cfg)
	}
	localFiles := map[string]define.LocalFileEntry{}
	if err := a.walkLocalFiles(localDir, "", localFiles); err != nil {
		fail(err)
		return
	}
	remoteFiles := map[string]define.SftpEntry{}
	if err := walkFileClientTree(client, remoteDir, "", remoteFiles); err != nil && direction != "upload" {
		fail(err)
		return
	}
	jobs := make([]syncFileJob, 0)
	if direction == "upload" || direction == "both" {
		for rel, le := range localFiles {
			re, ok := remoteFiles[rel]
			if ok && skipUnchanged && machine.SameSizeAndMtime(le.Size, time.Unix(le.ModTime, 0), re.Size, time.Unix(re.ModTime, 0)) {
				continue
			}
			jobs = append(jobs, syncFileJob{rel: rel, localPath: le.Path, remotePath: path.Join(remoteDir, rel), action: "upload"})
		}
	}
	if direction == "download" || direction == "both" {
		for rel, re := range remoteFiles {
			le, ok := localFiles[rel]
			if ok && skipUnchanged && machine.SameSizeAndMtime(le.Size, time.Unix(le.ModTime, 0), re.Size, time.Unix(re.ModTime, 0)) {
				continue
			}
			if ok && direction == "both" && le.ModTime >= re.ModTime {
				continue
			}
			jobs = append(jobs, syncFileJob{rel: rel, localPath: filepath.Join(localDir, filepath.FromSlash(rel)), remotePath: re.Path, action: "download"})
		}
	}
	rec.Total = int64(len(jobs))
	a.upsertTransfer(rec)
	ctx := context.Background()
	onFileSpeed := func(_, _ int64, speedBPS float64) {
		if speedBPS <= 0 {
			return
		}
		rec.SpeedBPS = speedBPS
		rec.UpdatedAt = time.Now().Unix()
		a.upsertTransfer(rec)
	}
	for i, job := range jobs {
		if job.action == "upload" {
			if err := client.MkdirAll(path.Dir(job.remotePath)); err != nil {
				fail(err)
				return
			}
			if err := client.UploadFile(ctx, job.localPath, job.remotePath, true, onFileSpeed); err != nil {
				fail(err)
				return
			}
			if info, err := os.Stat(job.localPath); err == nil {
				_ = client.SetModTime(job.remotePath, info.ModTime())
			}
		} else {
			if err := client.DownloadFile(ctx, job.remotePath, job.localPath, onFileSpeed); err != nil {
				fail(err)
				return
			}
		}
		rec.Transferred = int64(i + 1)
		rec.Percent = float64(rec.Transferred) / float64(max64(rec.Total, 1)) * 100
		rec.UpdatedAt = time.Now().Unix()
		a.upsertTransfer(rec)
	}
	rec.Status = "done"
	rec.Percent = 100
	rec.FinishedAt = time.Now().Unix()
	a.upsertTransfer(rec)
}

func walkFileClientTree(client machine.RemoteFileClient, root, rel string, out map[string]define.SftpEntry) error {
	dir := root
	if rel != "" {
		dir = path.Join(root, rel)
	}
	entries, err := client.ListDir(dir, false)
	if err != nil {
		return err
	}
	for _, e := range entries {
		childRel := e.Name
		if rel != "" {
			childRel = path.Join(rel, e.Name)
		}
		if e.IsDir {
			if err := walkFileClientTree(client, root, childRel, out); err != nil {
				return err
			}
			continue
		}
		out[childRel] = e
	}
	return nil
}

// ---------- 本地文件操作 ----------

// GetLocalQuickPaths 本地快捷目录：主目录、桌面、下载、文稿与磁盘卷
func (a *App) GetLocalQuickPaths() []define.LocalQuickPath {
	out := make([]define.LocalQuickPath, 0, 8)
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		out = append(out, define.LocalQuickPath{Key: "home", Label: filepath.Base(home), Path: home, Kind: "home"})
		for _, item := range []struct{ key, dir, label string }{
			{"desktop", "Desktop", "桌面"},
			{"downloads", "Downloads", "下载"},
			{"documents", "Documents", "文稿"},
		} {
			p := filepath.Join(home, item.dir)
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				out = append(out, define.LocalQuickPath{Key: item.key, Label: item.label, Path: p, Kind: item.key})
			}
		}
	}
	for _, v := range listLocalVolumes() {
		out = append(out, define.LocalQuickPath{Key: "vol:" + v, Label: volumeLabel(v), Path: v, Kind: "volume"})
	}
	return out
}

func listLocalVolumes() []string {
	var out []string
	switch goruntime.GOOS {
	case "windows":
		for c := 'A'; c <= 'Z'; c++ {
			p := string(c) + `:\`
			if _, err := os.Stat(p); err == nil {
				out = append(out, p)
			}
		}
	case "darwin":
		out = append(out, "/")
		if entries, err := os.ReadDir("/Volumes"); err == nil {
			for _, e := range entries {
				p := filepath.Join("/Volumes", e.Name())
				if real, err := filepath.EvalSymlinks(p); err == nil && real == "/" {
					continue
				}
				out = append(out, p)
			}
		}
	default:
		out = append(out, "/")
		for _, base := range []string{"/mnt", "/media/" + os.Getenv("USER")} {
			if entries, err := os.ReadDir(base); err == nil {
				for _, e := range entries {
					if e.IsDir() {
						out = append(out, filepath.Join(base, e.Name()))
					}
				}
			}
		}
	}
	return out
}

func volumeLabel(p string) string {
	if p == "/" {
		if goruntime.GOOS == "darwin" {
			return "Macintosh HD"
		}
		return "/"
	}
	if goruntime.GOOS == "windows" {
		return strings.TrimSuffix(p, `\`)
	}
	return filepath.Base(p)
}

func cleanLocalPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", fmt.Errorf("路径为空")
	}
	return filepath.Clean(p), nil
}

// isProtectedLocalPath 根目录、卷根与用户主目录禁止删除/移动
func isProtectedLocalPath(p string) bool {
	if p == filepath.Dir(p) {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && filepath.Clean(home) == p {
		return true
	}
	return goruntime.GOOS == "darwin" && filepath.Dir(p) == "/Volumes"
}

// MkdirLocalPath 新建本地目录
func (a *App) MkdirLocalPath(p string) error {
	p, err := cleanLocalPath(p)
	if err != nil {
		return err
	}
	if _, err := os.Stat(p); err == nil {
		return fmt.Errorf("已存在同名文件或目录")
	}
	return os.Mkdir(p, 0o755)
}

// RenameLocalPath 重命名本地路径
func (a *App) RenameLocalPath(oldPath, newPath string) error {
	src, err := cleanLocalPath(oldPath)
	if err != nil {
		return err
	}
	dst, err := cleanLocalPath(newPath)
	if err != nil {
		return err
	}
	if src == dst {
		return nil
	}
	if isProtectedLocalPath(src) {
		return fmt.Errorf("不允许重命名该目录")
	}
	if _, err := os.Lstat(dst); err == nil && !strings.EqualFold(src, dst) {
		return fmt.Errorf("目标已存在: %s", filepath.Base(dst))
	}
	return os.Rename(src, dst)
}

// DeleteLocalPath 删除本地文件或目录（目录递归）
func (a *App) DeleteLocalPath(p string) error {
	p, err := cleanLocalPath(p)
	if err != nil {
		return err
	}
	if isProtectedLocalPath(p) {
		return fmt.Errorf("不允许删除该目录")
	}
	if _, err := os.Lstat(p); err != nil {
		return err
	}
	return os.RemoveAll(p)
}

// CopyLocalPath 复制本地文件/目录到目标目录；同名时自动改名，返回实际目标路径
func (a *App) CopyLocalPath(srcPath, dstDir string) (string, error) {
	src, err := cleanLocalPath(srcPath)
	if err != nil {
		return "", err
	}
	dir, err := cleanLocalPath(dstDir)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(dir+string(filepath.Separator), src+string(filepath.Separator)) {
		return "", fmt.Errorf("不能复制到自身子目录")
	}
	dst := machine.UniqueLocalPath(filepath.Join(dir, filepath.Base(src)))
	return dst, copyLocalTree(src, dst)
}

// MoveLocalPath 移动本地文件/目录到目标目录，返回实际目标路径
func (a *App) MoveLocalPath(srcPath, dstDir string) (string, error) {
	src, err := cleanLocalPath(srcPath)
	if err != nil {
		return "", err
	}
	dir, err := cleanLocalPath(dstDir)
	if err != nil {
		return "", err
	}
	if isProtectedLocalPath(src) {
		return "", fmt.Errorf("不允许移动该目录")
	}
	if filepath.Dir(src) == dir {
		return src, nil
	}
	if strings.HasPrefix(dir+string(filepath.Separator), src+string(filepath.Separator)) {
		return "", fmt.Errorf("不能移动到自身子目录")
	}
	dst := filepath.Join(dir, filepath.Base(src))
	if _, err := os.Lstat(dst); err == nil {
		return "", fmt.Errorf("目标已存在: %s", filepath.Base(dst))
	}
	if err := os.Rename(src, dst); err == nil {
		return dst, nil
	}
	// 跨卷移动：复制后删除
	if err := copyLocalTree(src, dst); err != nil {
		return "", err
	}
	return dst, os.RemoveAll(src)
}

func copyLocalTree(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	}
	if !info.IsDir() {
		return copyLocalFile(src, dst, info)
	}
	if err := os.MkdirAll(dst, info.Mode().Perm()|0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := copyLocalTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func copyLocalFile(src, dst string, info os.FileInfo) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// OpenLocalPath 用系统默认程序打开本地文件或目录
func (a *App) OpenLocalPath(p string) error {
	p, err := cleanLocalPath(p)
	if err != nil {
		return err
	}
	return openWithSystemDefault(p)
}

// OpenLocalPathWithApp 用指定应用打开本地文件
func (a *App) OpenLocalPathWithApp(p, appPath string) error {
	p, err := cleanLocalPath(p)
	if err != nil {
		return err
	}
	return openWithApplication(p, appPath)
}

// RevealLocalPath 在访达 / 资源管理器中显示
func (a *App) RevealLocalPath(p string) error {
	p, err := cleanLocalPath(p)
	if err != nil {
		return err
	}
	switch goruntime.GOOS {
	case "darwin":
		return exec.Command("open", "-R", p).Start()
	case "windows":
		return exec.Command("explorer", "/select,", p).Start()
	default:
		return exec.Command("xdg-open", filepath.Dir(p)).Start()
	}
}

// ReadLocalTextFile 读取本地小文件（内置编辑）
func (a *App) ReadLocalTextFile(p string) (string, error) {
	p, err := cleanLocalPath(p)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("不能编辑目录")
	}
	if info.Size() > shellRemoteEditMaxSize {
		return "", fmt.Errorf("文件超过 %dMB，请用系统应用打开", shellRemoteEditMaxSize/(1024*1024))
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// SaveLocalTextFile 保存本地小文件（保留原权限）
func (a *App) SaveLocalTextFile(p, content string) error {
	p, err := cleanLocalPath(p)
	if err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	if info, err := os.Stat(p); err == nil {
		perm = info.Mode().Perm()
	}
	return os.WriteFile(p, []byte(content), perm)
}
