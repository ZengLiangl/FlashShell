package machine

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"FlashDock/define"
)

var acmeHTTP01TokenPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

const (
	nginxHTTP01MarkerBegin = "# FLASHSHELL-ACME-HTTP01-BEGIN"
	nginxHTTP01MarkerEnd   = "# FLASHSHELL-ACME-HTTP01-END"
)

// NginxHTTP01Responder 在远端 Nginx 上以零依赖方式提供 ACME HTTP-01 验证响应。
// 它通过 SSH 临时在对应域名的 80 端口 server 块顶部（或 http 块内）注入
// `if ($uri = "/.well-known/acme-challenge/<token>") { return 200 "<keyAuth>"; }`
// 优先于任何 rewrite / return 301 / proxy_pass 执行，验证完成后自动恢复原配置并 reload。
type NginxHTTP01Responder struct {
	runner RemoteRunner
	probe  *NginxCertProbeInfo

	mu      sync.Mutex
	backups map[string]string // configFile -> backupPath
	cleaned bool
}

// NewNginxHTTP01Responder 构造远端 Nginx HTTP-01 验证处理器。
func NewNginxHTTP01Responder(runner RemoteRunner, probe *NginxCertProbeInfo) *NginxHTTP01Responder {
	return &NginxHTTP01Responder{
		runner:  runner,
		probe:   probe,
		backups: make(map[string]string),
	}
}

func validateHTTP01Params(domain, token, keyAuth string) error {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" || strings.ContainsAny(domain, " \t\r\n;{}\"'\\") {
		return define.NewNginxCertError(define.NginxCertErrACMEOrder, "HTTP-01 域名无效")
	}
	if !acmeHTTP01TokenPattern.MatchString(token) || len(token) > 256 {
		return define.NewNginxCertError(define.NginxCertErrACMEOrder, "HTTP-01 token 格式无效")
	}
	if !acmeHTTP01TokenPattern.MatchString(keyAuth) || len(keyAuth) > 512 {
		return define.NewNginxCertError(define.NginxCertErrACMEOrder, "HTTP-01 keyAuth 格式无效")
	}
	return nil
}

// Present 在远端 Nginx 上为指定域名注入临时 HTTP-01 验证规则并 reload。
func (r *NginxHTTP01Responder) Present(ctx context.Context, domain, token, keyAuth string) error {
	if r == nil || r.runner == nil || r.probe == nil {
		return define.NewNginxCertError(define.NginxCertErrProbe, "缺少远端 Nginx 连接信息")
	}
	if err := validateHTTP01Params(domain, token, keyAuth); err != nil {
		return err
	}
	privilege := r.probe.Capability.Privilege
	if privilege != "root" && privilege != "sudo" {
		return define.NewNginxCertError(define.NginxCertErrNotPrivileged, "HTTP-01 需要 root 或免密 sudo 权限以重载 Nginx")
	}

	targetFile, err := r.findTargetConfigFile(ctx, domain)
	if err != nil {
		return err
	}
	raw, err := r.readRemoteFile(ctx, targetFile)
	if err != nil {
		return err
	}
	modified, err := InjectNginxHTTP01Challenge(string(raw), domain, token, keyAuth)
	if err != nil {
		return err
	}

	r.mu.Lock()
	backupPath, alreadyBacked := r.backups[targetFile]
	if !alreadyBacked {
		backupPath = targetFile + ".flashshell-http01-bak-" + ACMEDeployTimestamp()
	}
	r.mu.Unlock()

	if err := r.writeRemoteConfig(ctx, targetFile, backupPath, !alreadyBacked, []byte(modified)); err != nil {
		return err
	}
	if !alreadyBacked {
		r.mu.Lock()
		r.backups[targetFile] = backupPath
		r.cleaned = false
		r.mu.Unlock()
	}

	reloadRes := ReloadNginxAfterCertRenew(ctx, r.runner, r.probe)
	if !reloadRes.Reloaded {
		_ = r.restoreAll(context.Background())
		msg := reloadRes.Message
		if reloadRes.Output != "" {
			msg += "\n" + reloadRes.Output
		}
		return define.NewNginxCertError(define.NginxCertErrTestFailed, "注入 HTTP-01 验证规则后重载 Nginx 失败（已自动恢复原配置）: "+msg)
	}
	return nil
}

// CleanUp 恢复所有被临时修改的 Nginx 配置文件并 reload（幂等）。
func (r *NginxHTTP01Responder) CleanUp(ctx context.Context, _ string, _ string) error {
	return r.restoreAll(ctx)
}

func (r *NginxHTTP01Responder) restoreAll(ctx context.Context) error {
	r.mu.Lock()
	if r.cleaned || len(r.backups) == 0 {
		r.mu.Unlock()
		return nil
	}
	toRestore := make(map[string]string, len(r.backups))
	for k, v := range r.backups {
		toRestore[k] = v
	}
	r.cleaned = true
	r.backups = make(map[string]string)
	r.mu.Unlock()

	var errs []string
	for targetFile, backupPath := range toRestore {
		if err := r.restoreRemoteConfig(ctx, targetFile, backupPath); err != nil {
			errs = append(errs, err.Error())
		}
	}
	reloadRes := ReloadNginxAfterCertRenew(ctx, r.runner, r.probe)
	if !reloadRes.Reloaded && reloadRes.Message != "" {
		errs = append(errs, "恢复配置后 reload 失败: "+reloadRes.Message)
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func (r *NginxHTTP01Responder) findTargetConfigFile(ctx context.Context, domain string) (string, error) {
	privilege := r.probe.Capability.Privilege
	bin := r.probe.Capability.Binary
	if !IsValidNginxCertBinaryPath(bin) {
		return "", define.NewNginxCertError(define.NginxCertErrProbe, "未找到有效的 Nginx 二进制路径")
	}
	useSudo := "0"
	if privilege == "sudo" {
		useSudo = "1"
	}
	script := "set +e\nuse_sudo=" + useSudo + "\n" + nginxCertIssueRunHelper +
		"run " + ShellQuotePath(bin) + " -T 2>/dev/null\n"
	out, _, _, err := r.runner.Run(ctx, script, 4<<20)
	if err == nil && len(out) > 0 {
		if matched := findPort80ConfigFileFromDump(string(out), domain); matched != "" && isSafeNginxCertFilePath(matched) {
			return matched, nil
		}
	}
	confPath := strings.TrimSpace(r.probe.ConfPath)
	if isSafeNginxCertFilePath(confPath) {
		return confPath, nil
	}
	return "/etc/nginx/nginx.conf", nil
}

func (r *NginxHTTP01Responder) readRemoteFile(ctx context.Context, filePath string) ([]byte, error) {
	if !isSafeNginxCertFilePath(filePath) {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "Nginx 配置文件路径无效")
	}
	useSudo := "0"
	if r.probe.Capability.Privilege == "sudo" {
		useSudo = "1"
	}
	script := "set +e\nuse_sudo=" + useSudo + "\n" + nginxCertIssueRunHelper +
		"run cat -- " + ShellQuotePath(filePath) + "\n"
	out, exitCode, _, err := r.runner.Run(ctx, script, 2<<20)
	if err != nil || exitCode != 0 {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, fmt.Sprintf("读取 Nginx 配置文件 %s 失败", filePath))
	}
	return out, nil
}

func (r *NginxHTTP01Responder) writeRemoteConfig(ctx context.Context, targetFile, backupPath string, needBackup bool, content []byte) error {
	useSudo := "0"
	if r.probe.Capability.Privilege == "sudo" {
		useSudo = "1"
	}
	encoded := base64.StdEncoding.EncodeToString(content)
	var b strings.Builder
	b.WriteString("set +e\n")
	b.WriteString("use_sudo=" + useSudo + "\n")
	b.WriteString(nginxCertIssueRunHelper)
	b.WriteString("target=" + ShellQuotePath(targetFile) + "\n")
	b.WriteString("bak=" + ShellQuotePath(backupPath) + "\n")
	b.WriteString("data=" + ShellQuotePath(encoded) + "\n")
	if needBackup {
		b.WriteString("if ! run cp -p -- \"$target\" \"$bak\"; then echo __FS_HTTP01_ERR__ backup_failed; exit 10; fi\n")
	}
	b.WriteString(`
dir=$(dirname -- "$target")
tmp=$(run mktemp "$dir/.fs-http01-conf.XXXXXX" 2>/dev/null)
if [ -z "$tmp" ]; then echo __FS_HTTP01_ERR__ mktemp_failed; exit 11; fi
if ! printf '%s' "$data" | run sh -c 'base64 -d > "$1"' fs-http01 "$tmp"; then
  run rm -f -- "$tmp" 2>/dev/null
  echo __FS_HTTP01_ERR__ decode_failed
  exit 12
fi
run chmod 0644 "$tmp" 2>/dev/null
if ! run mv -f -- "$tmp" "$target"; then
  run rm -f -- "$tmp" 2>/dev/null
  echo __FS_HTTP01_ERR__ move_failed
  exit 13
fi
echo __FS_HTTP01_WRITE_OK__
exit 0
`)
	out, exitCode, _, err := r.runner.Run(ctx, b.String(), 64*1024)
	if err != nil || exitCode != 0 {
		return define.NewNginxCertError(define.NginxCertErrACMEOrder, "写入临时 HTTP-01 Nginx 配置失败: "+strings.TrimSpace(string(out)))
	}
	return nil
}

func (r *NginxHTTP01Responder) restoreRemoteConfig(ctx context.Context, targetFile, backupPath string) error {
	useSudo := "0"
	if r.probe.Capability.Privilege == "sudo" {
		useSudo = "1"
	}
	var b strings.Builder
	b.WriteString("set +e\n")
	b.WriteString("use_sudo=" + useSudo + "\n")
	b.WriteString(nginxCertIssueRunHelper)
	b.WriteString("target=" + ShellQuotePath(targetFile) + "\n")
	b.WriteString("bak=" + ShellQuotePath(backupPath) + "\n")
	b.WriteString(`
if run test -e "$bak"; then
  if ! run mv -f -- "$bak" "$target"; then
    echo __FS_HTTP01_ERR__ restore_failed
    exit 10
  fi
fi
echo __FS_HTTP01_RESTORE_OK__
exit 0
`)
	out, exitCode, _, err := r.runner.Run(ctx, b.String(), 64*1024)
	if err != nil || exitCode != 0 {
		return fmt.Errorf("恢复 %s 失败: %s", targetFile, strings.TrimSpace(string(out)))
	}
	return nil
}

// findPort80ConfigFileFromDump 从 `nginx -T` 输出中查找包含匹配域名的 80 端口 server 块所在配置文件。
func findPort80ConfigFileFromDump(dump, domain string) string {
	domain = strings.ToLower(strings.TrimSpace(domain))
	const prefix = "# configuration file "
	var currentFile string
	var currentBuf strings.Builder
	fallbackFile := ""

	checkCurrent := func() string {
		if currentFile == "" {
			return ""
		}
		text := currentBuf.String()
		if _, found := findMatchingPort80ServerInsertPos(text, domain); found {
			return currentFile
		}
		if fallbackFile == "" {
			if _, found := findHTTPBlockInsertPos(text); found {
				fallbackFile = currentFile
			}
		}
		return ""
	}

	for _, line := range strings.Split(dump, "\n") {
		if strings.HasPrefix(line, prefix) && strings.HasSuffix(strings.TrimSpace(line), ":") {
			if matched := checkCurrent(); matched != "" {
				return matched
			}
			trimmed := strings.TrimSpace(strings.TrimPrefix(line, prefix))
			currentFile = strings.TrimSuffix(trimmed, ":")
			currentBuf.Reset()
			continue
		}
		currentBuf.WriteString(line)
		currentBuf.WriteByte('\n')
	}
	if matched := checkCurrent(); matched != "" {
		return matched
	}
	return fallbackFile
}

// InjectNginxHTTP01Challenge 在 Nginx 配置文本中注入临时 HTTP-01 验证规则。
// 优先注入到匹配的 80 端口 server 块顶部（优先于 rewrite/return 301 执行）；
// 若没有对应的 80 端口 server 块，则在 http { 顶部注入一个临时 80 端口 server 块。
func InjectNginxHTTP01Challenge(content, domain, token, keyAuth string) (string, error) {
	if err := validateHTTP01Params(domain, token, keyAuth); err != nil {
		return "", err
	}
	rule := fmt.Sprintf("\n    %s\n    if ($uri = \"/.well-known/acme-challenge/%s\") { return 200 \"%s\"; }\n    %s\n",
		nginxHTTP01MarkerBegin, token, keyAuth, nginxHTTP01MarkerEnd)

	if pos, ok := findMatchingPort80ServerInsertPos(content, domain); ok {
		return content[:pos] + rule + content[pos:], nil
	}
	if pos, ok := findHTTPBlockInsertPos(content); ok {
		serverBlock := fmt.Sprintf(
			"\n    %s\n    server {\n        listen 80;\n        server_name %s;\n        if ($uri = \"/.well-known/acme-challenge/%s\") { return 200 \"%s\"; }\n    }\n    %s\n",
			nginxHTTP01MarkerBegin, strings.ToLower(strings.TrimSpace(domain)), token, keyAuth, nginxHTTP01MarkerEnd,
		)
		return content[:pos] + serverBlock + content[pos:], nil
	}
	return "", define.NewNginxCertError(define.NginxCertErrACMEOrder, "未在 Nginx 配置中找到可注入 HTTP-01 规则的 server 或 http 块")
}

type nginxBlockSpan struct {
	name      string
	openBrace int // index of '{'
	endBrace  int // index of '}'
}

func scanNginxBlocks(content string) []nginxBlockSpan {
	var spans []nginxBlockSpan
	var stack []int // indices into spans
	var word strings.Builder
	var lastWord string
	inComment := false
	inSingle := false
	inDouble := false
	escaped := false

	for i := 0; i < len(content); i++ {
		ch := content[i]
		if inComment {
			if ch == '\n' {
				inComment = false
			}
			continue
		}
		if escaped {
			escaped = false
			continue
		}
		if inSingle {
			if ch == '\\' {
				escaped = true
			} else if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if inDouble {
			if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inDouble = false
			}
			continue
		}
		switch ch {
		case '#':
			inComment = true
			if word.Len() > 0 {
				lastWord = word.String()
				word.Reset()
			}
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '\\':
			escaped = true
		case ' ', '\t', '\r', '\n', ';':
			if word.Len() > 0 {
				lastWord = word.String()
				word.Reset()
			}
			if ch == ';' {
				lastWord = ""
			}
		case '{':
			if word.Len() > 0 {
				lastWord = word.String()
				word.Reset()
			}
			idx := len(spans)
			spans = append(spans, nginxBlockSpan{name: strings.ToLower(lastWord), openBrace: i, endBrace: -1})
			stack = append(stack, idx)
			lastWord = ""
		case '}':
			if word.Len() > 0 {
				word.Reset()
			}
			lastWord = ""
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				spans[top].endBrace = i
			}
		default:
			word.WriteByte(ch)
		}
	}
	return spans
}

func findMatchingPort80ServerInsertPos(content, domain string) (int, bool) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	spans := scanNginxBlocks(content)
	for _, sp := range spans {
		if sp.name != "server" || sp.endBrace <= sp.openBrace {
			continue
		}
		body := content[sp.openBrace+1 : sp.endBrace]
		if serverBlockListensPort80(body) && serverBlockMatchesDomain(body, domain) {
			return sp.openBrace + 1, true
		}
	}
	return 0, false
}

func findHTTPBlockInsertPos(content string) (int, bool) {
	spans := scanNginxBlocks(content)
	for _, sp := range spans {
		if sp.name == "http" && sp.endBrace > sp.openBrace {
			return sp.openBrace + 1, true
		}
	}
	return 0, false
}

func stripNginxComments(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			lines[i] = line[:idx]
		}
	}
	return strings.Join(lines, "\n")
}

func serverBlockListensPort80(body string) bool {
	cleaned := stripNginxComments(body)
	for _, stmt := range strings.Split(cleaned, ";") {
		fields := strings.Fields(stmt)
		if len(fields) < 2 || strings.ToLower(fields[0]) != "listen" {
			continue
		}
		addr := fields[1]
		if addr == "80" || strings.HasSuffix(addr, ":80") {
			// 排除带 ssl 的奇怪配置
			hasSSL := false
			for _, f := range fields[2:] {
				if strings.ToLower(f) == "ssl" {
					hasSSL = true
					break
				}
			}
			if !hasSSL {
				return true
			}
		}
	}
	return false
}

func serverBlockMatchesDomain(body, domain string) bool {
	cleaned := stripNginxComments(body)
	for _, stmt := range strings.Split(cleaned, ";") {
		fields := strings.Fields(stmt)
		if len(fields) < 2 || strings.ToLower(fields[0]) != "server_name" {
			continue
		}
		for _, name := range fields[1:] {
			if strings.ToLower(strings.Trim(name, `"'`)) == domain {
				return true
			}
		}
	}
	return false
}
