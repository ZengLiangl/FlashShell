package machine

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math"
	"net"
	"path"
	"strings"
	"time"

	"FlashDock/define"
)

// ParsedNginxCert 从 PEM 叶子证书中解析出的公开元数据。
type ParsedNginxCert struct {
	Domains     []string
	Issuer      string
	Serial      string
	Fingerprint string
	NotBefore   int64
	NotAfter    int64
}

// NginxCertID 生成证书记录 ID：sha256(规范化证书路径)。
// 路径使用 Nginx 配置中的逻辑绝对路径（不是 readlink -f 后的 archive 路径），
// 这样 certbot 续期切换 live 符号链接后 ID 仍然稳定。
func NginxCertID(certPath string) string {
	normalized := normalizeNginxCertPath(certPath)
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

func normalizeNginxCertPath(certPath string) string {
	certPath = strings.TrimSpace(certPath)
	if certPath == "" {
		return ""
	}
	if strings.HasPrefix(certPath, "/") {
		return path.Clean(certPath)
	}
	return path.Clean(certPath)
}

// ParseNginxCertLeafPEM 解析 PEM 中的第一个 CERTIFICATE 块（fullchain 的首块为叶子证书）。
func ParseNginxCertLeafPEM(data []byte) (*ParsedNginxCert, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("证书内容为空")
	}
	rest := data
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return nil, fmt.Errorf("未找到 CERTIFICATE PEM 块")
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("x509 解析失败: %w", err)
		}
		domains := make([]string, 0, len(cert.DNSNames)+len(cert.IPAddresses))
		seen := make(map[string]struct{})
		add := func(value string) {
			value = strings.TrimSpace(value)
			if value == "" {
				return
			}
			if _, ok := seen[value]; ok {
				return
			}
			seen[value] = struct{}{}
			domains = append(domains, value)
		}
		for _, name := range cert.DNSNames {
			add(normalizeNginxCertDNSName(name))
		}
		for _, ip := range cert.IPAddresses {
			if ip == nil {
				continue
			}
			add(normalizeNginxCertIP(ip))
		}
		fp := sha256.Sum256(cert.Raw)
		return &ParsedNginxCert{
			Domains:     domains,
			Issuer:      cert.Issuer.String(),
			Serial:      fmt.Sprintf("%x", cert.SerialNumber),
			Fingerprint: hex.EncodeToString(fp[:]),
			NotBefore:   cert.NotBefore.Unix(),
			NotAfter:    cert.NotAfter.Unix(),
		}, nil
	}
}

func normalizeNginxCertDNSName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimSuffix(name, ".")
	return strings.ToLower(name)
}

func normalizeNginxCertIP(ip net.IP) string {
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

// ParseNginxCertLeafFingerprint 读取叶子证书 SAN/指纹（用于续期后校验）。
func ParseNginxCertLeafFingerprint(data []byte) (string, error) {
	parsed, err := ParseNginxCertLeafPEM(data)
	if err != nil {
		return "", err
	}
	if parsed.Fingerprint == "" {
		return "", fmt.Errorf("证书指纹为空")
	}
	return parsed.Fingerprint, nil
}

// ApplyNginxCertLifetime 按 nginx-ui 的阈值 + 短生命周期半衰期规则计算到期状态。
//
//	validity := NotAfter - NotBefore
//	validity <= 0 或阈值 <= 0 时无法判定，状态 unknown（不自动选中）。
//	短生命周期（有效期 <= 10 天）或有效期 <= 阈值：renewAt = NotBefore + validity/2。
//	其他：renewAt = NotAfter - 阈值。
//
// 所有时间使用服务器时间（serverNow），不读取本机时钟。
func ApplyNginxCertLifetime(item *define.NginxCertItem, serverNow int64, thresholdDays int) {
	if item == nil {
		return
	}
	if thresholdDays <= 0 {
		// 与 nginx-ui lifetime policy 一致：阈值无效时无法判定，不自动选中。
		item.RenewAt = 0
		item.State = define.NginxCertStateUnknown
		return
	}
	threshold := int64(thresholdDays) * 24 * 60 * 60
	if item.NotBefore <= 0 || item.NotAfter <= 0 {
		item.RenewAt = 0
		item.State = define.NginxCertStateUnknown
		return
	}
	item.DaysLeft = int(floorDivInt64(item.NotAfter-serverNow, 24*60*60))
	validity := item.NotAfter - item.NotBefore
	if validity <= 0 || threshold <= 0 {
		item.RenewAt = 0
		item.State = define.NginxCertStateUnknown
		return
	}
	shortLived := int64(define.NginxCertShortLivedMaxDays) * 24 * 60 * 60
	var renewAt int64
	if validity <= shortLived || validity <= threshold {
		renewAt = item.NotBefore + validity/2
	} else {
		renewAt = item.NotAfter - threshold
	}
	item.RenewAt = renewAt
	switch {
	case serverNow >= item.NotAfter:
		item.State = define.NginxCertStateExpired
	case serverNow >= renewAt:
		item.State = define.NginxCertStateExpiring
	default:
		item.State = define.NginxCertStateValid
	}
}

func floorDivInt64(a, b int64) int64 {
	if b <= 0 {
		return 0
	}
	q := a / b
	r := a % b
	if r != 0 && ((r < 0) != (b < 0)) {
		q--
	}
	return q
}

// NginxCertDaysLeftForDisplay 仅用于测试/文案验证的辅助函数。
func NginxCertDaysLeftForDisplay(notAfter, serverNow int64) int {
	return int(math.Floor(float64(notAfter-serverNow) / 86400))
}

// NginxCertCoolingDown 判断失败冷却：仅在最近一次尝试为失败且 12 小时内时返回 true。
// serverNow 使用服务器时间；lastAttemptAt 为未来（时钟回拨）时也按冷却处理。
func NginxCertCoolingDown(lastAttemptAt int64, lastAttemptError string, serverNow int64) bool {
	if lastAttemptAt <= 0 || strings.TrimSpace(lastAttemptError) == "" {
		return false
	}
	cooldown := int64(define.NginxCertFailureCooldownHours) * 60 * 60
	if serverNow < lastAttemptAt {
		return true
	}
	return serverNow-lastAttemptAt < cooldown
}

// FormatNginxCertUnixDate 用于错误/测试的日期辅助（UTC，YYYY-MM-DD）。
func FormatNginxCertUnixDate(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(unix, 0).UTC().Format("2006-01-02")
}
