package acmeclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"FlashDock/define"
)

// TXTLookupFunc 查询一个域名的 TXT 记录。测试或受限网络可注入替代实现。
type TXTLookupFunc func(ctx context.Context, fqdn string) ([]string, error)

var dohEndpoints = []struct {
	url           string
	acceptDNSJSON bool
}{
	{"https://dns.alidns.com/resolve", false},
	{"https://cloudflare-dns.com/dns-query", true},
	{"https://dns.google/resolve", false},
}

// DefaultTXTLookup 优先用公共 DoH 查询 TXT，失败时回退到系统 resolver。
// 使用 DoH 是为了绕开本地 DNS 对负缓存的延迟，尽快确认新记录已传播。
func DefaultTXTLookup(ctx context.Context, fqdn string) ([]string, error) {
	fqdn = normalizeRecordFQDN(fqdn)
	if fqdn == "" {
		return nil, fmt.Errorf("TXT 查询域名为空")
	}
	client := &http.Client{Timeout: 8 * time.Second}
	var lastErr error
	reachable := false
	for _, endpoint := range dohEndpoints {
		values, err := lookupTXTDoH(ctx, client, endpoint.url, endpoint.acceptDNSJSON, fqdn)
		if err != nil {
			lastErr = err
			continue
		}
		reachable = true
		if len(values) > 0 {
			return values, nil
		}
	}
	if !reachable {
		values, err := net.DefaultResolver.LookupTXT(ctx, fqdn)
		if err == nil {
			return values, nil
		}
		if lastErr == nil {
			lastErr = err
		}
	}
	if reachable {
		return []string{}, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("无法查询 TXT 记录")
	}
	return nil, lastErr
}

func lookupTXTDoH(ctx context.Context, client *http.Client, endpoint string, acceptDNSJSON bool, fqdn string) ([]string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	query := u.Query()
	query.Set("name", fqdn)
	query.Set("type", "TXT")
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	if acceptDNSJSON {
		req.Header.Set("Accept", "application/dns-json")
	}
	req.Header.Set("User-Agent", "FlashShell-ACME/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("DoH HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Status int `json:"Status"`
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	values := make([]string, 0, len(parsed.Answer))
	for _, answer := range parsed.Answer {
		if answer.Type != 16 {
			continue
		}
		value := strings.TrimSpace(answer.Data)
		value = strings.Trim(value, `"`)
		if value != "" {
			values = append(values, value)
		}
	}
	return values, nil
}

// waitForTXTRecords 等待所有期望的 TXT 值都能从 DNS 查询到。
func waitForTXTRecords(ctx context.Context, expected map[string][]string, lookup TXTLookupFunc, interval, timeout time.Duration) error {
	if len(expected) == 0 {
		return nil
	}
	if lookup == nil {
		lookup = DefaultTXTLookup
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	deadlineCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		allFound := true
		missing := make([]string, 0)
		names := make([]string, 0, len(expected))
		for name := range expected {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			values, err := lookup(deadlineCtx, name)
			if err != nil {
				allFound = false
				missing = append(missing, name+"（查询失败）")
				continue
			}
			have := make(map[string]bool, len(values))
			for _, value := range values {
				have[strings.Trim(value, `"`)] = true
			}
			for _, value := range expected[name] {
				if !have[value] {
					allFound = false
					missing = append(missing, name)
					break
				}
			}
		}
		if allFound {
			return nil
		}
		timer := time.NewTimer(interval)
		select {
		case <-deadlineCtx.Done():
			timer.Stop()
			if deadlineCtx.Err() == context.DeadlineExceeded {
				return define.NewNginxCertError(define.NginxCertErrACMEDNS,
					"等待 DNS-01 TXT 记录生效超时: "+strings.Join(dedupeStrings(missing), ", "))
			}
			return deadlineCtx.Err()
		case <-timer.C:
		}
	}
}

func dedupeStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}
