package machine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"path"
	"regexp"
	"strings"

	"FlashDock/define"
)

// 这个文件实现“非 certbot 证书的签发接管”扩展。
//
// Nginx UI 的证书管理器会为它自己签发的 ACME 证书保存记录并在 Nginx 配置目录下
// 原地覆盖证书文件；对于手动上传/第三方 CA 颁发的证书，它也只标记为 manual/upload，
// 不会自动续期。要让一台 Nginx 上现有的第三方证书（例如云厂商下载证书）也能进入
// FlashShell 的续期闭环，FlashShell 采用等价做法：用主机已有 certbot 重新签发一张
// ACME 证书，并接管 Nginx 当前引用的证书文件路径。为避免修改 Nginx 配置，旧证书
// 和私钥先备份，再在原路径建立指向 certbot live 文件的符号链接；续期后 certbot 会更新
// live 链接，Nginx 原路径仍然可用。

const nginxCertIssueLiveRoot = "/etc/letsencrypt/live"

var nginxCertIssueDNSLabelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func normalizeNginxCertIssueDomain(raw string) (string, string) {
	name := strings.ToLower(strings.TrimSpace(raw))
	if name == "" {
		return "", "证书域名列表包含空值"
	}
	if strings.Contains(name, "*") {
		return "", "证书包含通配符域名，当前版本不支持 DNS-01 签发"
	}
	if net.ParseIP(name) != nil {
		return "", "证书包含 IP 地址，当前版本不支持自动签发 IP 证书"
	}
	if len(name) > 253 || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") {
		return "", fmt.Sprintf("证书包含无效域名: %s", raw)
	}
	labels := strings.Split(name, ".")
	if len(labels) < 2 {
		return "", fmt.Sprintf("证书域名不是可公开验证的 DNS 名称: %s", raw)
	}
	for _, label := range labels {
		if !nginxCertIssueDNSLabelPattern.MatchString(label) {
			return "", fmt.Sprintf("证书包含无效域名: %s", raw)
		}
	}
	return name, ""
}

// NginxCertIssueDomains 返回可以用主机 certbot 通过 HTTP-01 重新签发的域名。
// 它来自证书 SAN；SAN 为空时退回 Nginx server_name。通配符、IP 或非法域名会被拒绝，
// 因为 v1 没有 DNS-01 插件和 IP 证书支持，部分签发会静默丢失原证书覆盖范围。
func NginxCertIssueDomains(item define.NginxCertItem) ([]string, string) {
	candidates := item.Domains
	if len(candidates) == 0 {
		candidates = item.ServerNames
	}
	if len(candidates) == 0 {
		return nil, "证书没有可用的 DNS 域名"
	}
	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, raw := range candidates {
		name, reason := normalizeNginxCertIssueDomain(raw)
		if reason != "" {
			return nil, reason
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil, "证书没有可用的 DNS 域名"
	}
	if len(out) > 100 {
		return nil, "域名数量超过单张证书 100 个上限"
	}
	return out, ""
}

// NginxCertIssueLineageName 为接管生成稳定的 certbot cert-name。
// 使用证书路径哈希，避免与用户已有 lineage 冲突，同时重复尝试时复用同一个 lineage。
func NginxCertIssueLineageName(certPath string) string {
	sum := sha256.Sum256([]byte(normalizeNginxCertPath(certPath)))
	return "flashshell-" + hex.EncodeToString(sum[:6])
}

// NginxCertIssueLivePaths 返回 certbot 为指定 lineage 写入的 live 路径。
func NginxCertIssueLivePaths(lineage string) (certPath, keyPath string, err error) {
	if !IsValidNginxCertLineageName(lineage) {
		return "", "", define.NewNginxCertError(define.NginxCertErrInvalidRequest, "certbot lineage 名称无效")
	}
	return path.Join(nginxCertIssueLiveRoot, lineage, "fullchain.pem"),
		path.Join(nginxCertIssueLiveRoot, lineage, "privkey.pem"), nil
}

func isReadableNginxCertItemState(state string) bool {
	switch state {
	case define.NginxCertStateValid, define.NginxCertStateExpiring,
		define.NginxCertStateExpired, define.NginxCertStateUnknown:
		return true
	default:
		return false
	}
}

func isSafeNginxCertFilePath(p string) bool {
	p = strings.TrimSpace(p)
	return strings.HasPrefix(p, "/") && len(p) <= 4096 && !strings.ContainsAny(p, "\r\n\x00")
}

func nginxCertPathUnderLetsEncrypt(p string) bool {
	clean := path.Clean(strings.TrimSpace(p))
	return clean == "/etc/letsencrypt" || strings.HasPrefix(clean, "/etc/letsencrypt/")
}

// CanIssueNginxCert 判断一张非 certbot 证书是否适合用 certbot 重新签发并接管。
// keyPathUsage 是所有扫描结果中私钥路径的引用计数，用于避免误改别的证书共用的私钥。
func CanIssueNginxCert(item define.NginxCertItem, probe *NginxCertProbeInfo, keyPathUsage map[string]int) (bool, string) {
	if item.Renewable {
		return false, "证书已由 certbot 管理"
	}
	if item.Backend != "" {
		return false, "证书已由 certbot 管理，但当前无法安全续期"
	}
	if !isReadableNginxCertItemState(item.State) {
		return false, item.Reason
	}
	if probe == nil || probe.Capability.State != define.NginxCertCapabilityPresent {
		return false, "未检测到 Nginx"
	}
	if !probe.Capability.Running {
		return false, "Nginx 未运行，无法使用 nginx 插件完成 HTTP-01 验证"
	}
	if !probe.Capability.HasCertbot || !IsValidNginxCertBinaryPath(probe.CertbotPath) {
		return false, "未安装 certbot，无法签发新证书"
	}
	privilege := probe.Capability.Privilege
	if privilege != "root" && privilege != "sudo" {
		return false, "需要 root 或免密 sudo 权限才能签发并接管"
	}
	if !isSafeNginxCertFilePath(item.CertPath) || !isSafeNginxCertFilePath(item.KeyPath) {
		return false, "未解析到可用的证书或私钥绝对路径"
	}
	if path.Clean(item.CertPath) == path.Clean(item.KeyPath) {
		return false, "证书路径与私钥路径相同，无法安全接管"
	}
	if nginxCertPathUnderLetsEncrypt(item.CertPath) || nginxCertPathUnderLetsEncrypt(item.KeyPath) {
		return false, "证书路径位于 /etc/letsencrypt 下，无法自动接管"
	}
	if count := keyPathUsage[path.Clean(item.KeyPath)]; count > 1 {
		return false, "私钥路径被多张证书共用，自动接管可能影响其他证书"
	}
	if _, reason := NginxCertIssueDomains(item); reason != "" {
		return false, reason
	}
	return true, ""
}

// BuildCertbotIssueScript 构建首次签发（接管非 certbot 证书）脚本。
// certbot 只负责向 ACME CA 申请新证书并写入 /etc/letsencrypt/live/<lineage>；
// 证书路径切换由 BuildNginxCertTakeoverScript 单独完成，便于失败时回滚。
func BuildCertbotIssueScript(certbotPath, lineage string, domains []string, privilege string) (string, error) {
	if !IsValidNginxCertBinaryPath(certbotPath) {
		return "", define.NewNginxCertError(define.NginxCertErrCertbotMissing, "certbot 可执行文件路径无效")
	}
	if !IsValidNginxCertLineageName(lineage) {
		return "", define.NewNginxCertError(define.NginxCertErrInvalidRequest, "certbot lineage 名称无效")
	}
	if privilege != "root" && privilege != "sudo" {
		return "", define.NewNginxCertError(define.NginxCertErrNotPrivileged, "签发新证书需要 root 或免密 sudo")
	}
	if len(domains) == 0 {
		return "", define.NewNginxCertError(define.NginxCertErrIssueUnsupported, "没有可用于签发的 DNS 域名")
	}
	if len(domains) > 100 {
		return "", define.NewNginxCertError(define.NginxCertErrIssueUnsupported, "域名数量超过单张证书 100 个上限")
	}
	seen := make(map[string]struct{}, len(domains))
	normalized := make([]string, 0, len(domains))
	for _, raw := range domains {
		name, reason := normalizeNginxCertIssueDomain(raw)
		if reason != "" {
			return "", define.NewNginxCertError(define.NginxCertErrIssueUnsupported, reason)
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		normalized = append(normalized, name)
	}

	prefix := ""
	if privilege == "sudo" {
		prefix = "sudo -n "
	}
	var b strings.Builder
	b.WriteString("set +e\n")
	b.WriteString("LC_ALL=C " + prefix + ShellQuotePath(certbotPath) + " certonly")
	b.WriteString(" --nginx --cert-name " + ShellQuotePath(lineage))
	b.WriteString(" --non-interactive --agree-tos --register-unsafely-without-email --no-eff-email")
	b.WriteString(" --preferred-challenges http --expand --keep-until-expiring")
	for _, domain := range normalized {
		b.WriteString(" -d " + ShellQuotePath(domain))
	}
	b.WriteString(" 2>&1\n")
	b.WriteString("exit $?\n")
	return b.String(), nil
}

func validateTakeoverPaths(certPath, keyPath, backupCertPath, backupKeyPath, newCertPath, newKeyPath string) error {
	paths := []string{certPath, keyPath, backupCertPath, backupKeyPath, newCertPath, newKeyPath}
	for _, p := range paths {
		if !isSafeNginxCertFilePath(p) {
			return define.NewNginxCertError(define.NginxCertErrIssueFailed, "证书路径不是安全的绝对路径")
		}
	}
	clean := map[string]bool{}
	for _, p := range paths {
		c := path.Clean(p)
		if clean[c] {
			return define.NewNginxCertError(define.NginxCertErrIssueFailed, "证书接管路径存在重复")
		}
		clean[c] = true
	}
	if path.Clean(certPath) == path.Clean(keyPath) {
		return define.NewNginxCertError(define.NginxCertErrIssueFailed, "证书路径与私钥路径相同")
	}
	return nil
}

const nginxCertIssueRunHelper = `
use_sudo=0
run() {
  if [ "$use_sudo" = "1" ]; then
    sudo -n "$@"
  else
    "$@"
  fi
}
`

// BuildNginxCertTakeoverScript 构建文件接管脚本。
// 原证书/私钥先移动到备份路径，再在原路径建立指向 certbot live 文件的符号链接。
// 脚本自身在任一步失败时恢复原文件；退出码非零表示没有成功接管。
func BuildNginxCertTakeoverScript(certPath, keyPath, backupCertPath, backupKeyPath, newCertPath, newKeyPath, privilege string) (string, error) {
	if privilege != "root" && privilege != "sudo" {
		return "", define.NewNginxCertError(define.NginxCertErrNotPrivileged, "接管证书文件需要 root 或免密 sudo")
	}
	if err := validateTakeoverPaths(certPath, keyPath, backupCertPath, backupKeyPath, newCertPath, newKeyPath); err != nil {
		return "", err
	}
	useSudo := "0"
	if privilege == "sudo" {
		useSudo = "1"
	}
	var b strings.Builder
	b.WriteString("set +e\n")
	b.WriteString("use_sudo=" + useSudo + "\n")
	b.WriteString(nginxCertIssueRunHelper)
	b.WriteString("cert=" + ShellQuotePath(certPath) + "\n")
	b.WriteString("key=" + ShellQuotePath(keyPath) + "\n")
	b.WriteString("cert_bak=" + ShellQuotePath(backupCertPath) + "\n")
	b.WriteString("key_bak=" + ShellQuotePath(backupKeyPath) + "\n")
	b.WriteString("new_cert=" + ShellQuotePath(newCertPath) + "\n")
	b.WriteString("new_key=" + ShellQuotePath(newKeyPath) + "\n")
	b.WriteString(`
if ! run test -s "$new_cert" || ! run test -s "$new_key"; then
  echo __FS_TAKEOVER_ERROR__ new_certificate_missing
  exit 10
fi
if ! run test -e "$cert" && ! run test -L "$cert"; then
  echo __FS_TAKEOVER_ERROR__ old_certificate_missing
  exit 11
fi
if ! run test -e "$key" && ! run test -L "$key"; then
  echo __FS_TAKEOVER_ERROR__ old_key_missing
  exit 12
fi
if run test -e "$cert_bak" || run test -L "$cert_bak"; then
  echo __FS_TAKEOVER_ERROR__ cert_backup_exists
  exit 13
fi
if run test -e "$key_bak" || run test -L "$key_bak"; then
  echo __FS_TAKEOVER_ERROR__ key_backup_exists
  exit 14
fi
cert_backed=0
key_backed=0
restore() {
  if [ "$cert_backed" = "1" ]; then
    run rm -f -- "$cert" 2>/dev/null
    run mv -- "$cert_bak" "$cert" 2>/dev/null
  fi
  if [ "$key_backed" = "1" ]; then
    run rm -f -- "$key" 2>/dev/null
    run mv -- "$key_bak" "$key" 2>/dev/null
  fi
}
if ! run mv -- "$cert" "$cert_bak"; then
  echo __FS_TAKEOVER_ERROR__ cert_backup_failed
  exit 20
fi
cert_backed=1
if ! run mv -- "$key" "$key_bak"; then
  restore
  echo __FS_TAKEOVER_ERROR__ key_backup_failed
  exit 21
fi
key_backed=1
if ! run ln -s -- "$new_cert" "$cert"; then
  restore
  echo __FS_TAKEOVER_ERROR__ cert_link_failed
  exit 22
fi
if ! run ln -s -- "$new_key" "$key"; then
  restore
  echo __FS_TAKEOVER_ERROR__ key_link_failed
  exit 23
fi
echo __FS_TAKEOVER_OK__
exit 0
`)
	return b.String(), nil
}

// BuildNginxCertTakeoverRollbackScript 构建 err 回滚脚本：
// 仅当当前证书/私钥仍是接管脚本建立的符号链接时才替换回备份。
func BuildNginxCertTakeoverRollbackScript(certPath, keyPath, backupCertPath, backupKeyPath, newCertPath, newKeyPath, privilege string) (string, error) {
	if privilege != "root" && privilege != "sudo" {
		return "", define.NewNginxCertError(define.NginxCertErrNotPrivileged, "回滚证书文件需要 root 或免密 sudo")
	}
	if err := validateTakeoverPaths(certPath, keyPath, backupCertPath, backupKeyPath, newCertPath, newKeyPath); err != nil {
		return "", err
	}
	useSudo := "0"
	if privilege == "sudo" {
		useSudo = "1"
	}
	var b strings.Builder
	b.WriteString("set +e\n")
	b.WriteString("use_sudo=" + useSudo + "\n")
	b.WriteString(nginxCertIssueRunHelper)
	b.WriteString("cert=" + ShellQuotePath(certPath) + "\n")
	b.WriteString("key=" + ShellQuotePath(keyPath) + "\n")
	b.WriteString("cert_bak=" + ShellQuotePath(backupCertPath) + "\n")
	b.WriteString("key_bak=" + ShellQuotePath(backupKeyPath) + "\n")
	b.WriteString("new_cert=" + ShellQuotePath(newCertPath) + "\n")
	b.WriteString("new_key=" + ShellQuotePath(newKeyPath) + "\n")
	b.WriteString(`
cert_link=$(run readlink -- "$cert" 2>/dev/null)
key_link=$(run readlink -- "$key" 2>/dev/null)
if [ "$cert_link" != "$new_cert" ] || [ "$key_link" != "$new_key" ]; then
  echo __FS_ROLLBACK_ERROR__ unexpected_link_target
  exit 30
fi
if ! run test -e "$cert_bak" || ! run test -e "$key_bak"; then
  echo __FS_ROLLBACK_ERROR__ backup_missing
  exit 31
fi
if ! run rm -f -- "$cert" || ! run rm -f -- "$key"; then
  echo __FS_ROLLBACK_ERROR__ remove_links_failed
  exit 32
fi
if ! run mv -- "$cert_bak" "$cert"; then
  echo __FS_ROLLBACK_ERROR__ restore_cert_failed
  exit 33
fi
if ! run mv -- "$key_bak" "$key"; then
  echo __FS_ROLLBACK_ERROR__ restore_key_failed
  exit 34
fi
echo __FS_ROLLBACK_OK__
exit 0
`)
	return b.String(), nil
}

// IsReadableNginxCertState 判断证书项状态是否代表证书已可读取。
func IsReadableNginxCertState(state string) bool {
	return isReadableNginxCertItemState(state)
}

// IsSafeNginxCertPath 判断远端证书相关路径是否为可安全拼接进脚本的绝对路径。
func IsSafeNginxCertPath(p string) bool {
	return isSafeNginxCertFilePath(p)
}

// IsNginxCertPathUnderLetsEncrypt 判断路径是否位于 certbot 默认目录下。
func IsNginxCertPathUnderLetsEncrypt(p string) bool {
	return nginxCertPathUnderLetsEncrypt(p)
}
