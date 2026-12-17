package machine

import (
	"encoding/base64"
	"path"
	"strconv"
	"strings"
	"time"

	"FlashDock/define"
)

func validateACMEDeployPaths(certPath, keyPath, backupCertPath, backupKeyPath string) error {
	paths := []string{certPath, keyPath, backupCertPath, backupKeyPath}
	seen := make(map[string]bool, len(paths))
	for _, p := range paths {
		if !isSafeNginxCertFilePath(p) {
			return define.NewNginxCertError(define.NginxCertErrIssueFailed, "证书部署路径不是安全的绝对路径")
		}
		clean := path.Clean(p)
		if seen[clean] {
			return define.NewNginxCertError(define.NginxCertErrIssueFailed, "证书部署路径存在重复")
		}
		seen[clean] = true
	}
	if path.Clean(certPath) == path.Clean(keyPath) {
		return define.NewNginxCertError(define.NginxCertErrIssueFailed, "证书路径与私钥路径相同")
	}
	return nil
}

// BuildNginxCertACMECertDeployScript 构建本地 ACME 证书的远端部署脚本。
// 证书/私钥通过 base64 只写入脚本 stdin，不写日志；旧文件先备份，再用同目录临时文件
// 重命名到原路径。脚本自身在失败时恢复旧文件，保留备份直到调用方决定下一步。
func BuildNginxCertACMECertDeployScript(certPath, keyPath, backupCertPath, backupKeyPath string, certPEM, keyPEM []byte, privilege string) (string, error) {
	if privilege != "root" && privilege != "sudo" {
		return "", define.NewNginxCertError(define.NginxCertErrNotPrivileged, "部署证书需要 root 或免密 sudo")
	}
	if err := validateACMEDeployPaths(certPath, keyPath, backupCertPath, backupKeyPath); err != nil {
		return "", err
	}
	if len(certPEM) == 0 || len(keyPEM) == 0 {
		return "", define.NewNginxCertError(define.NginxCertErrIssueFailed, "证书或私钥内容为空")
	}
	if len(certPEM) > 1<<20 || len(keyPEM) > 1<<20 {
		return "", define.NewNginxCertError(define.NginxCertErrIssueFailed, "证书或私钥内容超过 1 MiB 上限")
	}
	useSudo := "0"
	if privilege == "sudo" {
		useSudo = "1"
	}
	certData := base64.StdEncoding.EncodeToString(certPEM)
	keyData := base64.StdEncoding.EncodeToString(keyPEM)
	var b strings.Builder
	b.WriteString("set +e\n")
	b.WriteString("use_sudo=" + useSudo + "\n")
	b.WriteString(nginxCertIssueRunHelper)
	b.WriteString("cert=" + ShellQuotePath(certPath) + "\n")
	b.WriteString("key=" + ShellQuotePath(keyPath) + "\n")
	b.WriteString("cert_bak=" + ShellQuotePath(backupCertPath) + "\n")
	b.WriteString("key_bak=" + ShellQuotePath(backupKeyPath) + "\n")
	b.WriteString("cert_data=" + ShellQuotePath(certData) + "\n")
	b.WriteString("key_data=" + ShellQuotePath(keyData) + "\n")
	b.WriteString(`
tmp_cert=""
tmp_key=""

cleanup_temps() {
  [ -n "$tmp_cert" ] && run rm -f -- "$tmp_cert" 2>/dev/null
  [ -n "$tmp_key" ] && run rm -f -- "$tmp_key" 2>/dev/null
}
restore_old() {
  if [ "$cert_installed" = "1" ]; then run rm -f -- "$cert" 2>/dev/null; fi
  if [ "$key_installed" = "1" ]; then run rm -f -- "$key" 2>/dev/null; fi
  if [ "$cert_backed" = "1" ]; then run mv -- "$cert_bak" "$cert" 2>/dev/null; fi
  if [ "$key_backed" = "1" ]; then run mv -- "$key_bak" "$key" 2>/dev/null; fi
}

if run test -e "$cert_bak" || run test -L "$cert_bak"; then
  echo __FS_ACME_DEPLOY_ERROR__ cert_backup_exists
  exit 12
fi
if run test -e "$key_bak" || run test -L "$key_bak"; then
  echo __FS_ACME_DEPLOY_ERROR__ key_backup_exists
  exit 13
fi

cert_dir=$(dirname -- "$cert")
key_dir=$(dirname -- "$key")
if ! run mkdir -p -- "$cert_dir" "$key_dir"; then
  echo __FS_ACME_DEPLOY_ERROR__ mkdir_failed
  exit 14
fi
tmp_cert=$(run mktemp "$cert_dir/.fs-acme-cert.XXXXXX" 2>/dev/null)
tmp_key=$(run mktemp "$key_dir/.fs-acme-key.XXXXXX" 2>/dev/null)
if [ -z "$tmp_cert" ] || [ -z "$tmp_key" ]; then
  cleanup_temps
  echo __FS_ACME_DEPLOY_ERROR__ temp_file_failed
  exit 14
fi
if ! printf '%s' "$cert_data" | run sh -c 'base64 -d > "$1"' fs-acme "$tmp_cert"; then
  cleanup_temps
  echo __FS_ACME_DEPLOY_ERROR__ cert_decode_failed
  exit 15
fi
if ! printf '%s' "$key_data" | run sh -c 'base64 -d > "$1"' fs-acme "$tmp_key"; then
  cleanup_temps
  echo __FS_ACME_DEPLOY_ERROR__ key_decode_failed
  exit 16
fi
if ! run chmod 0644 "$tmp_cert" || ! run chmod 0600 "$tmp_key"; then
  cleanup_temps
  echo __FS_ACME_DEPLOY_ERROR__ temp_permission_failed
  exit 17
fi
if ! run test -s "$tmp_cert" || ! run test -s "$tmp_key"; then
  cleanup_temps
  echo __FS_ACME_DEPLOY_ERROR__ temp_file_empty
  exit 18
fi

cert_backed=0
key_backed=0
cert_installed=0
key_installed=0
if run test -e "$cert" || run test -L "$cert"; then
  if ! run mv -- "$cert" "$cert_bak"; then
    cleanup_temps
    echo __FS_ACME_DEPLOY_ERROR__ cert_backup_failed
    exit 20
  fi
  cert_backed=1
fi
if run test -e "$key" || run test -L "$key"; then
  if ! run mv -- "$key" "$key_bak"; then
    restore_old
    cleanup_temps
    echo __FS_ACME_DEPLOY_ERROR__ key_backup_failed
    exit 21
  fi
  key_backed=1
fi
if ! run mv -- "$tmp_cert" "$cert"; then
  restore_old
  cleanup_temps
  echo __FS_ACME_DEPLOY_ERROR__ cert_install_failed
  exit 22
fi
cert_installed=1
tmp_cert=""
if ! run mv -- "$tmp_key" "$key"; then
  restore_old
  cleanup_temps
  echo __FS_ACME_DEPLOY_ERROR__ key_install_failed
  exit 23
fi
key_installed=1
tmp_key=""
echo __FS_ACME_DEPLOY_OK__
exit 0
`)
	return b.String(), nil
}

// BuildNginxCertACMERollbackScript 恢复部署脚本之前的证书和私钥。
func BuildNginxCertACMERollbackScript(certPath, keyPath, backupCertPath, backupKeyPath, privilege string) (string, error) {
	if privilege != "root" && privilege != "sudo" {
		return "", define.NewNginxCertError(define.NginxCertErrNotPrivileged, "回滚证书需要 root 或免密 sudo")
	}
	if err := validateACMEDeployPaths(certPath, keyPath, backupCertPath, backupKeyPath); err != nil {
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
	b.WriteString(`
if ! run rm -f -- "$cert" "$key"; then
  echo __FS_ACME_ROLLBACK_ERROR__ remove_current_failed
  exit 12
fi
if run test -e "$cert_bak" || run test -L "$cert_bak"; then
  if ! run mv -- "$cert_bak" "$cert"; then
    echo __FS_ACME_ROLLBACK_ERROR__ cert_restore_failed
    exit 13
  fi
fi
if run test -e "$key_bak" || run test -L "$key_bak"; then
  if ! run mv -- "$key_bak" "$key"; then
    echo __FS_ACME_ROLLBACK_ERROR__ key_restore_failed
    exit 14
  fi
fi
echo __FS_ACME_ROLLBACK_OK__
exit 0
`)
	return b.String(), nil
}

// ACMEDeployTimestamp 返回证书部署备份路径使用的时间戳片段。
func ACMEDeployTimestamp() string {
	return strconv.FormatInt(time.Now().UnixNano(), 36)
}
