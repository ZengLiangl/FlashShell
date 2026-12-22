package machine

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"FlashDock/define"
	"FlashDock/utils"

	"github.com/jlaffaye/ftp"
)

// FTPDialOptions FTP / FTPS 连接参数
type FTPDialOptions struct {
	Host        string
	Port        int
	User        string
	Password    string
	TLSMode     string
	SkipVerify  bool
	DisableEPSV bool
	Encoding    string
	// ProxyMachine 仅用于解析代理覆盖（ProxyOverride）；为空走全局代理
	ProxyMachine *define.Machine
}

// ftpSentinelIP 控制连接对外暴露的占位 IP：数据连接拨号时替换回原始主机名，保证经代理时 EPSV/PASV 仍可用
var ftpSentinelIP = net.IPv4(192, 0, 2, 1)

const ftpKeepAliveInterval = 30 * time.Second

// ftpFileClient FTP / FTPS 文件会话；jlaffaye/ftp 的 ServerConn 非并发安全，浏览通道串行访问，传输另开连接
type ftpFileClient struct {
	mu      sync.Mutex
	opts    FTPDialOptions
	conn    *ftp.ServerConn
	initial string
	closed  bool
	stop    chan struct{}
	tlsConf *tls.Config
}

// DialFTPFileClient 建立 FTP / FTPS 会话
func DialFTPFileClient(opts FTPDialOptions, preferredDir string) (RemoteFileClient, error) {
	opts.Host = strings.TrimSpace(opts.Host)
	if opts.Host == "" {
		return nil, fmt.Errorf("主机地址为空")
	}
	opts.TLSMode = define.NormalizeFTPTLSMode(opts.TLSMode)
	opts.Encoding = define.NormalizeFileEncoding(opts.Encoding)
	if opts.Port <= 0 || opts.Port > 65535 {
		opts.Port = define.DefaultFilePort(define.FileProtocolFTP, opts.TLSMode)
	}
	if strings.TrimSpace(opts.User) == "" {
		opts.User = "anonymous"
		if opts.Password == "" {
			opts.Password = "anonymous@"
		}
	}
	c := &ftpFileClient{opts: opts, stop: make(chan struct{})}
	if opts.TLSMode != define.FTPTLSNone {
		c.tlsConf = &tls.Config{
			ServerName:         opts.Host,
			InsecureSkipVerify: opts.SkipVerify,
			ClientSessionCache: tls.NewLRUClientSessionCache(16),
			MinVersion:         tls.VersionTLS12,
		}
	}
	conn, err := c.dial()
	if err != nil {
		return nil, err
	}
	c.conn = conn
	c.initial = c.resolveInitialDir(preferredDir)
	go c.keepAlive()
	return c, nil
}

func (c *ftpFileClient) dialFunc() func(network, address string) (net.Conn, error) {
	dialCtx := machineDialContext(c.opts.ProxyMachine)
	origHost := c.opts.Host
	calls := 0
	var mu sync.Mutex
	return func(network, address string) (net.Conn, error) {
		mu.Lock()
		first := calls == 0
		calls++
		mu.Unlock()
		target := address
		if !first {
			if h, p, err := net.SplitHostPort(address); err == nil && net.ParseIP(h).Equal(ftpSentinelIP) {
				target = net.JoinHostPort(origHost, p)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		raw, err := dialCtx(ctx, network, target)
		if err != nil {
			return nil, err
		}
		var conn net.Conn = raw
		// 自定义 dialFunc 时库不再包 TLS：隐式模式全部包；显式模式控制连接由库在 AUTH TLS 后升级，只包数据连接
		if c.tlsConf != nil && (c.opts.TLSMode == define.FTPTLSImplicit || !first) {
			conn = tls.Client(raw, c.tlsConf)
		}
		if first {
			conn = &ftpAddrConn{Conn: conn}
		}
		return conn, nil
	}
}

// ftpAddrConn 控制连接包装：RemoteAddr 固定为占位 TCPAddr（代理连接的 RemoteAddr 不是目标地址）
type ftpAddrConn struct {
	net.Conn
}

func (a *ftpAddrConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: ftpSentinelIP, Port: 21}
}

func (c *ftpFileClient) dial() (*ftp.ServerConn, error) {
	addr := net.JoinHostPort(c.opts.Host, strconv.Itoa(c.opts.Port))
	options := []ftp.DialOption{
		ftp.DialWithTimeout(30 * time.Second),
		ftp.DialWithDialFunc(c.dialFunc()),
		ftp.DialWithDisabledEPSV(c.opts.DisableEPSV),
		ftp.DialWithDisabledUTF8(c.opts.Encoding == "gb18030"),
		ftp.DialWithLocation(time.Local),
	}
	switch c.opts.TLSMode {
	case define.FTPTLSExplicit:
		options = append(options, ftp.DialWithExplicitTLS(c.tlsConf))
	case define.FTPTLSImplicit:
		options = append(options, ftp.DialWithTLS(c.tlsConf))
	}
	conn, err := ftp.Dial(addr, options...)
	if err != nil {
		return nil, fmt.Errorf("连接 FTP 服务器失败: %w", err)
	}
	if err := conn.Login(c.opts.User, c.opts.Password); err != nil {
		_ = conn.Quit()
		return nil, fmt.Errorf("FTP 登录失败: %w", err)
	}
	return conn, nil
}

func (c *ftpFileClient) resolveInitialDir(preferred string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	preferred = strings.TrimSpace(preferred)
	if preferred != "" {
		if err := c.conn.ChangeDir(c.enc(preferred)); err == nil {
			if wd, err := c.conn.CurrentDir(); err == nil && wd != "" {
				return c.dec(wd)
			}
			return preferred
		}
	}
	if wd, err := c.conn.CurrentDir(); err == nil && strings.TrimSpace(wd) != "" {
		return c.dec(wd)
	}
	return "/"
}

func (c *ftpFileClient) keepAlive() {
	t := time.NewTicker(ftpKeepAliveInterval)
	defer t.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-t.C:
			c.mu.Lock()
			if c.conn != nil && !c.closed {
				if err := c.conn.NoOp(); err != nil {
					_ = c.conn.Quit()
					c.conn = nil
				}
			}
			c.mu.Unlock()
		}
	}
}

func (c *ftpFileClient) enc(p string) string {
	if c.opts.Encoding == "gb18030" {
		return encodeNameAsGB18030(p)
	}
	return p
}

func (c *ftpFileClient) dec(name string) string {
	if c.opts.Encoding == "gb18030" || (c.opts.Encoding == "auto" && !utf8.ValidString(name)) {
		return decodeBytesAsGB18030([]byte(name))
	}
	return name
}

// isFTPConnErr 连接层错误（需重连），区别于 5xx 等业务应答
func isFTPConnErr(err error) bool {
	if err == nil {
		return false
	}
	var tpErr *textproto.Error
	if errors.As(err, &tpErr) {
		return tpErr.Code == ftp.StatusNotAvailable
	}
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "broken pipe") || strings.Contains(s, "connection reset") ||
		strings.Contains(s, "use of closed")
}

// withConn 串行使用浏览连接；连接断开时自动重连并重试一次
func (c *ftpFileClient) withConn(fn func(*ftp.ServerConn) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return fmt.Errorf("FTP 连接已关闭，请重新连接")
	}
	for attempt := 0; attempt < 2; attempt++ {
		if c.conn == nil {
			conn, err := c.dial()
			if err != nil {
				return err
			}
			c.conn = conn
		}
		err := fn(c.conn)
		if err == nil || !isFTPConnErr(err) || attempt == 1 {
			return err
		}
		_ = c.conn.Quit()
		c.conn = nil
	}
	return nil
}

// withTransfer 传输独立连接，避免阻塞浏览；服务器限制连接数时回退浏览连接
func (c *ftpFileClient) withTransfer(fn func(*ftp.ServerConn) error) error {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return fmt.Errorf("FTP 连接已关闭，请重新连接")
	}
	conn, err := c.dial()
	if err != nil {
		return c.withConn(fn)
	}
	defer conn.Quit()
	return fn(conn)
}

func (c *ftpFileClient) Protocol() string    { return define.FileProtocolFTP }
func (c *ftpFileClient) InitialDir() string  { return c.initial }
func (c *ftpFileClient) SupportsChmod() bool { return false }

func (c *ftpFileClient) IsAlive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed
}

func (c *ftpFileClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	close(c.stop)
	if c.conn == nil {
		return nil
	}
	err := c.conn.Quit()
	c.conn = nil
	return err
}

func (c *ftpFileClient) toEntry(dir string, e *ftp.Entry) define.SftpEntry {
	name := c.dec(e.Name)
	entry := define.SftpEntry{
		Name:       name,
		Path:       path.Join(dir, name),
		Size:       int64(e.Size),
		ModTime:    e.Time.Unix(),
		LinkTarget: c.dec(e.Target),
	}
	switch e.Type {
	case ftp.EntryTypeFolder:
		entry.IsDir = true
		entry.Size = 0
		entry.Type = fileTypeLabel(os.ModeDir)
	case ftp.EntryTypeLink:
		entry.Type = fileTypeLabel(os.ModeSymlink)
	default:
		entry.Type = fileTypeLabel(0)
	}
	if e.Time.IsZero() {
		entry.ModTime = 0
	}
	return entry
}

func (c *ftpFileClient) ListDir(dir string, showHidden bool) ([]define.SftpEntry, error) {
	if strings.TrimSpace(dir) == "" {
		dir = c.initial
	}
	var out []define.SftpEntry
	err := c.withConn(func(conn *ftp.ServerConn) error {
		list, err := conn.List(c.enc(dir))
		if err != nil {
			return err
		}
		out = make([]define.SftpEntry, 0, len(list))
		for _, e := range list {
			if e == nil || e.Name == "." || e.Name == ".." || e.Name == "" {
				continue
			}
			entry := c.toEntry(dir, e)
			if !showHidden && strings.HasPrefix(entry.Name, ".") {
				continue
			}
			// 符号链接：能 CWD 进入即视为目录
			if e.Type == ftp.EntryTypeLink && conn.ChangeDir(c.enc(entry.Path)) == nil {
				entry.IsDir = true
			}
			out = append(out, entry)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sortFileEntries(out)
	return out, nil
}

func (c *ftpFileClient) Stat(p string) (*define.SftpEntry, error) {
	p = path.Clean(p)
	if p == "/" || p == "." {
		return &define.SftpEntry{Name: "/", Path: "/", IsDir: true, Type: fileTypeLabel(os.ModeDir)}, nil
	}
	var result *define.SftpEntry
	err := c.withConn(func(conn *ftp.ServerConn) error {
		if e, err := conn.GetEntry(c.enc(p)); err == nil && e != nil {
			entry := c.toEntry(path.Dir(p), e)
			entry.Name = path.Base(p)
			entry.Path = p
			result = &entry
			return nil
		} else if err != nil && isFTPConnErr(err) {
			return err
		}
		parent := path.Dir(p)
		base := path.Base(p)
		list, err := conn.List(c.enc(parent))
		if err != nil {
			return err
		}
		for _, e := range list {
			if e == nil || c.dec(e.Name) != base {
				continue
			}
			entry := c.toEntry(parent, e)
			if e.Type == ftp.EntryTypeLink && conn.ChangeDir(c.enc(p)) == nil {
				entry.IsDir = true
			}
			result = &entry
			return nil
		}
		return os.ErrNotExist
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (c *ftpFileClient) Mkdir(p string) error {
	return c.withConn(func(conn *ftp.ServerConn) error {
		return conn.MakeDir(c.enc(p))
	})
}

func (c *ftpFileClient) MkdirAll(p string) error {
	p = path.Clean(strings.TrimSpace(p))
	if p == "" || p == "." || p == "/" {
		return nil
	}
	if e, err := c.Stat(p); err == nil {
		if !e.IsDir {
			return fmt.Errorf("%s 已存在且不是目录", p)
		}
		return nil
	}
	if err := c.MkdirAll(path.Dir(p)); err != nil {
		return err
	}
	if err := c.Mkdir(p); err != nil {
		if e, serr := c.Stat(p); serr == nil && e.IsDir {
			return nil
		}
		return err
	}
	return nil
}

func (c *ftpFileClient) Rename(oldPath, newPath string) error {
	return c.withConn(func(conn *ftp.ServerConn) error {
		return conn.Rename(c.enc(oldPath), c.enc(newPath))
	})
}

func (c *ftpFileClient) Chmod(string, uint32) error {
	return fmt.Errorf("FTP 协议不支持修改权限")
}

func (c *ftpFileClient) SetModTime(p string, t time.Time) error {
	return c.withConn(func(conn *ftp.ServerConn) error {
		if !conn.IsSetTimeSupported() {
			return nil
		}
		return conn.SetTime(c.enc(p), t)
	})
}

func (c *ftpFileClient) Remove(p string) error {
	e, err := c.Stat(p)
	if err != nil {
		return err
	}
	return c.withConn(func(conn *ftp.ServerConn) error {
		if !e.IsDir || e.LinkTarget != "" {
			return conn.Delete(c.enc(p))
		}
		return c.removeDirRecursive(conn, p)
	})
}

func (c *ftpFileClient) removeDirRecursive(conn *ftp.ServerConn, dir string) error {
	list, err := conn.List(c.enc(dir))
	if err != nil {
		return err
	}
	for _, e := range list {
		if e == nil || e.Name == "." || e.Name == ".." || e.Name == "" {
			continue
		}
		child := path.Join(dir, c.dec(e.Name))
		if e.Type == ftp.EntryTypeFolder {
			if err := c.removeDirRecursive(conn, child); err != nil {
				return err
			}
			continue
		}
		if err := conn.Delete(c.enc(child)); err != nil {
			return err
		}
	}
	return conn.RemoveDir(c.enc(dir))
}

func (c *ftpFileClient) ReadFile(p string, maxSize int64) ([]byte, error) {
	var raw []byte
	err := c.withConn(func(conn *ftp.ServerConn) error {
		resp, err := conn.Retr(c.enc(p))
		if err != nil {
			return err
		}
		data, rerr := io.ReadAll(io.LimitReader(resp, maxSize+1))
		cerr := resp.Close()
		if rerr != nil {
			return rerr
		}
		if int64(len(data)) > maxSize {
			return fmt.Errorf("文件过大")
		}
		raw = data
		return cerr
	})
	return raw, err
}

func (c *ftpFileClient) WriteFile(p string, data []byte) error {
	raw := c.enc(p)
	part := utils.RemoteUploadPartPath(raw)
	return c.withConn(func(conn *ftp.ServerConn) error {
		if err := conn.Stor(part, bytes.NewReader(data)); err == nil {
			if err := conn.Rename(part, raw); err == nil {
				return nil
			}
			_ = conn.Delete(raw)
			if err := conn.Rename(part, raw); err != nil {
				_ = conn.Delete(part)
				return fmt.Errorf("原子替换失败: %w", err)
			}
			return nil
		} else if isFTPConnErr(err) {
			return err
		}
		// 不允许创建隐藏暂存文件时直接覆盖写
		return conn.Stor(raw, bytes.NewReader(data))
	})
}

func (c *ftpFileClient) DownloadFile(ctx context.Context, remotePath, localPath string, onProgress TransferProgressFunc) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	raw := c.enc(remotePath)
	return c.withTransfer(func(conn *ftp.ServerConn) error {
		total, err := conn.FileSize(raw)
		if err != nil {
			if e, gerr := conn.GetEntry(raw); gerr == nil && e != nil {
				total = int64(e.Size)
			}
		}
		var mtime time.Time
		if conn.IsGetTimeSupported() {
			mtime, _ = conn.GetTime(raw)
		}
		if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
			return err
		}
		partPath := downloadPartPath(localPath)
		var offset int64
		if st, err := os.Stat(partPath); err == nil && st.Size() > 0 && total > 0 && st.Size() < total {
			offset = st.Size()
		} else {
			_ = os.Remove(partPath)
		}
		resp, err := conn.RetrFrom(raw, uint64(offset))
		if err != nil && offset > 0 {
			offset = 0
			_ = os.Remove(partPath)
			resp, err = conn.RetrFrom(raw, 0)
		}
		if err != nil {
			return fmt.Errorf("打开远端文件失败: %w", err)
		}
		var dst *os.File
		if offset > 0 {
			dst, err = os.OpenFile(partPath, os.O_WRONLY, 0o644)
			if err == nil {
				_, err = dst.Seek(offset, io.SeekStart)
			}
		} else {
			dst, err = os.Create(partPath)
		}
		if err != nil {
			_ = resp.Close()
			if dst != nil {
				_ = dst.Close()
			}
			return fmt.Errorf("创建本地临时文件失败: %w", err)
		}
		writer := &countingWriter{ctx: ctx, w: dst, total: total, transferred: offset, onProgress: onProgress}
		_, copyErr := io.Copy(writer, resp)
		closeErr := resp.Close()
		if copyErr != nil {
			_ = dst.Close()
			return fmt.Errorf("下载失败: %w", copyErr)
		}
		if err := dst.Close(); err != nil {
			return fmt.Errorf("刷写本地文件失败: %w", err)
		}
		if closeErr != nil {
			return fmt.Errorf("下载失败: %w", closeErr)
		}
		_ = os.Remove(localPath)
		if err := os.Rename(partPath, localPath); err != nil {
			return fmt.Errorf("完成下载改名失败: %w", err)
		}
		if !mtime.IsZero() {
			_ = os.Chtimes(localPath, mtime, mtime)
		}
		if onProgress != nil {
			onProgress(writer.transferred, writer.transferred, writer.speedBPS)
		}
		return nil
	})
}

func (c *ftpFileClient) UploadFile(ctx context.Context, localPath, remotePath string, overwrite bool, onProgress TransferProgressFunc) error {
	if err := ctxErr(ctx); err != nil {
		return err
	}
	raw := c.enc(remotePath)
	part := utils.RemoteUploadPartPath(raw)
	return c.withTransfer(func(conn *ftp.ServerConn) error {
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
		var offset int64
		if overwrite {
			_ = conn.Delete(part)
		} else if size, err := conn.FileSize(part); err == nil && size > 0 && size < total {
			offset = size
		}
		upload := func(target string, from int64) error {
			if _, err := src.Seek(from, io.SeekStart); err != nil {
				return err
			}
			reader := &countingReader{ctx: ctx, r: src, total: total, transferred: from, onProgress: onProgress}
			return conn.StorFrom(target, reader, uint64(from))
		}
		staging := part
		err = upload(part, offset)
		if err != nil && offset > 0 && !isFTPConnErr(err) && ctxErr(ctx) == nil {
			// 服务器不支持 REST STOR 续传时从头传
			_ = conn.Delete(part)
			err = upload(part, 0)
		}
		if err != nil && !isFTPConnErr(err) && ctxErr(ctx) == nil {
			// 不允许创建隐藏暂存文件时直接写目标
			staging = raw
			err = upload(raw, 0)
		}
		if err != nil {
			if cerr := ctxErr(ctx); cerr != nil {
				return cerr
			}
			return fmt.Errorf("上传失败: %w", err)
		}
		if staging != raw {
			if err := conn.Rename(staging, raw); err != nil {
				_ = conn.Delete(raw)
				if err := conn.Rename(staging, raw); err != nil {
					return fmt.Errorf("原子替换失败: %w", err)
				}
			}
		}
		if conn.IsSetTimeSupported() {
			_ = conn.SetTime(raw, info.ModTime())
		}
		if onProgress != nil {
			onProgress(total, total, 0)
		}
		return nil
	})
}
