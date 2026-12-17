package machine

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"FlashDock/define"
)

// NginxCertProbeInfo 探测结果 + 扫描阶段需要的内部路径信息。
type NginxCertProbeInfo struct {
	Capability     define.NginxCertCapability
	Prefix         string
	ConfPath       string
	CertbotPath    string
	CertbotVersion string
	NginxVInfo     string
}

// nginxCertProbeScript 固定探测脚本：只看二进制、运行状态、权限和 certbot，不读配置/证书。
// 输出使用固定前缀键值，Go 端解析，避免依赖 grep/sed 的本地化输出。
const nginxCertProbeScript = `set +e
echo __FS_NGINX_PROBE__

find_abs() {
  for c in "$@"; do
    [ -n "$c" ] || continue
    case "$c" in
      /*) if [ -x "$c" ]; then printf '%s\n' "$c"; return 0; fi ;;
    esac
  done
  return 1
}

binary=""
for c in nginx openresty; do
  p=$(command -v "$c" 2>/dev/null)
  case "$p" in
    /*) if [ -x "$p" ]; then binary=$p; break; fi ;;
  esac
done
if [ -z "$binary" ]; then
  binary=$(find_abs \
    /usr/sbin/nginx /usr/local/sbin/nginx /usr/local/nginx/sbin/nginx \
    /usr/bin/nginx /sbin/nginx \
    /usr/local/openresty/nginx/sbin/nginx /usr/local/openresty/bin/openresty \
    /opt/openresty/nginx/sbin/nginx 2>/dev/null)
fi

running=0
if command -v pgrep >/dev/null 2>&1; then
  pgrep -x nginx >/dev/null 2>&1 && running=1
  pgrep -x openresty >/dev/null 2>&1 && running=1
fi
if [ "$running" = "0" ]; then
  ps -eo comm= 2>/dev/null | grep -Eq '^(nginx|openresty)$' && running=1
fi

# 进程存在但 PATH/常见目录找不到二进制时，尝试从 /proc 反查。
if [ -z "$binary" ] && [ "$running" = "1" ]; then
  pid=""
  if command -v pgrep >/dev/null 2>&1; then
    pid=$(pgrep -x nginx 2>/dev/null | head -n 1)
    [ -n "$pid" ] || pid=$(pgrep -x openresty 2>/dev/null | head -n 1)
  fi
  if [ -n "$pid" ] && [ -r "/proc/$pid/exe" ]; then
    exe=$(readlink -f "/proc/$pid/exe" 2>/dev/null)
    case "$exe" in
      /*) [ -x "$exe" ] && binary=$exe ;;
    esac
  fi
fi

version_raw=""
vinfo=""
if [ -n "$binary" ]; then
  version_raw=$("$binary" -v 2>&1 | tr '\n' ' ')
  vinfo=$("$binary" -V 2>&1 | tr '\n' ' ')
fi

uid=$(id -u 2>/dev/null)
privilege=user
if [ "$uid" = "0" ]; then
  privilege=root
elif command -v sudo >/dev/null 2>&1 && sudo -n true >/dev/null 2>&1; then
  privilege=sudo
fi

certbot_bin=""
if [ -n "$binary" ] || [ "$running" = "1" ]; then
  p=$(command -v certbot 2>/dev/null)
  case "$p" in
    /*) if [ -x "$p" ]; then certbot_bin=$p; fi ;;
  esac
  if [ -z "$certbot_bin" ]; then
    certbot_bin=$(find_abs /usr/bin/certbot /usr/local/bin/certbot /snap/bin/certbot /usr/sbin/certbot 2>/dev/null)
  fi
fi
certbot_version=""
if [ -n "$certbot_bin" ]; then
  certbot_version=$("$certbot_bin" --version 2>&1 | head -n 1 | tr '\n' ' ')
fi

server_time=$(date +%s 2>/dev/null)
case "$server_time" in ''|*[!0-9]*) server_time=0 ;; esac

printf 'binary=%s\n' "$binary"
printf 'running=%s\n' "$running"
printf 'version_raw=%s\n' "$version_raw"
printf 'vinfo=%s\n' "$vinfo"
printf 'uid=%s\n' "$uid"
printf 'privilege=%s\n' "$privilege"
printf 'certbot=%s\n' "$certbot_bin"
printf 'certbot_version=%s\n' "$certbot_version"
printf 'server_time=%s\n' "$server_time"
echo __FS_NGINX_PROBE_END__
exit 0
`

const nginxCertProbeOutputLimit = 64 * 1024

var (
	nginxCertVersionPattern   = regexp.MustCompile(`(?i)(?:nginx|openresty)/([0-9][A-Za-z0-9._-]*)`)
	nginxCertCertbotVersionRE = regexp.MustCompile(`(?i)certbot\s+([0-9][A-Za-z0-9._-]*)`)
)

// ProbeNginxCerts 执行一次轻量探测；不读取 Nginx 配置或证书文件。
func ProbeNginxCerts(ctx context.Context, runner RemoteRunner) (*NginxCertProbeInfo, error) {
	if runner == nil {
		return nil, define.NewNginxCertError(define.NginxCertErrProbe, "远端命令通道不可用")
	}
	out, _, truncated, err := runner.Run(ctx, nginxCertProbeScript, nginxCertProbeOutputLimit)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, define.NewNginxCertError(define.NginxCertErrProbe, "探测超时")
		}
		return nil, define.NewNginxCertError(define.NginxCertErrSSHConnect, "SSH 连接或会话失败: "+err.Error())
	}
	if truncated {
		return nil, define.NewNginxCertError(define.NginxCertErrProbe, "探测输出超过大小上限")
	}
	info, err := ParseNginxCertProbeOutput(out, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	return info, nil
}

// ParseNginxCertProbeOutput 解析固定格式的探测输出（纯函数，便于测试）。
func ParseNginxCertProbeOutput(out []byte, checkedAt int64) (*NginxCertProbeInfo, error) {
	lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	start, end := -1, -1
	for i, line := range lines {
		switch strings.TrimSpace(line) {
		case "__FS_NGINX_PROBE__":
			if start < 0 {
				start = i
			}
		case "__FS_NGINX_PROBE_END__":
			if start >= 0 && end < 0 {
				end = i
			}
		}
	}
	if start < 0 || end < 0 || end <= start {
		return nil, define.NewNginxCertError(define.NginxCertErrProbe, "探测输出缺少固定标记")
	}

	values := make(map[string]string)
	for _, line := range lines[start+1 : end] {
		line = strings.TrimRight(line, " \t")
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		value := strings.TrimSpace(line[idx+1:])
		if _, exists := values[key]; !exists {
			values[key] = value
		}
	}

	binary := strings.TrimSpace(values["binary"])
	if binary != "" && !strings.HasPrefix(binary, "/") {
		binary = ""
	}
	running := parseNginxCertInt(values["running"]) != 0
	serverTime := int64(parseNginxCertInt(values["server_time"]))
	if serverTime < 0 {
		serverTime = 0
	}
	versionRaw := strings.TrimSpace(values["version_raw"])
	vinfo := strings.TrimSpace(values["vinfo"])

	version := ""
	if m := nginxCertVersionPattern.FindStringSubmatch(versionRaw); len(m) == 2 {
		version = m[1]
	} else if versionRaw != "" {
		// 无法识别时保留精简原文，方便 UI 展示；避免把大段输出塞进缓存。
		version = truncateNginxCertText(versionRaw, 120)
	}

	privilege := strings.ToLower(strings.TrimSpace(values["privilege"]))
	switch privilege {
	case "root", "sudo", "user":
	default:
		if strings.TrimSpace(values["uid"]) == "0" {
			privilege = "root"
		} else {
			privilege = "user"
		}
	}

	certbotPath := strings.TrimSpace(values["certbot"])
	if certbotPath != "" && !IsValidNginxCertBinaryPath(certbotPath) {
		certbotPath = ""
	}
	certbotVersionRaw := strings.TrimSpace(values["certbot_version"])
	certbotVersion := ""
	if m := nginxCertCertbotVersionRE.FindStringSubmatch(certbotVersionRaw); len(m) == 2 {
		certbotVersion = m[1]
	} else if certbotVersionRaw != "" {
		certbotVersion = truncateNginxCertText(certbotVersionRaw, 80)
	}

	present := binary != "" || running
	capability := define.NginxCertCapability{
		State:          define.NginxCertCapabilityAbsent,
		CheckedAt:      checkedAt,
		Running:        running,
		ServerTime:     serverTime,
		Privilege:      privilege,
		HasCertbot:     certbotPath != "",
		CertbotVersion: certbotVersion,
		Version:        version,
		Binary:         binary,
	}
	if present {
		capability.State = define.NginxCertCapabilityPresent
	} else {
		// absent 时不保留与 Nginx 相关的无用信息；Running 为 false 是判定前提。
		capability.Running = false
		capability.HasCertbot = false
		capability.CertbotVersion = ""
		capability.Version = ""
	}

	return &NginxCertProbeInfo{
		Capability:     capability,
		Prefix:         extractNginxConfigureFlag(vinfo, "--prefix="),
		ConfPath:       extractNginxConfigureFlag(vinfo, "--conf-path="),
		CertbotPath:    certbotPath,
		CertbotVersion: capability.CertbotVersion,
		NginxVInfo:     vinfo,
	}, nil
}

func parseNginxCertInt(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return n
}

func extractNginxConfigureFlag(vinfo, prefix string) string {
	idx := strings.Index(vinfo, prefix)
	if idx < 0 {
		return ""
	}
	rest := vinfo[idx+len(prefix):]
	// 配置参数通常以空白分隔；去掉包裹引号。
	if sp := strings.IndexAny(rest, " \t"); sp >= 0 {
		rest = rest[:sp]
	}
	rest = strings.Trim(rest, `"'`)
	if rest == "" {
		return ""
	}
	return rest
}

func truncateNginxCertText(text string, limit int) string {
	if limit <= 0 || len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "…"
}
