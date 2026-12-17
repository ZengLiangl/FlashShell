package acmeclient

import (
	"bytes"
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

type cloudflareProvider struct {
	apiToken string
	zoneID   string
	baseURL  string
	client   *http.Client

	mu    sync.Mutex
	zones map[string]string // zone name -> id
}

func newCloudflareProvider(config map[string]string, baseURL string, client *http.Client) *cloudflareProvider {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.cloudflare.com/client/v4"
	}
	if client == nil {
		client = defaultHTTPClient()
	}
	return &cloudflareProvider{
		apiToken: configValue(config, "apiToken"),
		zoneID:   configValue(config, "zoneId"),
		baseURL:  strings.TrimRight(baseURL, "/"),
		client:   client,
		zones:    make(map[string]string),
	}
}

type cloudflareEnvelope struct {
	Success bool            `json:"success"`
	Errors  []cloudflareErr `json:"errors"`
	Result  json.RawMessage `json:"result"`
}

type cloudflareErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (p *cloudflareProvider) request(ctx context.Context, method, path string, payload any) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(encoded)
	}
	fullURL := p.baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.apiToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "FlashShell-ACME/1.0")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var env cloudflareEnvelope
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !env.Success {
		messages := make([]string, 0, len(env.Errors))
		for _, item := range env.Errors {
			if item.Message != "" {
				messages = append(messages, fmt.Sprintf("%d: %s", item.Code, item.Message))
			}
		}
		if len(messages) == 0 {
			messages = append(messages, strings.TrimSpace(string(raw)))
		}
		return nil, fmt.Errorf("cloudflare API HTTP %d: %s", resp.StatusCode, truncateProviderMessage(strings.Join(messages, "; ")))
	}
	return raw, nil
}

func truncateProviderMessage(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > 512 {
		return text[:512] + "…"
	}
	return text
}

func (p *cloudflareProvider) findZone(ctx context.Context, fqdn string) (string, error) {
	if p.zoneID != "" {
		return p.zoneID, nil
	}
	fqdn = normalizeRecordFQDN(fqdn)
	labels := strings.Split(fqdn, ".")
	for i := 0; i < len(labels)-1; i++ {
		if strings.HasPrefix(labels[i], "_") {
			continue
		}
		candidate := strings.Join(labels[i:], ".")
		p.mu.Lock()
		cached := p.zones[candidate]
		p.mu.Unlock()
		if cached != "" {
			return cached, nil
		}
		path := "/zones?name=" + url.QueryEscape(candidate)
		raw, err := p.request(ctx, http.MethodGet, path, nil)
		if err != nil {
			return "", err
		}
		var env cloudflareEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			return "", err
		}
		var zones []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := json.Unmarshal(env.Result, &zones); err != nil {
			return "", err
		}
		if len(zones) > 0 && zones[0].ID != "" {
			zoneName := normalizeRecordFQDN(zones[0].Name)
			if zoneName == "" {
				zoneName = candidate
			}
			p.mu.Lock()
			p.zones[zoneName] = zones[0].ID
			p.mu.Unlock()
			return zones[0].ID, nil
		}
	}
	return "", define.NewNginxCertError(define.NginxCertErrACMEDNS,
		"未在 Cloudflare 账号中找到 "+fqdn+" 对应的域名，请检查 API Token 权限或填写 Zone ID")
}

func (p *cloudflareProvider) AddTXT(ctx context.Context, fqdn, value string) (string, error) {
	if err := validateRecordFQDN(fqdn, value); err != nil {
		return "", err
	}
	fqdn = normalizeRecordFQDN(fqdn)
	zoneID, err := p.findZone(ctx, fqdn)
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"type":    "TXT",
		"name":    fqdn,
		"content": value,
		"ttl":     120,
	}
	raw, err := p.request(ctx, http.MethodPost, "/zones/"+url.PathEscape(zoneID)+"/dns_records", body)
	if err != nil {
		return "", err
	}
	var env cloudflareEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", err
	}
	var record struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(env.Result, &record); err != nil {
		return "", err
	}
	if record.ID == "" {
		return "", fmt.Errorf("cloudflare 未返回记录 ID")
	}
	return zoneID + "|" + record.ID, nil
}

func (p *cloudflareProvider) DeleteTXT(ctx context.Context, fqdn, recordID string) error {
	_ = fqdn
	parts := strings.SplitN(recordID, "|", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return fmt.Errorf("cloudflare 记录 ID 无效")
	}
	_, err := p.request(ctx, http.MethodDelete, "/zones/"+url.PathEscape(parts[0])+"/dns_records/"+url.PathEscape(parts[1]), nil)
	return err
}
