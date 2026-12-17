package machine

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"FlashDock/define"
)

func nginxCertTestPEM(t *testing.T, notBefore, notAfter time.Time, dnsNames []string, ips []string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(0x1234),
		Subject:               pkix.Name{CommonName: "example.com"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		DNSNames:              dnsNames,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		BasicConstraintsValid: true,
	}
	for _, raw := range ips {
		if ip := net.ParseIP(raw); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func nginxCertTestFrame(kind string, idx int, path, canonical, errText string, data []byte) string {
	var b strings.Builder
	fmt.Fprintf(&b, "__FS_NGINX_FILE__ %s %d\n", kind, idx)
	fmt.Fprintf(&b, "path=%s\n", path)
	fmt.Fprintf(&b, "canonical=%s\n", canonical)
	fmt.Fprintf(&b, "size=%d\n", len(data))
	fmt.Fprintf(&b, "data_size=%d\n", len(data))
	b.WriteString("truncated=0\n")
	fmt.Fprintf(&b, "error=%s\n", errText)
	b.WriteString("__FS_NGINX_DATA__\n")
	b.Write(data)
	b.WriteString("\n__FS_NGINX_FILE_END__\n")
	return b.String()
}

type nginxCertScriptedRunner struct {
	outputs []string
	calls   []string
}

func (r *nginxCertScriptedRunner) Run(_ context.Context, script string, _ int) ([]byte, int, bool, error) {
	r.calls = append(r.calls, script)
	idx := len(r.calls) - 1
	if idx >= len(r.outputs) {
		return []byte("unexpected call"), 1, false, nil
	}
	return []byte(r.outputs[idx]), 0, false, nil
}

func TestNginxCertLifetimeBoundaries(t *testing.T) {
	base := int64(1_800_000_000)
	day := int64(24 * 60 * 60)
	newItem := func(validity time.Duration) *define.NginxCertItem {
		return &define.NginxCertItem{
			NotBefore: base,
			NotAfter:  base + int64(validity/time.Second),
		}
	}

	item := newItem(90 * 24 * time.Hour)
	if item.NotAfter != base+90*day {
		t.Fatal("unexpected fixture validity")
	}
	itemNotDue := *item
	ApplyNginxCertLifetime(&itemNotDue, item.NotAfter-30*day-1, 30)
	if itemNotDue.State != define.NginxCertStateValid {
		t.Fatalf("one second before renewAt should be valid, got %q", itemNotDue.State)
	}
	itemDue := *item
	ApplyNginxCertLifetime(&itemDue, item.NotAfter-30*day, 30)
	if itemDue.State != define.NginxCertStateExpiring {
		t.Fatalf("at renewAt should be expiring, got %q", itemDue.State)
	}
	if itemDue.RenewAt != item.NotAfter-30*day {
		t.Fatalf("renewAt = %d, want %d", itemDue.RenewAt, item.NotAfter-30*day)
	}
	itemExpired := *item
	ApplyNginxCertLifetime(&itemExpired, item.NotAfter, 30)
	if itemExpired.State != define.NginxCertStateExpired || itemExpired.DaysLeft != 0 {
		t.Fatalf("at NotAfter should expire with 0 days left, got state=%q days=%d", itemExpired.State, itemExpired.DaysLeft)
	}

	// 短生命周期（9 天）使用半衰期。
	short := &define.NginxCertItem{NotBefore: base, NotAfter: base + 9*day}
	ApplyNginxCertLifetime(short, base+4*day+12*3600, 30)
	if short.State != define.NginxCertStateExpiring {
		t.Fatalf("short-lived cert at half life should be expiring, got %q", short.State)
	}
	if short.RenewAt != base+int64(9*day/2) {
		t.Fatalf("short-lived renewAt = %d, want %d", short.RenewAt, base+int64(9*day/2))
	}

	// 有效期 <= 阈值（20 天 <= 30 天）也走半衰期。
	midsize := &define.NginxCertItem{NotBefore: base, NotAfter: base + 20*day}
	ApplyNginxCertLifetime(midsize, base+9*day, 30)
	if midsize.State != define.NginxCertStateValid {
		t.Fatalf("before half-life should be valid, got %q", midsize.State)
	}
	ApplyNginxCertLifetime(midsize, base+10*day, 30)
	if midsize.State != define.NginxCertStateExpiring {
		t.Fatalf("at half-life should be expiring, got %q", midsize.State)
	}

	invalid := &define.NginxCertItem{NotBefore: base, NotAfter: base}
	ApplyNginxCertLifetime(invalid, base, 30)
	if invalid.State != define.NginxCertStateUnknown {
		t.Fatalf("invalid validity should be unknown, got %q", invalid.State)
	}
	zeroThreshold := &define.NginxCertItem{NotBefore: base, NotAfter: base + 30*day}
	ApplyNginxCertLifetime(zeroThreshold, base, 0)
	if zeroThreshold.State != define.NginxCertStateUnknown || zeroThreshold.RenewAt != 0 {
		t.Fatalf("zero threshold should be unknown, got %#v", zeroThreshold)
	}

	// 过期 1 秒按天向下取整应为 -1。
	expired := &define.NginxCertItem{NotBefore: base, NotAfter: base + 30*day}
	ApplyNginxCertLifetime(expired, expired.NotAfter+1, 30)
	if expired.DaysLeft != -1 {
		t.Fatalf("expired daysLeft = %d, want -1", expired.DaysLeft)
	}
}

func TestParseNginxCertConfig(t *testing.T) {
	config := `nginx: [warn] "ssl_stapling" ignored, issuer certificate not found
nginx: configuration file /etc/nginx/nginx.conf test is successful
# configuration file /etc/nginx/nginx.conf:
user www-data;
http {
  server {
    listen 443 ssl;
    server_name example.com www.example.com;
    ssl_certificate /etc/nginx/certs/site.pem;
    ssl_certificate_key /etc/nginx/certs/site.key;
    location / {
      ssl_certificate /etc/nginx/certs/location-only.pem;
    }
  }
  server {
    server_name api.example.com;
    ssl_certificate "/etc/nginx/certs/site.pem";
    ssl_certificate_key /etc/nginx/certs/site.key;
    ssl_certificate certs/relative.pem;
    ssl_certificate $dynamic_cert;
  }
}
# configuration file /etc/nginx/conf.d/other.conf:
server {
  server_name other.example.com;
  ssl_certificate /etc/nginx/certs/other.pem;
}
`
	refs, truncated := ParseNginxCertConfig(config, "/etc/nginx", "/etc/nginx/nginx.conf")
	if truncated {
		t.Fatal("unexpected truncation")
	}
	if len(refs) != 4 {
		t.Fatalf("refs = %d, want 4: %#v", len(refs), refs)
	}
	site := refs[0]
	if site.LogicalPath != "/etc/nginx/certs/site.pem" {
		t.Fatalf("site path = %q", site.LogicalPath)
	}
	if site.KeyPath != "/etc/nginx/certs/site.key" {
		t.Fatalf("site key = %q", site.KeyPath)
	}
	if strings.Join(site.ServerNames, ",") != "example.com,www.example.com,api.example.com" {
		t.Fatalf("site names = %#v", site.ServerNames)
	}
	if len(site.ConfigFiles) != 1 || site.ConfigFiles[0] != "/etc/nginx/nginx.conf" {
		t.Fatalf("site config files = %#v", site.ConfigFiles)
	}
	if refs[1].LogicalPath != "/etc/nginx/certs/relative.pem" {
		t.Fatalf("relative path resolved to %q", refs[1].LogicalPath)
	}
	if !refs[2].Dynamic || refs[2].RawPath != "$dynamic_cert" {
		t.Fatalf("dynamic ref = %#v", refs[2])
	}
	if refs[3].LogicalPath != "/etc/nginx/certs/other.pem" {
		t.Fatalf("other path = %q", refs[3].LogicalPath)
	}
	for _, ref := range refs {
		if strings.Contains(ref.LogicalPath, "location-only") {
			t.Fatal("location-level ssl_certificate must not be parsed")
		}
	}
}

func TestParseNginxCertProbeOutput(t *testing.T) {
	out := `__FS_NGINX_PROBE__
binary=/usr/sbin/nginx
running=1
version_raw=nginx version: nginx/1.24.0
vinfo=nginx version: nginx/1.24.0 built by gcc --prefix=/usr/share/nginx --conf-path=/etc/nginx/nginx.conf --add-module=/tmp/x
uid=1000
privilege=sudo
certbot=/usr/bin/certbot
certbot_version=certbot 2.9.0
server_time=1700000000
__FS_NGINX_PROBE_END__
`
	info, err := ParseNginxCertProbeOutput([]byte(out), 123)
	if err != nil {
		t.Fatalf("parse probe: %v", err)
	}
	if info.Capability.State != define.NginxCertCapabilityPresent || !info.Capability.Running {
		t.Fatalf("unexpected capability: %#v", info.Capability)
	}
	if info.Capability.Version != "1.24.0" || info.Capability.Privilege != "sudo" {
		t.Fatalf("version=%q privilege=%q", info.Capability.Version, info.Capability.Privilege)
	}
	if !info.Capability.HasCertbot || info.Capability.CertbotVersion != "2.9.0" {
		t.Fatalf("certbot fields: %#v", info.Capability)
	}
	if info.Prefix != "/usr/share/nginx" || info.ConfPath != "/etc/nginx/nginx.conf" {
		t.Fatalf("prefix=%q confPath=%q", info.Prefix, info.ConfPath)
	}
	if info.Capability.ServerTime != 1700000000 || info.Capability.CheckedAt != 123 {
		t.Fatalf("time fields: %#v", info.Capability)
	}

	absent := `__FS_NGINX_PROBE__
binary=
running=0
version_raw=
vinfo=
uid=1000
privilege=user
certbot=/usr/bin/certbot
certbot_version=certbot 2.9.0
server_time=1700000000
__FS_NGINX_PROBE_END__
`
	info, err = ParseNginxCertProbeOutput([]byte(absent), 124)
	if err != nil {
		t.Fatalf("parse absent probe: %v", err)
	}
	if info.Capability.State != define.NginxCertCapabilityAbsent || info.Capability.HasCertbot {
		t.Fatalf("absent capability should not expose certbot: %#v", info.Capability)
	}

	if _, err := ParseNginxCertProbeOutput([]byte("no markers"), 1); err == nil {
		t.Fatal("missing markers should error")
	}
}

func TestCertbotRenewalParseMatchAndCommand(t *testing.T) {
	renewal := `# renew_before_expiry = 30 days
version = 2.9.0
archive_dir = /etc/letsencrypt/archive/example.com
cert = /etc/letsencrypt/live/example.com/cert.pem
privkey = /etc/letsencrypt/live/example.com/privkey.pem
chain = /etc/letsencrypt/live/example.com/chain.pem
fullchain = /etc/letsencrypt/live/example.com/fullchain.pem

[renewalparams]
account = abc
authenticator = nginx
`
	lineage, ok := ParseCertbotRenewalConfig("example.com", []byte(renewal))
	if !ok {
		t.Fatal("renewal config should parse")
	}
	if lineage.Fullchain != "/etc/letsencrypt/live/example.com/fullchain.pem" {
		t.Fatalf("fullchain = %q", lineage.Fullchain)
	}
	lineage.CanonicalFullchain = "/etc/letsencrypt/archive/example.com/fullchain9.pem"
	lineage.CanonicalCert = "/etc/letsencrypt/archive/example.com/cert9.pem"
	matched, ok := MatchCertbotLineage([]string{"/etc/nginx/certs/site.pem", "/etc/letsencrypt/archive/example.com/fullchain9.pem"}, []NginxCertCertbotLineage{lineage})
	if !ok || matched.Name != "example.com" {
		t.Fatalf("canonical fullchain should match: ok=%v matched=%#v", ok, matched)
	}
	lineage.CanonicalFullchain = ""
	matched, ok = MatchCertbotLineage([]string{"/etc/letsencrypt/archive/example.com/cert9.pem"}, []NginxCertCertbotLineage{lineage})
	if !ok || matched.Name != "example.com" {
		t.Fatalf("canonical cert fallback should match: ok=%v matched=%#v", ok, matched)
	}
	if _, ok := MatchCertbotLineage([]string{"/etc/nginx/certs/example.com.pem"}, []NginxCertCertbotLineage{lineage}); ok {
		t.Fatal("domain/name similarity must not match")
	}

	script, err := BuildCertbotRenewScript("/usr/bin/certbot", "example.com", "root")
	if err != nil {
		t.Fatalf("build renew script: %v", err)
	}
	for _, want := range []string{"--cert-name 'example.com'", "--non-interactive", "--force-renewal", "--no-random-sleep-on-renew"} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
	sudoScript, err := BuildCertbotRenewScript("/usr/bin/certbot", "example.com", "sudo")
	if err != nil || !strings.Contains(sudoScript, "sudo -n '/usr/bin/certbot'") {
		t.Fatalf("sudo script: err=%v\n%s", err, sudoScript)
	}
	if _, err := BuildCertbotRenewScript("/usr/bin/certbot", "example.com; rm -rf /", "root"); err == nil {
		t.Fatal("injected lineage must be rejected")
	}
	if _, err := BuildCertbotRenewScript("/usr/bin/certbot;id", "example.com", "root"); err == nil {
		t.Fatal("injected binary path must be rejected")
	}
	if _, err := BuildCertbotRenewScript("/usr/bin/certbot", "example.com", "user"); err == nil {
		t.Fatal("user privilege should be rejected for renewal")
	}

	fallback, ok := ParseCertbotRenewalConfig("fallback.example", []byte("[renewalparams]\nauthenticator = nginx\n"))
	if !ok || fallback.Fullchain != "/etc/letsencrypt/live/fallback.example/fullchain.pem" {
		t.Fatalf("fallback lineage: ok=%v %#v", ok, fallback)
	}
}

func TestScanNginxCertsWithScriptedRunner(t *testing.T) {
	serverTime := int64(2_000_000_000)
	day := int64(24 * 60 * 60)
	sitePEM := nginxCertTestPEM(t,
		time.Unix(serverTime-40*day, 0),
		time.Unix(serverTime+20*day, 0),
		[]string{"example.com", "www.example.com"},
		[]string{"192.0.2.10"},
	)
	otherPEM := nginxCertTestPEM(t,
		time.Unix(serverTime-10*day, 0),
		time.Unix(serverTime+120*day, 0),
		[]string{"other.example.com"},
		nil,
	)
	configBody := `# configuration file /etc/nginx/nginx.conf:
http {
  server {
    server_name example.com www.example.com;
    ssl_certificate /etc/nginx/certs/site.pem;
    ssl_certificate_key /etc/nginx/certs/site.key;
    ssl_certificate certs/relative.pem;
    ssl_certificate $dynamic_cert;
  }
  server {
    server_name other.example.com;
    ssl_certificate /etc/nginx/certs/other.pem;
    ssl_certificate_key /etc/nginx/certs/other.key;
  }
}
`
	renewalBody := `cert = /etc/letsencrypt/live/example.com/cert.pem
fullchain = /etc/letsencrypt/live/example.com/fullchain.pem
[renewalparams]
authenticator = nginx
`
	var scanOut strings.Builder
	scanOut.WriteString("__FS_NGINX_SCAN_BEGIN__\n")
	scanOut.WriteString("server_time=" + strconv.FormatInt(serverTime, 10) + "\n")
	scanOut.WriteString("config_rc=0\n")
	scanOut.WriteString(nginxCertTestFrame("config", 0, "", "", "", []byte(configBody)))
	scanOut.WriteString(nginxCertTestFrame("renewal", 0, "/etc/letsencrypt/renewal/example.com.conf", "", "", []byte(renewalBody)))
	scanOut.WriteString("__FS_NGINX_SCAN_END__\n")

	var readOut strings.Builder
	readOut.WriteString("__FS_NGINX_READ_BEGIN__\n")
	readOut.WriteString(nginxCertTestFrame("cert", 0, "/etc/nginx/certs/site.pem",
		"/etc/letsencrypt/archive/example.com/fullchain1.pem", "", sitePEM))
	readOut.WriteString(nginxCertTestFrame("cert", 1, "certs/relative.pem", "", "unreadable", nil))
	readOut.WriteString(nginxCertTestFrame("cert", 2, "/etc/nginx/certs/other.pem", "/etc/nginx/certs/other.pem", "", otherPEM))
	readOut.WriteString(nginxCertTestFrame("ref", 0, "/etc/letsencrypt/live/example.com/fullchain.pem",
		"/etc/letsencrypt/archive/example.com/fullchain1.pem", "", nil))
	readOut.WriteString(nginxCertTestFrame("ref", 1, "/etc/letsencrypt/live/example.com/cert.pem",
		"/etc/letsencrypt/archive/example.com/cert1.pem", "", nil))
	readOut.WriteString("__FS_NGINX_READ_END__\n")

	runner := &nginxCertScriptedRunner{outputs: []string{scanOut.String(), readOut.String()}}
	probe := &NginxCertProbeInfo{
		Capability: define.NginxCertCapability{
			State:          define.NginxCertCapabilityPresent,
			Version:        "1.24.0",
			Binary:         "/usr/sbin/nginx",
			Running:        true,
			Privilege:      "sudo",
			HasCertbot:     true,
			CertbotVersion: "2.9.0",
		},
		Prefix:         "/etc/nginx",
		ConfPath:       "/etc/nginx/nginx.conf",
		CertbotPath:    "/usr/bin/certbot",
		CertbotVersion: "2.9.0",
	}

	result, err := ScanNginxCerts(context.Background(), runner, probe, nil, 30)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("runner calls = %d, want 2", len(runner.calls))
	}
	if len(result.Certificates) != 4 {
		t.Fatalf("items = %d, want 4: %#v", len(result.Certificates), result.Certificates)
	}

	site := result.Certificates[0]
	if site.CertPath != "/etc/nginx/certs/site.pem" || !site.Renewable {
		t.Fatalf("site item: %#v", site)
	}
	if site.State != define.NginxCertStateExpiring {
		t.Fatalf("site state = %q, want expiring", site.State)
	}
	if site.DaysLeft != 20 {
		t.Fatalf("site daysLeft = %d, want 20", site.DaysLeft)
	}
	if site.Backend != define.NginxCertBackendCertbot || site.Lineage != "example.com" {
		t.Fatalf("site backend = %q lineage = %q", site.Backend, site.Lineage)
	}
	if strings.Join(site.Domains, ",") != "example.com,www.example.com,192.0.2.10" {
		t.Fatalf("site domains = %#v", site.Domains)
	}
	if site.KeyPath != "/etc/nginx/certs/site.key" {
		t.Fatalf("site key = %q", site.KeyPath)
	}

	relative := result.Certificates[1]
	if relative.State != define.NginxCertStateUnreadable || relative.Renewable {
		t.Fatalf("relative item: %#v", relative)
	}
	dynamic := result.Certificates[2]
	if dynamic.State != define.NginxCertStateDynamicPath || dynamic.Renewable {
		t.Fatalf("dynamic item: %#v", dynamic)
	}
	other := result.Certificates[3]
	if other.State != define.NginxCertStateValid || other.Renewable {
		t.Fatalf("other item: %#v", other)
	}
	if other.Reason == "" {
		t.Fatal("non-certbot certificate should have reason")
	}
	if !other.CanIssue || other.IssueReason != "" {
		t.Fatalf("non-certbot readable cert should be adoptable: %#v", other)
	}
	if site.CanIssue || dynamic.CanIssue || relative.CanIssue {
		t.Fatal("managed/unreadable/dynamic certs must not be marked for issuance takeover")
	}
	if result.ServerTime != serverTime {
		t.Fatalf("server time = %d, want %d", result.ServerTime, serverTime)
	}
}

func TestParseNginxCertFileProtocolTruncated(t *testing.T) {
	data := "__FS_NGINX_READ_BEGIN__\n" +
		nginxCertTestFrame("cert", 0, "/a.pem", "/a.pem", "", []byte("abc"))
	records, _, truncated, _, err := parseNginxCertFileProtocol([]byte(data), "__FS_NGINX_READ_BEGIN__", "__FS_NGINX_READ_END__")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !truncated || len(records) != 1 || string(records[0].Data) != "abc" {
		t.Fatalf("truncated=%v records=%#v", truncated, records)
	}
}

func TestNginxCertIssueDomainsAndEligibility(t *testing.T) {
	domains, reason := NginxCertIssueDomains(define.NginxCertItem{
		Domains: []string{"Example.COM", "www.example.com", "example.com"},
	})
	if reason != "" || strings.Join(domains, ",") != "example.com,www.example.com" {
		t.Fatalf("domains = %#v reason=%q", domains, reason)
	}
	if _, reason := NginxCertIssueDomains(define.NginxCertItem{Domains: []string{"*.example.com"}}); !strings.Contains(reason, "通配符") {
		t.Fatalf("wildcard reason = %q", reason)
	}
	if _, reason := NginxCertIssueDomains(define.NginxCertItem{Domains: []string{"192.0.2.1"}}); !strings.Contains(reason, "IP") {
		t.Fatalf("IP reason = %q", reason)
	}
	if _, reason := NginxCertIssueDomains(define.NginxCertItem{Domains: []string{"bad_name.example.com"}}); !strings.Contains(reason, "无效") {
		t.Fatalf("invalid name reason = %q", reason)
	}

	probe := &NginxCertProbeInfo{Capability: define.NginxCertCapability{
		State:      define.NginxCertCapabilityPresent,
		Running:    true,
		Privilege:  "root",
		HasCertbot: true,
	}, CertbotPath: "/usr/bin/certbot"}
	item := define.NginxCertItem{
		CertPath: "/root/cert/site.pem",
		KeyPath:  "/root/cert/site.key",
		Domains:  []string{"example.com", "www.example.com"},
		State:    define.NginxCertStateValid,
	}
	if ok, reason := CanIssueNginxCert(item, probe, map[string]int{"/root/cert/site.key": 1}); !ok || reason != "" {
		t.Fatalf("eligible item rejected: ok=%v reason=%q", ok, reason)
	}
	probe.Capability.Running = false
	if ok, _ := CanIssueNginxCert(item, probe, nil); ok {
		t.Fatal("stopped nginx must not be eligible")
	}
	probe.Capability.Running = true
	sharedKey := map[string]int{"/root/cert/site.key": 2}
	if ok, _ := CanIssueNginxCert(item, probe, sharedKey); ok {
		t.Fatal("shared key path must not be eligible")
	}
	underLE := item
	underLE.CertPath = "/etc/letsencrypt/live/example.com/fullchain.pem"
	if ok, _ := CanIssueNginxCert(underLE, probe, nil); ok {
		t.Fatal("paths under /etc/letsencrypt must not be overwritten")
	}
	unreadable := item
	unreadable.State = define.NginxCertStateUnreadable
	if ok, _ := CanIssueNginxCert(unreadable, probe, nil); ok {
		t.Fatal("unreadable certificate must not be eligible")
	}
}

func TestBuildCertbotIssueScript(t *testing.T) {
	script, err := BuildCertbotIssueScript("/usr/bin/certbot", "flashshell-abc123",
		[]string{"example.com", "www.example.com"}, "sudo")
	if err != nil {
		t.Fatalf("build issue script: %v", err)
	}
	for _, want := range []string{
		"sudo -n '/usr/bin/certbot' certonly --nginx",
		"--cert-name 'flashshell-abc123'",
		"--register-unsafely-without-email",
		"--preferred-challenges http",
		"--keep-until-expiring",
		"-d 'example.com'",
		"-d 'www.example.com'",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
	if _, err := BuildCertbotIssueScript("/usr/bin/certbot", "flashshell-abc123", []string{"*.example.com"}, "root"); err == nil {
		t.Fatal("wildcard domain must be rejected")
	}
	if _, err := BuildCertbotIssueScript("/usr/bin/certbot", "bad name", []string{"example.com"}, "root"); err == nil {
		t.Fatal("bad lineage must be rejected")
	}
	if _, err := BuildCertbotIssueScript("/usr/bin/certbot", "flashshell-abc123", []string{"example.com"}, "user"); err == nil {
		t.Fatal("unprivileged issue must be rejected")
	}
	if got := NginxCertIssueLineageName("/a/b/cert.pem"); got != NginxCertIssueLineageName("/a/b/cert.pem") || !IsValidNginxCertLineageName(got) || !strings.HasPrefix(got, "flashshell-") {
		t.Fatalf("lineage name = %q", got)
	}
	certPath, keyPath, err := NginxCertIssueLivePaths("flashshell-abc123")
	if err != nil || certPath != "/etc/letsencrypt/live/flashshell-abc123/fullchain.pem" || keyPath != "/etc/letsencrypt/live/flashshell-abc123/privkey.pem" {
		t.Fatalf("live paths = %q %q err=%v", certPath, keyPath, err)
	}
}

func runNginxCertShellScript(t *testing.T, script string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestBuildCertbotInstallScriptAndParser(t *testing.T) {
	script, err := BuildCertbotInstallScript("root")
	if err != nil {
		t.Fatalf("build install script: %v", err)
	}
	for _, want := range []string{
		"__FS_INSTALL_METHOD__ apt-get",
		"python3-certbot-nginx",
		"apt-get install -y --no-install-recommends certbot",
		"__FS_INSTALL_METHOD__ dnf",
		"__FS_INSTALL_METHOD__ yum",
		"__FS_INSTALL_METHOD__ snap",
		"__FS_CERTBOT_NGINX_PLUGIN__ missing",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("install script missing %q", want)
		}
	}
	if _, err := BuildCertbotInstallScript("user"); err == nil {
		t.Fatal("unprivileged certbot install must be rejected")
	}
	method, pluginMissing, cleaned := ParseCertbotInstallOutput([]byte("__FS_INSTALL_METHOD__ apt-get\r\nReading package lists...\r\n__FS_CERTBOT_NGINX_PLUGIN__ missing\r\nSetting up certbot\n"))
	if method != "apt-get" || !pluginMissing {
		t.Fatalf("parser method=%q pluginMissing=%v", method, pluginMissing)
	}
	if strings.Contains(cleaned, "__FS_INSTALL_METHOD__") || strings.Contains(cleaned, "NGINX_PLUGIN") || !strings.Contains(cleaned, "Setting up certbot") {
		t.Fatalf("cleaned output = %q", cleaned)
	}
	method, pluginMissing, cleaned = ParseCertbotInstallOutput([]byte("__FS_INSTALL_METHOD__ snap\ninstalled\n"))
	if method != "snap" || pluginMissing || cleaned != "installed" {
		t.Fatalf("snap parse: method=%q plugin=%v cleaned=%q", method, pluginMissing, cleaned)
	}
}

func TestNginxCertTakeoverAndRollbackScripts(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	dir := t.TempDir()
	oldCert := filepath.Join(dir, "site.pem")
	oldKey := filepath.Join(dir, "site.key")
	newCert := filepath.Join(dir, "new-fullchain.pem")
	newKey := filepath.Join(dir, "new-privkey.pem")
	backupCert := oldCert + ".bak"
	backupKey := oldKey + ".bak"
	if err := os.WriteFile(oldCert, []byte("old-cert"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldKey, []byte("old-key"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newCert, []byte("new-cert"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newKey, []byte("new-key"), 0600); err != nil {
		t.Fatal(err)
	}
	script, err := BuildNginxCertTakeoverScript(oldCert, oldKey, backupCert, backupKey, newCert, newKey, "root")
	if err != nil {
		t.Fatalf("build takeover script: %v", err)
	}
	out, err := runNginxCertShellScript(t, script)
	if err != nil {
		t.Fatalf("takeover script: %v\n%s", err, out)
	}
	if !strings.Contains(out, "__FS_TAKEOVER_OK__") {
		t.Fatalf("takeover output missing success marker: %s", out)
	}
	link, err := os.Readlink(oldCert)
	if err != nil || link != newCert {
		t.Fatalf("old cert is not symlink to new cert: link=%q err=%v", link, err)
	}
	if got, _ := os.ReadFile(oldCert); string(got) != "new-cert" {
		t.Fatalf("cert content = %q", got)
	}
	if got, _ := os.ReadFile(backupCert); string(got) != "old-cert" {
		t.Fatalf("cert backup = %q", got)
	}
	if got, _ := os.ReadFile(backupKey); string(got) != "old-key" {
		t.Fatalf("key backup = %q", got)
	}

	rollback, err := BuildNginxCertTakeoverRollbackScript(oldCert, oldKey, backupCert, backupKey, newCert, newKey, "root")
	if err != nil {
		t.Fatalf("build rollback: %v", err)
	}
	out, err = runNginxCertShellScript(t, rollback)
	if err != nil || !strings.Contains(out, "__FS_ROLLBACK_OK__") {
		t.Fatalf("rollback script: err=%v out=%s", err, out)
	}
	if fi, err := os.Lstat(oldCert); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("cert should be restored as regular file: %v %v", fi, err)
	}
	if got, _ := os.ReadFile(oldCert); string(got) != "old-cert" {
		t.Fatalf("cert after rollback = %q", got)
	}
	if got, _ := os.ReadFile(oldKey); string(got) != "old-key" {
		t.Fatalf("key after rollback = %q", got)
	}
	if _, err := os.Stat(backupCert); !os.IsNotExist(err) {
		t.Fatalf("cert backup should be consumed, err=%v", err)
	}

	// 目标证书缺失时脚本必须失败且不改动旧文件。
	failOldCert := filepath.Join(dir, "fail.pem")
	failOldKey := filepath.Join(dir, "fail.key")
	failBackupCert := failOldCert + ".bak"
	failBackupKey := failOldKey + ".bak"
	if err := os.WriteFile(failOldCert, []byte("old-fail"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(failOldKey, []byte("old-fail-key"), 0600); err != nil {
		t.Fatal(err)
	}
	missingScript, err := BuildNginxCertTakeoverScript(failOldCert, failOldKey, failBackupCert, failBackupKey,
		filepath.Join(dir, "missing.pem"), filepath.Join(dir, "missing.key"), "root")
	if err != nil {
		t.Fatalf("build takeover for missing target: %v", err)
	}
	if out, err = runNginxCertShellScript(t, missingScript); err == nil {
		t.Fatalf("takeover with missing target should fail: %s", out)
	}
	if got, _ := os.ReadFile(failOldCert); string(got) != "old-fail" {
		t.Fatalf("old cert changed after failed takeover: %q", got)
	}
	if _, err := os.Stat(failBackupCert); !os.IsNotExist(err) {
		t.Fatalf("backup should not exist after preflight failure, err=%v", err)
	}
}

func TestNginxCertScriptsShellSyntax(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	scripts := []string{
		nginxCertProbeScript,
		buildNginxCertScanConfigScript("/usr/sbin/nginx", "root"),
		buildNginxCertScanConfigScript("/usr/sbin/nginx", "sudo"),
		buildNginxCertScanReadScript([]string{"/etc/letsencrypt/live/example.com/fullchain.pem"}, []string{"/etc/letsencrypt/live/example.com/fullchain.pem"}, true),
		buildNginxCertScanReadScript(nil, nil, false),
		func() string {
			script, err := BuildCertbotInstallScript("sudo")
			if err != nil {
				t.Fatalf("build install script: %v", err)
			}
			return script
		}(),
		func() string {
			script, err := BuildCertbotIssueScript("/usr/bin/certbot", "flashshell-abc123", []string{"example.com", "www.example.com"}, "sudo")
			if err != nil {
				t.Fatalf("build issue script: %v", err)
			}
			return script
		}(),
		func() string {
			script, err := BuildNginxCertTakeoverScript("/a/cert.pem", "/a/key.pem", "/a/cert.bak", "/a/key.bak", "/etc/letsencrypt/live/x/fullchain.pem", "/etc/letsencrypt/live/x/privkey.pem", "root")
			if err != nil {
				t.Fatalf("build takeover script: %v", err)
			}
			return script
		}(),
		func() string {
			script, err := BuildNginxCertTakeoverRollbackScript("/a/cert.pem", "/a/key.pem", "/a/cert.bak", "/a/key.bak", "/etc/letsencrypt/live/x/fullchain.pem", "/etc/letsencrypt/live/x/privkey.pem", "root")
			if err != nil {
				t.Fatalf("build rollback script: %v", err)
			}
			return script
		}(),
	}
	for i, script := range scripts {
		cmd := exec.Command(sh, "-n")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("script %d syntax error: %v\n%s\n%s", i, err, out, script)
		}
	}
}

func TestBuildCertbotInstallScriptWithFakeApt(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "apt.log")
	stub := `#!/bin/sh
echo "$*" >> "` + logPath + `"
case "$*" in
  *python3-certbot-nginx*) exit 1 ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "apt-get"), []byte(stub), 0755); err != nil {
		t.Fatal(err)
	}
	script, err := BuildCertbotInstallScript("root")
	if err != nil {
		t.Fatalf("build install script: %v", err)
	}
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append(os.Environ(), "PATH="+binDir+":/usr/bin:/bin")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install script failed: %v\n%s", err, out)
	}
	method, pluginMissing, cleaned := ParseCertbotInstallOutput(out)
	if method != "apt-get" || !pluginMissing {
		t.Fatalf("method=%q pluginMissing=%v output=%s", method, pluginMissing, out)
	}
	if strings.Contains(cleaned, "__FS_INSTALL_METHOD__") {
		t.Fatalf("cleaned output still has marker: %q", cleaned)
	}
	logged, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read apt stub log: %v", err)
	}
	logText := string(logged)
	for _, want := range []string{"update -y", "install -y --no-install-recommends certbot python3-certbot-nginx", "install -y --no-install-recommends certbot"} {
		if !strings.Contains(logText, want) {
			t.Fatalf("apt stub log missing %q:\n%s", want, logText)
		}
	}
}
