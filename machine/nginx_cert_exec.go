package machine

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"sync"

	"FlashDock/define"

	"golang.org/x/crypto/ssh"
)

// RemoteRunner 执行一段经 stdin 传给远端 POSIX sh 的脚本。
//
// 返回值：
//   - out：合并后的 stdout/stderr，最多 maxOutput 字节；
//   - exitCode：远端 shell 退出码；只有脚本/命令非零退出时非零；
//   - truncated：输出是否因 maxOutput 被截断；
//   - err：连接、会话或超时错误（远端命令非零退出不算 err）。
//
// 实现只在调用期间使用临时 SSH session；调用结束即释放。
type RemoteRunner interface {
	Run(ctx context.Context, script string, maxOutput int) (out []byte, exitCode int, truncated bool, err error)
}

// NginxCertDefaultOutputLimit 单次脚本输出默认上限（4 MiB，设计文档总输出上限）。
const NginxCertDefaultOutputLimit = 4 * 1024 * 1024

type nginxCertLimitedBuffer struct {
	mu        sync.Mutex
	buf       []byte
	limit     int
	truncated bool
}

func (b *nginxCertLimitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		return len(p), nil
	}
	remaining := b.limit - len(b.buf)
	if remaining > 0 {
		if len(p) <= remaining {
			b.buf = append(b.buf, p...)
		} else {
			b.buf = append(b.buf, p[:remaining]...)
		}
	}
	if len(p) > remaining {
		b.truncated = true
	}
	return len(p), nil
}

func (b *nginxCertLimitedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]byte, len(b.buf))
	copy(out, b.buf)
	return out
}

func (b *nginxCertLimitedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

// sshScriptRunner 在已有 SSHClient 上按需创建临时 session 执行脚本。
type sshScriptRunner struct {
	client *SSHClient
}

// NewSSHRemoteRunner 基于已有 SSH 客户端创建命令执行器。
// 不持有连接所有权，Close 由调用方负责（仅当调用方自己创建了 SSHClient 时）。
func NewSSHRemoteRunner(client *SSHClient) RemoteRunner {
	return &sshScriptRunner{client: client}
}

func (r *sshScriptRunner) Run(ctx context.Context, script string, maxOutput int) ([]byte, int, bool, error) {
	if r == nil || r.client == nil || !r.client.IsConnected() {
		return nil, 0, false, fmt.Errorf("SSH 未连接")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if maxOutput <= 0 {
		maxOutput = NginxCertDefaultOutputLimit
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, false, err
	}

	session, err := r.client.remoteMachine.NewSession()
	if err != nil {
		return nil, 0, false, fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer session.Close()

	writer := &nginxCertLimitedBuffer{limit: maxOutput}
	session.Stdout = writer
	session.Stderr = writer
	// 脚本走 stdin，避免把含换行的多行脚本拼成一条远端命令导致转义问题。
	session.Stdin = strings.NewReader("LC_ALL=C\nexport LC_ALL\n" + script)

	if err := session.Start("sh -s"); err != nil {
		return nil, 0, false, fmt.Errorf("启动远端脚本失败: %w", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- session.Wait()
	}()

	var waitErr error
	select {
	case waitErr = <-done:
	case <-ctx.Done():
		_ = session.Close()
		// Wait 在 Close 后应很快返回；缓冲 channel 保证监控协程不会阻塞泄漏。
		select {
		case <-done:
		case <-ctx.Done():
		}
		return writer.Bytes(), 255, writer.Truncated(), ctx.Err()
	}

	out := writer.Bytes()
	if waitErr == nil {
		return out, 0, writer.Truncated(), nil
	}
	var exitErr *ssh.ExitError
	if errors.As(waitErr, &exitErr) {
		return out, exitErr.ExitStatus(), writer.Truncated(), nil
	}
	if errors.Is(waitErr, context.Canceled) || errors.Is(waitErr, context.DeadlineExceeded) {
		return out, 255, writer.Truncated(), waitErr
	}
	return out, 255, writer.Truncated(), fmt.Errorf("SSH 会话执行失败: %w", waitErr)
}

var (
	nginxCertLineagePattern = regexp.MustCompile(`^[A-Za-z0-9._@-]+$`)
	nginxCertBinaryPattern  = regexp.MustCompile(`^/[A-Za-z0-9._+@/-]+$`)
)

// IsValidNginxCertLineageName 校验 certbot --cert-name 参数白名单。
func IsValidNginxCertLineageName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return false
	}
	return nginxCertLineagePattern.MatchString(name)
}

// IsValidNginxCertBinaryPath 校验远端二进制路径白名单，避免不可信路径拼接进 shell。
func IsValidNginxCertBinaryPath(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" || !strings.HasPrefix(p, "/") {
		return false
	}
	if path.Clean(p) != p {
		return false
	}
	if !nginxCertBinaryPattern.MatchString(p) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// NginxCertPrivilegePrefix 返回在远端提权执行命令的前缀。
// root 直接执行；sudo 使用免密 sudo -n；普通用户返回空串（由调用方决定是否允许）。
func NginxCertPrivilegePrefix(privilege string) string {
	switch strings.TrimSpace(privilege) {
	case "root":
		return ""
	case "sudo":
		return "sudo -n "
	default:
		return ""
	}
}

// BuildCertbotRenewScript 构建 certbot 原地续期脚本。
// 注意：使用 --force-renewal 是为了让 FlashShell 展示的到期判定与默认 30 天
// 阈值立即可执行；调用前的确认、单机 single-flight 与失败冷却负责限制频率。
func BuildCertbotRenewScript(binPath, lineage, privilege string) (string, error) {
	binPath = strings.TrimSpace(binPath)
	lineage = strings.TrimSpace(lineage)
	if !IsValidNginxCertBinaryPath(binPath) {
		return "", define.NewNginxCertError(define.NginxCertErrCertbotMissing, "certbot 可执行文件路径无效")
	}
	if !IsValidNginxCertLineageName(lineage) {
		return "", define.NewNginxCertError(define.NginxCertErrInvalidRequest, "certbot lineage 名称无效")
	}
	privilege = strings.TrimSpace(privilege)
	if privilege != "root" && privilege != "sudo" {
		return "", define.NewNginxCertError(define.NginxCertErrNotPrivileged, "续期需要 root 或免密 sudo")
	}
	prefix := NginxCertPrivilegePrefix(privilege)
	quotedBin := ShellQuotePath(binPath)
	quotedLineage := ShellQuotePath(lineage)
	cmd := prefix + quotedBin +
		" renew --cert-name " + quotedLineage +
		" --non-interactive --force-renewal --no-random-sleep-on-renew"
	return "set +e\n" +
		"LC_ALL=C " + cmd + " 2>&1\n" +
		"exit $?\n", nil
}
