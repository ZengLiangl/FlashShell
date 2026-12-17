package acmeclient

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"FlashDock/define"
)

type aliDNSProvider struct {
	accessKeyID     string
	accessKeySecret string
	zone            string
	endpoint        string
	client          *http.Client

	mu    sync.Mutex
	zones map[string]string
}

func newAliDNSProvider(config map[string]string, endpoint string, client *http.Client) *aliDNSProvider {
	if strings.TrimSpace(endpoint) == "" {
		endpoint = "https://alidns.aliyuncs.com/"
	}
	if client == nil {
		client = defaultHTTPClient()
	}
	return &aliDNSProvider{
		accessKeyID:     configValue(config, "accessKeyId"),
		accessKeySecret: configValue(config, "accessKeySecret"),
		zone:            normalizeRecordFQDN(configValue(config, "zone")),
		endpoint:        endpoint,
		client:          client,
		zones:           make(map[string]string),
	}
}

func aliPercentEncode(value string) string {
	encoded := url.QueryEscape(value)
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	encoded = strings.ReplaceAll(encoded, "*", "%2A")
	encoded = strings.ReplaceAll(encoded, "%7E", "~")
	return encoded
}

func aliNonce() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func (p *aliDNSProvider) request(ctx context.Context, action string, params map[string]string) ([]byte, error) {
	all := map[string]string{
		"Format":           "JSON",
		"Version":          "2015-01-09",
		"AccessKeyId":      p.accessKeyID,
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureVersion": "1.0",
		"SignatureNonce":   aliNonce(),
		"Timestamp":        time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		"Action":           action,
	}
	for key, value := range params {
		if strings.TrimSpace(value) != "" {
			all[key] = value
		}
	}
	keys := make([]string, 0, len(all))
	for key := range all {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, aliPercentEncode(key)+"="+aliPercentEncode(all[key]))
	}
	canonical := strings.Join(parts, "&")
	stringToSign := "GET&%2F&" + aliPercentEncode(canonical)
	mac := hmac.New(sha1.New, []byte(p.accessKeySecret+"&"))
	_, _ = mac.Write([]byte(stringToSign))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	query := canonical + "&Signature=" + aliPercentEncode(signature)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint+"?"+query, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "FlashShell-ACME/1.0")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var apiErr struct {
		Code    string `json:"Code"`
		Message string `json:"Message"`
	}
	_ = json.Unmarshal(raw, &apiErr)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || apiErr.Code != "" {
		detail := strings.TrimSpace(apiErr.Code + " " + apiErr.Message)
		if detail == "" {
			detail = truncateProviderMessage(string(raw))
		}
		return nil, fmt.Errorf("alidns API HTTP %d: %s", resp.StatusCode, truncateProviderMessage(detail))
	}
	return raw, nil
}

func (p *aliDNSProvider) findZone(ctx context.Context, fqdn string) (string, error) {
	if p.zone != "" {
		if fqdn != p.zone && !strings.HasSuffix(fqdn, "."+p.zone) {
			return "", define.NewNginxCertError(define.NginxCertErrACMEDNS,
				"配置的阿里云 DNS 域名 "+p.zone+" 不覆盖 "+fqdn)
		}
		return p.zone, nil
	}
	fqdn = normalizeRecordFQDN(fqdn)
	p.mu.Lock()
	for zone, id := range p.zones {
		if fqdn == zone || strings.HasSuffix(fqdn, "."+zone) {
			p.mu.Unlock()
			return id, nil
		}
	}
	p.mu.Unlock()
	zoneNames := make([]string, 0)
	for page := 1; page <= 50; page++ {
		raw, err := p.request(ctx, "DescribeDomains", map[string]string{
			"PageNumber": fmt.Sprintf("%d", page),
			"PageSize":   "100",
		})
		if err != nil {
			return "", err
		}
		var resp struct {
			TotalCount int `json:"TotalCount"`
			Domains    struct {
				Domain []struct {
					DomainName string `json:"DomainName"`
				} `json:"Domain"`
			} `json:"Domains"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return "", err
		}
		for _, zone := range resp.Domains.Domain {
			name := normalizeRecordFQDN(zone.DomainName)
			if name != "" {
				zoneNames = append(zoneNames, name)
			}
		}
		if len(resp.Domains.Domain) == 0 || len(zoneNames) >= resp.TotalCount {
			break
		}
	}
	best := ""
	for _, zone := range zoneNames {
		if fqdn == zone || strings.HasSuffix(fqdn, "."+zone) {
			if len(zone) > len(best) {
				best = zone
			}
		}
	}
	if best == "" {
		return "", define.NewNginxCertError(define.NginxCertErrACMEDNS,
			"未在阿里云 DNS 账号中找到 "+fqdn+" 对应的域名，请检查 AccessKey 权限或填写域名（Zone）")
	}
	p.mu.Lock()
	p.zones[best] = best
	p.mu.Unlock()
	return best, nil
}

func (p *aliDNSProvider) AddTXT(ctx context.Context, fqdn, value string) (string, error) {
	if err := validateRecordFQDN(fqdn, value); err != nil {
		return "", err
	}
	fqdn = normalizeRecordFQDN(fqdn)
	zone, err := p.findZone(ctx, fqdn)
	if err != nil {
		return "", err
	}
	rr := ""
	switch {
	case fqdn == zone:
		rr = "@"
	case strings.HasSuffix(fqdn, "."+zone):
		rr = strings.TrimSuffix(fqdn, "."+zone)
	default:
		return "", fmt.Errorf("记录 %s 不在域名 %s 下", fqdn, zone)
	}
	raw, err := p.request(ctx, "AddDomainRecord", map[string]string{
		"DomainName": zone,
		"RR":         rr,
		"Type":       "TXT",
		"Value":      value,
		"TTL":        "600",
	})
	if err != nil {
		return "", err
	}
	var resp struct {
		RecordID string `json:"RecordId"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", err
	}
	if resp.RecordID == "" {
		return "", fmt.Errorf("alidns 未返回记录 ID")
	}
	return resp.RecordID, nil
}

func (p *aliDNSProvider) DeleteTXT(ctx context.Context, fqdn, recordID string) error {
	_ = fqdn
	_, err := p.request(ctx, "DeleteDomainRecord", map[string]string{"RecordId": recordID})
	return err
}
