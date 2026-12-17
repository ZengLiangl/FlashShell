package machine

import (
	"strings"
	"testing"

	"FlashDock/define"
)

func TestCanIssueNginxCertACME(t *testing.T) {
	probe := &NginxCertProbeInfo{
		Capability: define.NginxCertCapability{
			State:      define.NginxCertCapabilityPresent,
			Running:    true,
			Privilege:  "root",
			HasCertbot: false, // 明确验证远端零依赖（无 certbot）
		},
	}
	item := define.NginxCertItem{
		ID:       "cert-1",
		CertPath: "/etc/nginx/ssl/site.fullchain.pem",
		KeyPath:  "/etc/nginx/ssl/site.key",
		Domains:  []string{"example.com", "*.example.com"},
		State:    define.NginxCertStateExpiring,
	}
	usage := map[string]int{"/etc/nginx/ssl/site.key": 1}

	ok, reason := CanIssueNginxCertACME(item, probe, usage, true)
	if !ok || reason != "" {
		t.Fatalf("expected CanIssueNginxCertACME=true, got ok=%v reason=%q", ok, reason)
	}

	if ok, reason := CanIssueNginxCertACME(item, probe, usage, false); ok || !strings.Contains(reason, "DNS 服务商") {
		t.Fatalf("expected missing provider reason, got ok=%v reason=%q", ok, reason)
	}

	leItem := item
	leItem.CertPath = "/etc/letsencrypt/live/example.com/fullchain.pem"
	if ok, _ := CanIssueNginxCertACME(leItem, probe, usage, true); ok {
		t.Fatalf("expected /etc/letsencrypt path to be rejected")
	}

	sharedUsage := map[string]int{"/etc/nginx/ssl/site.key": 2}
	if ok, _ := CanIssueNginxCertACME(item, probe, sharedUsage, true); ok {
		t.Fatalf("expected shared key path to be rejected")
	}

	ipItem := item
	ipItem.Domains = []string{"203.0.113.10"}
	if ok, _ := CanIssueNginxCertACME(ipItem, probe, usage, true); ok {
		t.Fatalf("expected IP-only cert to be rejected for DNS-01")
	}
}

func TestBuildNginxCertACMECertDeployAndRollbackScripts(t *testing.T) {
	script, err := BuildNginxCertACMECertDeployScript(
		"/etc/nginx/ssl/a.crt",
		"/etc/nginx/ssl/a.key",
		"/etc/nginx/ssl/a.crt.flashshell-backup-1",
		"/etc/nginx/ssl/a.key.flashshell-backup-1",
		[]byte("CERT-PEM"),
		[]byte("KEY-PEM"),
		"sudo",
	)
	if err != nil {
		t.Fatalf("BuildNginxCertACMECertDeployScript: %v", err)
	}
	if !strings.Contains(script, "use_sudo=1") || !strings.Contains(script, "__FS_ACME_DEPLOY_OK__") {
		t.Fatalf("unexpected deploy script: %s", script)
	}

	rb, err := BuildNginxCertACMERollbackScript(
		"/etc/nginx/ssl/a.crt",
		"/etc/nginx/ssl/a.key",
		"/etc/nginx/ssl/a.crt.flashshell-backup-1",
		"/etc/nginx/ssl/a.key.flashshell-backup-1",
		"root",
	)
	if err != nil {
		t.Fatalf("BuildNginxCertACMERollbackScript: %v", err)
	}
	if !strings.Contains(rb, "use_sudo=0") || !strings.Contains(rb, "__FS_ACME_ROLLBACK_OK__") {
		t.Fatalf("unexpected rollback script: %s", rb)
	}

	if _, err := BuildNginxCertACMECertDeployScript("relative.crt", "/etc/nginx/a.key", "/a", "/b", []byte("c"), []byte("k"), "root"); err == nil {
		t.Fatalf("expected relative path rejection")
	}
}

func TestCanIssueNginxCertACMEHTTPAndUnreadable(t *testing.T) {
	probe := &NginxCertProbeInfo{
		Capability: define.NginxCertCapability{
			State:      define.NginxCertCapabilityPresent,
			Running:    true,
			Privilege:  "root",
			HasCertbot: false,
		},
	}
	usage := map[string]int{"/usr/local/nginx/cert/2026/t.example.com.key": 1}

	// 证书文件不存在（unreadable），但 server_name 明确：允许 HTTP-01 首次签发。
	missingItem := define.NginxCertItem{
		ID:          "cert-missing",
		CertPath:    "/usr/local/nginx/cert/2026/t.example.com.pem",
		KeyPath:     "/usr/local/nginx/cert/2026/t.example.com.key",
		ServerNames: []string{"t.example.com"},
		State:       define.NginxCertStateUnreadable,
		Reason:      "证书文件不可读或不存在",
	}
	if ok, reason := CanIssueNginxCertACMEHTTP(missingItem, probe, usage); !ok {
		t.Fatalf("expected missing cert with server_name to allow HTTP-01, got reason=%q", reason)
	}

	// 通配符域名不支持 HTTP-01。
	wildcardItem := missingItem
	wildcardItem.ServerNames = []string{"*.example.com"}
	if ok, _ := CanIssueNginxCertACMEHTTP(wildcardItem, probe, usage); ok {
		t.Fatalf("expected wildcard to be rejected for HTTP-01")
	}
}

func TestInjectNginxHTTP01Challenge(t *testing.T) {
	// 场景 1：已有 80 端口 server 且含 rewrite 301（模拟 43.242.200.48）
	conf := `http {
    server {
        listen 80;
        server_name aliangv.com;
        rewrite ^(.*) https://$server_name$1 permanent;
    }
}`
	out, err := InjectNginxHTTP01Challenge(conf, "aliangv.com", "tok_123", "tok_123.thumb_456")
	if err != nil {
		t.Fatalf("InjectNginxHTTP01Challenge: %v", err)
	}
	idxRule := strings.Index(out, `if ($uri = "/.well-known/acme-challenge/tok_123") { return 200 "tok_123.thumb_456"; }`)
	idxRewrite := strings.Index(out, "rewrite ^(.*)")
	if idxRule < 0 || idxRewrite < 0 || idxRule >= idxRewrite {
		t.Fatalf("expected HTTP-01 rule before rewrite, got:\n%s", out)
	}

	// 场景 2：没有 80 端口 server，自动在 http 块顶部插入临时 server 块
	httpsOnly := `http {
    server {
        listen 443 ssl;
        server_name onlyhttps.example.com;
    }
}`
	out2, err := InjectNginxHTTP01Challenge(httpsOnly, "onlyhttps.example.com", "tok_abc", "tok_abc.thumb")
	if err != nil {
		t.Fatalf("InjectNginxHTTP01Challenge fallback: %v", err)
	}
	if !strings.Contains(out2, "listen 80;") || !strings.Contains(out2, "server_name onlyhttps.example.com;") {
		t.Fatalf("expected fallback port-80 server block, got:\n%s", out2)
	}
}
