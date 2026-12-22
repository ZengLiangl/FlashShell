package machine

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"FlashDock/define"
)

// RemoteFileClient 纯文件会话（SFTP / FTP），不依赖终端与远端 Shell 命令
type RemoteFileClient interface {
	Protocol() string
	// InitialDir 登录后的起始目录
	InitialDir() string
	ListDir(dir string, showHidden bool) ([]define.SftpEntry, error)
	Stat(p string) (*define.SftpEntry, error)
	Mkdir(p string) error
	MkdirAll(p string) error
	Rename(oldPath, newPath string) error
	Chmod(p string, mode uint32) error
	// Remove 删除文件或递归删除目录
	Remove(p string) error
	ReadFile(p string, maxSize int64) ([]byte, error)
	WriteFile(p string, data []byte) error
	// DownloadFile 下载单文件（.part 暂存，支持续传）
	DownloadFile(ctx context.Context, remotePath, localPath string, onProgress TransferProgressFunc) error
	// UploadFile 上传单文件；overwrite=false 时允许续传半成品
	UploadFile(ctx context.Context, localPath, remotePath string, overwrite bool, onProgress TransferProgressFunc) error
	SetModTime(p string, t time.Time) error
	SupportsChmod() bool
	IsAlive() bool
	Close() error
}

func isNotExistErr(err error) bool {
	if err == nil {
		return false
	}
	if os.IsNotExist(err) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "no such file") || strings.Contains(s, "not found") ||
		strings.Contains(s, "not exist") || strings.HasPrefix(s, "550")
}

// FileRemoteExists 远端路径是否存在
func FileRemoteExists(c RemoteFileClient, p string) (bool, *define.SftpEntry, error) {
	e, err := c.Stat(p)
	if err != nil {
		if isNotExistErr(err) {
			return false, nil, nil
		}
		return false, nil, err
	}
	return true, e, nil
}

// FileRemoteCopy 同会话复制文件或目录（经本地临时目录中转，兼容不支持服务端复制的协议）
func FileRemoteCopy(ctx context.Context, c RemoteFileClient, src, dst string) error {
	src = strings.TrimSpace(src)
	dst = strings.TrimSpace(dst)
	if src == "" || dst == "" {
		return fmt.Errorf("路径为空")
	}
	if src == dst {
		return fmt.Errorf("源与目标相同")
	}
	if strings.HasPrefix(dst+"/", strings.TrimSuffix(src, "/")+"/") {
		return fmt.Errorf("不能复制到自身子目录")
	}
	info, err := c.Stat(src)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "flashshell-copy-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	local := filepath.Join(tmp, path.Base(src))
	if info.IsDir {
		if err := FileDownloadDir(ctx, c, src, local, nil); err != nil {
			return err
		}
		return FileUploadDir(ctx, c, local, dst, true, nil)
	}
	if err := c.DownloadFile(ctx, src, local, nil); err != nil {
		return err
	}
	return c.UploadFile(ctx, local, dst, true, nil)
}

// FileRemoteMove 同会话移动：优先 Rename，失败则复制后删除
func FileRemoteMove(ctx context.Context, c RemoteFileClient, src, dst string) error {
	if err := c.Rename(src, dst); err == nil {
		return nil
	}
	if err := FileRemoteCopy(ctx, c, src, dst); err != nil {
		return err
	}
	return c.Remove(src)
}

// FileAllocateUniqueRemotePath 同目录分配不冲突路径（name、name (1)…）
func FileAllocateUniqueRemotePath(c RemoteFileClient, remotePath string) (string, error) {
	remotePath = path.Clean(strings.TrimSpace(remotePath))
	if remotePath == "" || remotePath == "." {
		return "", fmt.Errorf("远端路径无效")
	}
	if ok, _, err := FileRemoteExists(c, remotePath); err != nil {
		return "", err
	} else if !ok {
		return remotePath, nil
	}
	dir := path.Dir(remotePath)
	base := path.Base(remotePath)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 10000; i++ {
		candidate := path.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if ok, _, _ := FileRemoteExists(c, candidate); !ok {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("无法为 %s 分配唯一文件名", base)
}

// aggregateProgress 将逐文件进度汇总为整体进度
type aggregateProgress struct {
	total      int64
	done       int64
	onProgress TransferProgressFunc
	lastReport time.Time
}

func (a *aggregateProgress) fileFunc() TransferProgressFunc {
	base := a.done
	return func(transferred, _ int64, speed float64) {
		if a.onProgress == nil {
			return
		}
		now := time.Now()
		if now.Sub(a.lastReport) < 300*time.Millisecond {
			return
		}
		a.lastReport = now
		a.onProgress(base+transferred, a.total, speed)
	}
}

func (a *aggregateProgress) finishFile(size int64) {
	a.done += size
	if a.onProgress != nil {
		a.onProgress(a.done, a.total, 0)
	}
}

// FileUploadDir 递归上传本地目录到远端目录（远端目录不存在则创建）
func FileUploadDir(ctx context.Context, c RemoteFileClient, localDir, remoteDir string, overwrite bool, onProgress TransferProgressFunc) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	total, _ := estimateLocalDirSize(localDir)
	agg := &aggregateProgress{total: total, onProgress: onProgress}
	if err := c.MkdirAll(remoteDir); err != nil {
		return fmt.Errorf("创建远端目录失败: %w", err)
	}
	var walk func(l, r string) error
	walk = func(l, r string) error {
		entries, err := os.ReadDir(l)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := ctxErr(ctx); err != nil {
				return err
			}
			lp := filepath.Join(l, e.Name())
			rp := path.Join(r, e.Name())
			info, err := e.Info()
			if err != nil {
				return err
			}
			if info.IsDir() {
				if err := c.MkdirAll(rp); err != nil {
					return fmt.Errorf("创建远端目录失败: %w", err)
				}
				if err := walk(lp, rp); err != nil {
					return err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				continue
			}
			if !overwrite {
				if ok, re, _ := FileRemoteExists(c, rp); ok && re != nil && !re.IsDir &&
					SameSizeAndMtime(info.Size(), info.ModTime(), re.Size, time.Unix(re.ModTime, 0)) {
					agg.finishFile(info.Size())
					continue
				}
			}
			if err := c.UploadFile(ctx, lp, rp, true, agg.fileFunc()); err != nil {
				return fmt.Errorf("上传 %s 失败: %w", lp, err)
			}
			_ = c.SetModTime(rp, info.ModTime())
			agg.finishFile(info.Size())
		}
		return nil
	}
	return walk(localDir, remoteDir)
}

func fileRemoteDirSize(c RemoteFileClient, dir string) int64 {
	var total int64
	entries, err := c.ListDir(dir, true)
	if err != nil {
		return 0
	}
	for _, e := range entries {
		if e.IsDir {
			total += fileRemoteDirSize(c, e.Path)
			continue
		}
		total += e.Size
	}
	return total
}

// FileDownloadDir 递归下载远端目录到本地目录
func FileDownloadDir(ctx context.Context, c RemoteFileClient, remoteDir, localDir string, onProgress TransferProgressFunc) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	agg := &aggregateProgress{total: fileRemoteDirSize(c, remoteDir), onProgress: onProgress}
	var walk func(r, l string) error
	walk = func(r, l string) error {
		if err := os.MkdirAll(l, 0o755); err != nil {
			return err
		}
		entries, err := c.ListDir(r, true)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := ctxErr(ctx); err != nil {
				return err
			}
			lp := filepath.Join(l, e.Name)
			if e.IsDir {
				if err := walk(e.Path, lp); err != nil {
					return err
				}
				continue
			}
			if st, err := os.Stat(lp); err == nil && st.Size() == e.Size &&
				SameSizeAndMtime(st.Size(), st.ModTime(), e.Size, time.Unix(e.ModTime, 0)) {
				agg.finishFile(e.Size)
				continue
			}
			if err := c.DownloadFile(ctx, e.Path, lp, agg.fileFunc()); err != nil {
				return fmt.Errorf("下载 %s 失败: %w", e.Path, err)
			}
			if e.ModTime > 0 {
				mt := time.Unix(e.ModTime, 0)
				_ = os.Chtimes(lp, mt, mt)
			}
			agg.finishFile(e.Size)
		}
		return nil
	}
	return walk(remoteDir, localDir)
}

// sortFileEntries 目录在前，名称自然序
func sortFileEntries(entries []define.SftpEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
}

// FileCheckUploadConflict 检测上传目标是否已存在；大小与修改时间一致视为未变更
func FileCheckUploadConflict(c RemoteFileClient, localPath, remotePath string) (*define.FileTransferConflict, error) {
	li, err := os.Stat(localPath)
	if err != nil {
		return nil, err
	}
	ok, re, err := FileRemoteExists(c, remotePath)
	if err != nil || !ok || re == nil {
		return nil, err
	}
	if !li.IsDir() && !re.IsDir && SameSizeAndMtime(li.Size(), li.ModTime(), re.Size, time.Unix(re.ModTime, 0)) {
		return nil, nil
	}
	return &define.FileTransferConflict{
		Name:        li.Name(),
		TargetPath:  remotePath,
		LocalSize:   li.Size(),
		LocalMtime:  li.ModTime().Unix(),
		LocalIsDir:  li.IsDir(),
		RemoteSize:  re.Size,
		RemoteMtime: re.ModTime,
		IsDir:       re.IsDir,
	}, nil
}

// FileCheckDownloadConflict 检测下载目标本地是否已存在
func FileCheckDownloadConflict(c RemoteFileClient, remotePath, localPath string) (*define.FileTransferConflict, error) {
	li, err := os.Stat(localPath)
	if err != nil {
		return nil, nil
	}
	re, err := c.Stat(remotePath)
	if err != nil {
		return nil, err
	}
	if !li.IsDir() && !re.IsDir && SameSizeAndMtime(li.Size(), li.ModTime(), re.Size, time.Unix(re.ModTime, 0)) {
		return nil, nil
	}
	return &define.FileTransferConflict{
		Name:        path.Base(remotePath),
		TargetPath:  localPath,
		LocalSize:   li.Size(),
		LocalMtime:  li.ModTime().Unix(),
		LocalIsDir:  li.IsDir(),
		RemoteSize:  re.Size,
		RemoteMtime: re.ModTime,
		IsDir:       re.IsDir,
	}, nil
}
