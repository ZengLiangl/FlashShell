package acmeclient

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"FlashDock/define"
)

// DNSProvider 是 DNS-01 的最小接口：添加一条 TXT 记录并返回清理所需 ID。
type DNSProvider interface {
	AddTXT(ctx context.Context, fqdn, value string) (recordID string, err error)
	DeleteTXT(ctx context.Context, fqdn, recordID string) error
}

// HTTP01Responder 是 HTTP-01 的最小接口：放置 /.well-known/acme-challenge/<token> 响应并在验证后清理。
type HTTP01Responder interface {
	Present(ctx context.Context, domain, token, keyAuth string) error
	CleanUp(ctx context.Context, domain, token string) error
}

const (
	ProviderCloudflare = define.NginxCertDNSProviderCloudflare
	ProviderAliDNS     = define.NginxCertDNSProviderAliDNS
	ProviderDNSPod     = define.NginxCertDNSProviderDNSPod
)

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second}
}

func configValue(config map[string]string, key string) string {
	if config == nil {
		return ""
	}
	return strings.TrimSpace(config[key])
}

// ValidateProviderConfig 校验服务商配置的必要字段，不发起网络请求。
func ValidateProviderConfig(providerType string, config map[string]string) error {
	switch strings.ToLower(strings.TrimSpace(providerType)) {
	case ProviderCloudflare:
		if configValue(config, "apiToken") == "" {
			return define.NewNginxCertError(define.NginxCertErrACMEProviderBad, "Cloudflare 需要 API Token")
		}
	case ProviderAliDNS:
		if configValue(config, "accessKeyId") == "" || configValue(config, "accessKeySecret") == "" {
			return define.NewNginxCertError(define.NginxCertErrACMEProviderBad, "阿里云 DNS 需要 AccessKey ID 和 AccessKey Secret")
		}
	case ProviderDNSPod:
		if configValue(config, "apiId") == "" || configValue(config, "apiToken") == "" {
			return define.NewNginxCertError(define.NginxCertErrACMEProviderBad, "DNSPod 需要 API ID 和 API Token")
		}
	default:
		return define.NewNginxCertError(define.NginxCertErrACMEProviderBad, "不支持的 DNS 服务商类型: "+providerType)
	}
	return nil
}

// NewDNSProvider 按保存的配置构造服务商客户端；配置中的密钥只留在内存中。
func NewDNSProvider(providerType string, config map[string]string) (DNSProvider, error) {
	if err := ValidateProviderConfig(providerType, config); err != nil {
		return nil, err
	}
	switch strings.ToLower(strings.TrimSpace(providerType)) {
	case ProviderCloudflare:
		return newCloudflareProvider(config, "https://api.cloudflare.com/client/v4", defaultHTTPClient()), nil
	case ProviderAliDNS:
		return newAliDNSProvider(config, "https://alidns.aliyuncs.com/", defaultHTTPClient()), nil
	case ProviderDNSPod:
		return newDNSPodProvider(config, "https://dnsapi.cn/", defaultHTTPClient()), nil
	default:
		return nil, define.NewNginxCertError(define.NginxCertErrACMEProviderBad, "不支持的 DNS 服务商类型")
	}
}

func normalizeRecordFQDN(fqdn string) string {
	fqdn = strings.ToLower(strings.TrimSpace(fqdn))
	fqdn = strings.TrimSuffix(fqdn, ".")
	if fqdn == "" {
		return ""
	}
	return fqdn
}

func validateRecordFQDN(fqdn, value string) error {
	fqdn = normalizeRecordFQDN(fqdn)
	if fqdn == "" || strings.ContainsAny(fqdn, " \t\r\n") || len(fqdn) > 260 {
		return define.NewNginxCertError(define.NginxCertErrACMEDNS, "DNS-01 记录名无效")
	}
	if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n") || len(value) > 1024 {
		return define.NewNginxCertError(define.NginxCertErrACMEDNS, "DNS-01 记录值无效")
	}
	return nil
}

func dnsProviderError(provider string, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(*define.NginxCertError); ok {
		return err
	}
	return define.NewNginxCertError(define.NginxCertErrACMEDNS, fmt.Sprintf("%s DNS-01 操作失败: %v", provider, err))
}
