package machine

import (
	"strings"

	"FlashDock/define"
)

// BuildCertbotInstallScript 构建在主机上自动安装 certbot 的脚本。
// 只有用户在 FlashShell 中显式点击“安装 certbot”时才会执行；不会在探测/扫描时自动运行。
// 支持 apt-get（Debian/Ubuntu）、dnf/yum（RHEL 系）和 snap；安装 nginx 插件失败时
// 退回到只安装 certbot 并用标准输出标记通知调用方。
func BuildCertbotInstallScript(privilege string) (string, error) {
	useSudo := "0"
	switch privilege {
	case "root":
	case "sudo":
		useSudo = "1"
	default:
		return "", define.NewNginxCertError(define.NginxCertErrNotPrivileged, "安装 certbot 需要 root 或免密 sudo")
	}
	var b strings.Builder
	b.WriteString("set +e\n")
	b.WriteString("use_sudo=" + useSudo + "\n")
	b.WriteString(nginxCertIssueRunHelper)
	b.WriteString(`
LC_ALL=C
export LC_ALL

if command -v apt-get >/dev/null 2>&1; then
  echo __FS_INSTALL_METHOD__ apt-get
  run env DEBIAN_FRONTEND=noninteractive apt-get update -y >/dev/null 2>&1
  run env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends certbot python3-certbot-nginx 2>&1
  rc=$?
  if [ "$rc" -ne 0 ]; then
    run env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends certbot 2>&1
    rc=$?
    if [ "$rc" -eq 0 ]; then echo __FS_CERTBOT_NGINX_PLUGIN__ missing; fi
  fi
  exit $rc
fi

if command -v dnf >/dev/null 2>&1; then
  echo __FS_INSTALL_METHOD__ dnf
  run dnf install -y certbot python3-certbot-nginx 2>&1
  rc=$?
  if [ "$rc" -ne 0 ]; then
    run dnf install -y certbot 2>&1
    rc=$?
    if [ "$rc" -eq 0 ]; then echo __FS_CERTBOT_NGINX_PLUGIN__ missing; fi
  fi
  exit $rc
fi

if command -v yum >/dev/null 2>&1; then
  echo __FS_INSTALL_METHOD__ yum
  run yum install -y certbot python3-certbot-nginx 2>&1
  rc=$?
  if [ "$rc" -ne 0 ]; then
    run yum install -y certbot 2>&1
    rc=$?
    if [ "$rc" -eq 0 ]; then echo __FS_CERTBOT_NGINX_PLUGIN__ missing; fi
  fi
  exit $rc
fi

if command -v snap >/dev/null 2>&1; then
  echo __FS_INSTALL_METHOD__ snap
  run snap install certbot --classic 2>&1
  exit $?
fi

echo __FS_INSTALL_METHOD__ none
echo "No supported package manager found (tried apt-get, dnf, yum, snap). Install certbot manually."
exit 127
`)
	return b.String(), nil
}

// ParseCertbotInstallOutput 提取安装脚本的输出标记，并返回去除标记后的文本。
func ParseCertbotInstallOutput(output []byte) (method string, pluginMissing bool, cleaned string) {
	text := strings.ReplaceAll(string(output), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "__FS_INSTALL_METHOD__ "):
			method = strings.TrimSpace(strings.TrimPrefix(line, "__FS_INSTALL_METHOD__ "))
		case line == "__FS_CERTBOT_NGINX_PLUGIN__ missing":
			pluginMissing = true
		default:
			kept = append(kept, line)
		}
	}
	return method, pluginMissing, strings.TrimSpace(strings.Join(kept, "\n"))
}
