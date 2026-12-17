package machine

import (
	"errors"
	"path"
	"strings"

	"FlashDock/acmeclient"
	"FlashDock/define"
)

// NginxCertACMEDomains 返回本地 ACME 可以用 DNS-01 签发的域名。
// 与 certbot HTTP-01 接管不同，DNS-01 支持单个前导通配符；IP 地址不在当前最小实现范围。
func NginxCertACMEDomains(item define.NginxCertItem) ([]string, string) {
	candidates := item.Domains
	if len(candidates) == 0 {
		candidates = item.ServerNames
	}
	if len(candidates) == 0 {
		return nil, "证书没有可用的 DNS 域名"
	}
	domains, err := acmeclient.NormalizeDomains(candidates)
	if err != nil {
		var certErr *define.NginxCertError
		if errors.As(err, &certErr) && certErr != nil && certErr.Message != "" {
			return nil, certErr.Message
		}
		return nil, err.Error()
	}
	return domains, ""
}

// NginxCertACMEHTTPDomains 返回本地 ACME 可以用 HTTP-01（免 DNS 服务商）签发的域名。
// HTTP-01 不支持通配符域名（*.example.com）。
func NginxCertACMEHTTPDomains(item define.NginxCertItem) ([]string, string) {
	domains, reason := NginxCertACMEDomains(item)
	if reason != "" {
		return nil, reason
	}
	for _, d := range domains {
		if strings.HasPrefix(d, "*.") {
			return nil, "HTTP-01 不支持通配符域名（" + d + "），请使用 DNS-01"
		}
	}
	return domains, ""
}

func isACMEIssuableState(item define.NginxCertItem) (bool, string) {
	if isReadableNginxCertItemState(item.State) {
		return true, ""
	}
	// 允许对证书文件尚不存在/不可读但 Nginx server_name 明确的条目执行首次签发并写入。
	if item.State == define.NginxCertStateUnreadable && len(item.ServerNames) > 0 {
		return true, ""
	}
	if item.Reason != "" {
		return false, item.Reason
	}
	return false, "当前证书状态不支持自动签发"
}

func canIssueNginxCertACMEBase(item define.NginxCertItem, probe *NginxCertProbeInfo, keyPathUsage map[string]int) (bool, string) {
	if item.Renewable {
		return false, "证书已由续期后端管理"
	}
	if ok, reason := isACMEIssuableState(item); !ok {
		return false, reason
	}
	if probe == nil || probe.Capability.State != define.NginxCertCapabilityPresent {
		return false, "未检测到 Nginx"
	}
	if !probe.Capability.Running {
		return false, "Nginx 未运行，无法完成证书部署与 reload"
	}
	if probe.Capability.Privilege != "root" && probe.Capability.Privilege != "sudo" {
		return false, "需要 root 或免密 sudo 权限才能部署并 reload Nginx"
	}
	if !isSafeNginxCertFilePath(item.CertPath) || !isSafeNginxCertFilePath(item.KeyPath) {
		return false, "未解析到可用的证书或私钥绝对路径"
	}
	if path.Clean(item.CertPath) == path.Clean(item.KeyPath) {
		return false, "证书路径与私钥路径相同，无法安全部署"
	}
	if nginxCertPathUnderLetsEncrypt(item.CertPath) || nginxCertPathUnderLetsEncrypt(item.KeyPath) {
		return false, "证书路径位于 /etc/letsencrypt 下，无法用本地 ACME 原地部署"
	}
	if count := keyPathUsage[path.Clean(item.KeyPath)]; count > 1 {
		return false, "私钥路径被多张证书共用，自动部署可能影响其他证书"
	}
	return true, ""
}

// CanIssueNginxCertACME 判断一张尚未被续期后端管理的证书是否能由本地 ACME + DNS-01
// 签发并部署到现有 Nginx 路径。该判断不需要主机安装任何 ACME 工具。
func CanIssueNginxCertACME(item define.NginxCertItem, probe *NginxCertProbeInfo, keyPathUsage map[string]int, hasProvider bool) (bool, string) {
	if ok, reason := canIssueNginxCertACMEBase(item, probe, keyPathUsage); !ok {
		return false, reason
	}
	if !hasProvider {
		return false, "未配置本地 ACME DNS 服务商"
	}
	if _, reason := NginxCertACMEDomains(item); reason != "" {
		return false, reason
	}
	return true, ""
}

// CanIssueNginxCertACMEHTTP 判断证书是否能通过本地 ACME + HTTP-01（免 DNS 服务商、免主机 certbot）
// 签发并部署到现有 Nginx 路径。
func CanIssueNginxCertACMEHTTP(item define.NginxCertItem, probe *NginxCertProbeInfo, keyPathUsage map[string]int) (bool, string) {
	if ok, reason := canIssueNginxCertACMEBase(item, probe, keyPathUsage); !ok {
		return false, reason
	}
	if _, reason := NginxCertACMEHTTPDomains(item); reason != "" {
		return false, reason
	}
	return true, ""
}

// NginxCertACMEDeployPaths 生成本地 ACME 部署的备份路径。
func NginxCertACMEDeployPaths(certPath, keyPath, stamp string) (backupCertPath, backupKeyPath string) {
	return certPath + ".flashshell-backup-" + stamp, keyPath + ".flashshell-backup-" + stamp
}

// sanitizeNginxCertACMEProviderType 规范化 DNS 服务商类型（界面/状态使用小写）。
func sanitizeNginxCertACMEProviderType(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}
