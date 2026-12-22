package machine

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"FlashDock/define"
	"FlashDock/utils"

	"github.com/pkg/sftp"
)

// sftpFileClient 纯 SFTP 文件会话：只走 SFTP 子系统，不执行任何 SSH Exec（兼容 internal-sftp / chroot 账号）
type sftpFileClient struct {
	mu       sync.Mutex
	rm       *define.RemoteMachine
	client   *sftp.Client
	pool     *sftpTransferPool
	encoding string
	initial  string
}

// DialSFTPFileClient 建立纯 SFTP 会话（复用 SSH 认证、代理与跳板链）
func DialSFTPFileClient(m *define.Machine, preferredDir string) (RemoteFileClient, error) {
	if m == nil {
		return nil, fmt.Errorf("连接参数无效")
	}
	rm := define.NewRemoteMachine()
	if err := ConnectRemote(rm, m, false); err != nil {
		return nil, err
	}
	sc, err := OpenSFTPClient(rm.SSHClient, false, "")
	if err != nil {
		_ = rm.Close()
		return nil, fmt.Errorf("SFTP 子系统不可用: %w", err)
	}
	rm.SetSFTPClient(sc)
	c := &sftpFileClient{
		rm:       rm,
		client:   sc,
		pool:     newSFTPTransferPool(rm.SSHClient, false, ""),
		encoding: define.NormalizeFileEncoding(m.SftpEncoding),
	}
	c.initial = c.resolveInitialDir(preferredDir)
	return c, nil
}

func (c *sftpFileClient) resolveInitialDir(preferred string) string {
	preferred = strings.TrimSpace(preferred)
	if preferred != "" {
		if info, err := c.client.Stat(c.enc(preferred)); err == nil && info.IsDir() {
			if real, err := c.client.RealPath(c.enc(preferred)); err == nil && real != "" {
				return c.dec(real)
			}
			return preferred
		}
	}
	if wd, err := c.client.Getwd(); err == nil && strings.TrimSpace(wd) != "" {
		return c.dec(wd)
	}
	return "/"
}

func (c *sftpFileClient) enc(p string) string {
	if c.encoding == "gb18030" {
		return encodeNameAsGB18030(p)
	}
	return p
}

func (c *sftpFileClient) dec(name string) string {
	if c.encoding == "gb18030" {
		return decodeBytesAsGB18030([]byte(name))
	}
	return name
}

func (c *sftpFileClient) sftp() (*sftp.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil || c.rm == nil || !c.rm.IsConnected() {
		return nil, fmt.Errorf("SFTP 连接已断开，请重新连接")
	}
	return c.client, nil
}

// withTransfer 租用传输专用通道；服务器限制会话数时回退浏览通道
func (c *sftpFileClient) withTransfer(fn func(*sftp.Client) error) error {
	main, err := c.sftp()
	if err != nil {
		return err
	}
	c.mu.Lock()
	pool := c.pool
	c.mu.Unlock()
	if pool == nil {
		return fn(main)
	}
	tc, err := pool.Acquire()
	if err != nil {
		return fn(main)
	}
	err = fn(tc)
	pool.Release(tc)
	return err
}

func (c *sftpFileClient) Protocol() string   { return define.FileProtocolSFTP }
func (c *sftpFileClient) InitialDir() string { return c.initial }
func (c *sftpFileClient) SupportsChmod() bool {
	return true
}

func (c *sftpFileClient) IsAlive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rm != nil && c.rm.IsConnected()
}

func (c *sftpFileClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pool != nil {
		c.pool.Close()
		c.pool = nil
	}
	c.client = nil
	if c.rm == nil {
		return nil
	}
	err := c.rm.Close()
	c.rm = nil
	return err
}

func (c *sftpFileClient) toEntry(dir string, info os.FileInfo, sc *sftp.Client) define.SftpEntry {
	name := c.dec(info.Name())
	full := path.Join(dir, name)
	mode := info.Mode()
	entry := define.SftpEntry{
		Name:    name,
		Path:    full,
		IsDir:   info.IsDir(),
		Size:    info.Size(),
		Mode:    mode.String(),
		ModTime: info.ModTime().Unix(),
		Type:    fileTypeLabel(mode),
	}
	if st, ok := info.Sys().(*sftp.FileStat); ok && st != nil {
		entry.Owner = strconv.FormatUint(uint64(st.UID), 10)
		entry.Group = strconv.FormatUint(uint64(st.GID), 10)
	}
	if mode&os.ModeSymlink != 0 && sc != nil {
		if target, err := sc.ReadLink(c.enc(full)); err == nil {
			entry.LinkTarget = c.dec(target)
		}
		if ti, err := sc.Stat(c.enc(full)); err == nil {
			entry.IsDir = ti.IsDir()
			if !ti.IsDir() {
				entry.Size = ti.Size()
			}
		}
	}
	return entry
}

func (c *sftpFileClient) ListDir(dir string, showHidden bool) ([]define.SftpEntry, error) {
	sc, err := c.sftp()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(dir) == "" {
		dir = c.initial
	}
	infos, err := sc.ReadDir(c.enc(dir))
	if err != nil {
		return nil, err
	}
	out := make([]define.SftpEntry, 0, len(infos))
	for _, info := range infos {
		e := c.toEntry(dir, info, sc)
		if !showHidden && strings.HasPrefix(e.Name, ".") {
			continue
		}
		out = append(out, e)
	}
	sortFileEntries(out)
	return out, nil
}

func (c *sftpFileClient) Stat(p string) (*define.SftpEntry, error) {
	sc, err := c.sftp()
	if err != nil {
		return nil, err
	}
	info, err := sc.Lstat(c.enc(p))
	if err != nil {
		return nil, err
	}
	e := c.toEntry(path.Dir(p), info, sc)
	e.Name = path.Base(p)
	e.Path = p
	return &e, nil
}

func (c *sftpFileClient) Mkdir(p string) error {
	sc, err := c.sftp()
	if err != nil {
		return err
	}
	return sc.Mkdir(c.enc(p))
}

func (c *sftpFileClient) MkdirAll(p string) error {
	sc, err := c.sftp()
	if err != nil {
		return err
	}
	if p == "" || p == "." || p == "/" {
		return nil
	}
	return sc.MkdirAll(c.enc(p))
}

func (c *sftpFileClient) Rename(oldPath, newPath string) error {
	sc, err := c.sftp()
	if err != nil {
		return err
	}
	return sc.Rename(c.enc(oldPath), c.enc(newPath))
}

func (c *sftpFileClient) Chmod(p string, mode uint32) error {
	sc, err := c.sftp()
	if err != nil {
		return err
	}
	return sc.Chmod(c.enc(p), os.FileMode(mode))
}

func (c *sftpFileClient) SetModTime(p string, t time.Time) error {
	sc, err := c.sftp()
	if err != nil {
		return err
	}
	return sc.Chtimes(c.enc(p), t, t)
}

func (c *sftpFileClient) Remove(p string) error {
	sc, err := c.sftp()
	if err != nil {
		return err
	}
	raw := c.enc(p)
	info, err := sc.Lstat(raw)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return removeDirRecursive(sc, raw)
	}
	return sc.Remove(raw)
}

func (c *sftpFileClient) ReadFile(p string, maxSize int64) ([]byte, error) {
	sc, err := c.sftp()
	if err != nil {
		return nil, err
	}
	f, err := sc.Open(c.enc(p))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxSize {
		return nil, fmt.Errorf("文件过大")
	}
	return raw, nil
}

func (c *sftpFileClient) WriteFile(p string, data []byte) error {
	sc, err := c.sftp()
	if err != nil {
		return err
	}
	raw := c.enc(p)
	part := utils.RemoteUploadPartPath(raw)
	_ = sc.Remove(part)
	if f, err := sc.Create(part); err == nil {
		if _, werr := f.Write(data); werr != nil {
			_ = f.Close()
			_ = sc.Remove(part)
			return werr
		}
		if cerr := f.Close(); cerr != nil {
			_ = sc.Remove(part)
			return cerr
		}
		return utils.CommitRemoteUpload(sc, part, raw)
	}
	// 受限目录不允许创建隐藏暂存文件时直接覆盖写
	f, err := sc.OpenFile(raw, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func (c *sftpFileClient) DownloadFile(ctx context.Context, remotePath, localPath string, onProgress TransferProgressFunc) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	return c.withTransfer(func(sc *sftp.Client) error {
		src, err := sc.Open(c.enc(remotePath))
		if err != nil {
			return fmt.Errorf("打开远端文件失败: %w", err)
		}
		defer src.Close()
		info, err := src.Stat()
		if err != nil {
			return fmt.Errorf("获取远端文件信息失败: %w", err)
		}
		total := info.Size()
		if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
			return err
		}
		partPath := downloadPartPath(localPath)
		var offset int64
		if st, err := os.Stat(partPath); err == nil && st.Size() > 0 && st.Size() < total {
			offset = st.Size()
		} else {
			_ = os.Remove(partPath)
		}
		var dst *os.File
		if offset > 0 {
			if _, err := src.Seek(offset, io.SeekStart); err != nil {
				return fmt.Errorf("远端定位失败: %w", err)
			}
			dst, err = os.OpenFile(partPath, os.O_WRONLY, 0o644)
			if err == nil {
				_, err = dst.Seek(offset, io.SeekStart)
			}
		} else {
			dst, err = os.Create(partPath)
		}
		if err != nil {
			if dst != nil {
				_ = dst.Close()
			}
			return fmt.Errorf("创建本地临时文件失败: %w", err)
		}
		writer := &countingWriter{ctx: ctx, w: dst, total: total, transferred: offset, onProgress: onProgress}
		if _, err := utils.CopySFTPDownload(writer, src); err != nil {
			_ = dst.Close()
			return fmt.Errorf("下载失败: %w", err)
		}
		if err := dst.Close(); err != nil {
			return fmt.Errorf("刷写本地文件失败: %w", err)
		}
		_ = os.Remove(localPath)
		if err := os.Rename(partPath, localPath); err != nil {
			return fmt.Errorf("完成下载改名失败: %w", err)
		}
		mt := info.ModTime()
		_ = os.Chtimes(localPath, mt, mt)
		if onProgress != nil {
			onProgress(total, total, writer.speedBPS)
		}
		return nil
	})
}

func (c *sftpFileClient) UploadFile(ctx context.Context, localPath, remotePath string, overwrite bool, onProgress TransferProgressFunc) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	return c.withTransfer(func(sc *sftp.Client) error {
		src, err := os.Open(localPath)
		if err != nil {
			return fmt.Errorf("打开本地文件失败: %w", err)
		}
		defer src.Close()
		info, err := src.Stat()
		if err != nil {
			return fmt.Errorf("获取本地文件信息失败: %w", err)
		}
		total := info.Size()
		raw := c.enc(remotePath)
		part := utils.RemoteUploadPartPath(raw)

		var offset int64
		if overwrite {
			_ = sc.Remove(part)
		} else if st, err := sc.Stat(part); err == nil && st.Size() > 0 && st.Size() < total {
			offset = st.Size()
		}

		staging := part
		var dst *sftp.File
		if offset > 0 {
			dst, err = sc.OpenFile(part, os.O_WRONLY)
			if err == nil {
				_, err = dst.Seek(offset, io.SeekStart)
			}
			if err == nil {
				_, err = src.Seek(offset, io.SeekStart)
			}
		} else {
			dst, err = sc.Create(part)
			if err != nil {
				// 不允许创建隐藏暂存文件（受限 chroot）时直接写目标
				staging = raw
				dst, err = sc.OpenFile(raw, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
			}
		}
		if err != nil {
			if dst != nil {
				_ = dst.Close()
			}
			return fmt.Errorf("创建远端文件失败: %w", err)
		}
		reader := &countingReader{ctx: ctx, r: src, total: total, transferred: offset, onProgress: onProgress}
		if _, err := utils.CopySFTPUpload(dst, reader); err != nil {
			_ = dst.Close()
			return fmt.Errorf("上传失败: %w", err)
		}
		if err := dst.Close(); err != nil {
			return fmt.Errorf("上传失败: %w", err)
		}
		if staging != raw {
			if err := utils.CommitRemoteUpload(sc, staging, raw); err != nil {
				return err
			}
		}
		mt := info.ModTime()
		_ = sc.Chtimes(raw, mt, mt)
		if onProgress != nil {
			onProgress(total, total, reader.speedBPS)
		}
		return nil
	})
}
