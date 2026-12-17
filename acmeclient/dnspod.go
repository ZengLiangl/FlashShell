package acmeclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"FlashDock/define"
)

type dnspodProvider struct {
	apiID    string
	apiToken string
	zone     string
	endpoint string
	client   *http.Client

	mu    sync.Mutex
	zones map[string]string // zone name -> domain id
}

func newDNSPodProvider(config map[string]string, endpoint string, client *http.Client) *dnspodProvider {
	if strings.TrimSpace(endpoint) == "" {
		endpoint = "https://dnsapi.cn/"
	}
	if client == nil {
		client = defaultHTTPClient()
	}
	if !strings.HasSuffix(endpoint, "/") {
		endpoint += "/"
	}
	return &dnspodProvider{
		apiID:    configValue(config, "apiId"),
		apiToken: configValue(config, "apiToken"),
		zone:     normalizeRecordFQDN(configValue(config, "zone")),
		endpoint: endpoint,
		client:   client,
		zones:    make(map[string]string),
	}
}

type dnspodString string

func (s *dnspodString) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "null" {
		*s = ""
		return nil
	}
	if strings.HasPrefix(text, `"`) {
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = dnspodString(v)
		return nil
	}
	*s = dnspodString(strings.Trim(text, `"`))
	return nil
}

type dnspodResponse struct {
	Status struct {
		Code    dnspodString `json:"code"`
		Message string       `json:"message"`
	} `json:"status"`
	Domains []struct {
		ID   dnspodString `json:"id"`
		Name string       `json:"name"`
	} `json:"domains"`
	Info struct {
		DomainTotal int `json:"domain_total"`
	} `json:"info"`
	Record struct {
		ID dnspodString `json:"id"`
	} `json:"record"`
}

func (p *dnspodProvider) request(ctx context.Context, action string, params map[string]string) (*dnspodResponse, error) {
	values := url.Values{}
	values.Set("login_token", p.apiID+","+p.apiToken)
	values.Set("format", "json")
	values.Set("lang", "cn")
	for key, value := range params {
		if value != "" {
			values.Set(key, value)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint+action, strings.NewReader(values.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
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
	var out dnspodResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("dnspod 响应无法解析: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || string(out.Status.Code) != "1" {
		message := strings.TrimSpace(out.Status.Message)
		if message == "" {
			message = truncateProviderMessage(string(raw))
		}
		return nil, fmt.Errorf("dnspod API HTTP %d: %s", resp.StatusCode, truncateProviderMessage(message))
	}
	return &out, nil
}

func (p *dnspodProvider) findZone(ctx context.Context, fqdn string) (zoneName, domainID string, err error) {
	if p.zone != "" {
		p.mu.Lock()
		id := p.zones[p.zone]
		p.mu.Unlock()
		if id != "" {
			return p.zone, id, nil
		}
	}
	all := make([]struct {
		ID   string
		Name string
	}, 0)
	for page := 0; page < 10; page++ {
		resp, reqErr := p.request(ctx, "Domain.List", map[string]string{
			"offset": fmt.Sprintf("%d", page*3000),
			"length": "3000",
		})
		if reqErr != nil {
			return "", "", reqErr
		}
		for _, domain := range resp.Domains {
			name := normalizeRecordFQDN(domain.Name)
			id := string(domain.ID)
			if name != "" && id != "" {
				all = append(all, struct {
					ID   string
					Name string
				}{ID: id, Name: name})
			}
		}
		if len(resp.Domains) == 0 || len(all) >= resp.Info.DomainTotal || resp.Info.DomainTotal == 0 {
			break
		}
	}
	bestName, bestID := "", ""
	for _, domain := range all {
		if p.zone != "" && domain.Name != p.zone {
			continue
		}
		if fqdn == domain.Name || strings.HasSuffix(fqdn, "."+domain.Name) {
			if len(domain.Name) > len(bestName) {
				bestName, bestID = domain.Name, domain.ID
			}
		}
	}
	if bestName == "" {
		return "", "", define.NewNginxCertError(define.NginxCertErrACMEDNS,
			"未在 DNSPod 账号中找到 "+fqdn+" 对应的域名，请检查 API ID/Token 或填写域名（Zone）")
	}
	p.mu.Lock()
	p.zones[bestName] = bestID
	p.mu.Unlock()
	return bestName, bestID, nil
}

func (p *dnspodProvider) AddTXT(ctx context.Context, fqdn, value string) (string, error) {
	if err := validateRecordFQDN(fqdn, value); err != nil {
		return "", err
	}
	fqdn = normalizeRecordFQDN(fqdn)
	zone, zoneID, err := p.findZone(ctx, fqdn)
	if err != nil {
		return "", err
	}
	sub := ""
	switch {
	case fqdn == zone:
		sub = "@"
	case strings.HasSuffix(fqdn, "."+zone):
		sub = strings.TrimSuffix(fqdn, "."+zone)
	default:
		return "", fmt.Errorf("记录 %s 不在域名 %s 下", fqdn, zone)
	}
	resp, err := p.request(ctx, "Record.Create", map[string]string{
		"domain_id":   zoneID,
		"sub_domain":  sub,
		"record_type": "TXT",
		"record_line": "默认",
		"value":       value,
		"ttl":         "600",
	})
	if err != nil {
		return "", err
	}
	recordID := string(resp.Record.ID)
	if recordID == "" {
		return "", fmt.Errorf("dnspod 未返回记录 ID")
	}
	return zoneID + "|" + recordID, nil
}

func (p *dnspodProvider) DeleteTXT(ctx context.Context, fqdn, recordID string) error {
	_ = fqdn
	parts := strings.SplitN(recordID, "|", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("dnspod 记录 ID 无效")
	}
	_, err := p.request(ctx, "Record.Remove", map[string]string{
		"domain_id": parts[0],
		"record_id": parts[1],
	})
	return err
}
