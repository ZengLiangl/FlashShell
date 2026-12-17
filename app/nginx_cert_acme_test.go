package app

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"FlashDock/acmeclient"
	"FlashDock/define"
	"FlashDock/machine"
)

func makeTestSelfSignedCert(t *testing.T, domains []string, notBefore, notAfter time.Time, serial int64) (certPEM, keyPEM []byte, fp string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gen key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: domains[0]},
		DNSNames:     domains,
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	sum := sha256.Sum256(der)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
		hex.EncodeToString(sum[:])
}

type fakeACMEDNSProvider struct{}

func (fakeACMEDNSProvider) AddTXT(context.Context, string, string) (string, error) {
	return "rec-1", nil
}
func (fakeACMEDNSProvider) DeleteTXT(context.Context, string, string) error { return nil }

type acmeFlowFakeRunner struct {
	mu           sync.Mutex
	serverTime   int64
	certPath     string
	keyPath      string
	currentCert  []byte
	failNginxT   bool
	deployCount  int
	rollbackCnt  int
	reloadCount  int
	nextCertData []byte
}

func (r *acmeFlowFakeRunner) Run(_ context.Context, script string, _ int) ([]byte, int, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	switch {
	case strings.Contains(script, "__FS_NGINX_PROBE__"):
		return []byte(strings.Join([]string{
			"__FS_NGINX_PROBE__",
			"binary=/usr/sbin/nginx",
			"version_raw=nginx version: nginx/1.24.0",
			"vinfo=configure arguments: --prefix=/etc/nginx --conf-path=/etc/nginx/nginx.conf",
			"running=1",
			"uid=0",
			"privilege=root",
			"certbot=",
			"certbot_version=",
			"server_time=1765900000",
			"__FS_NGINX_PROBE_END__",
		}, "\n") + "\n"), 0, false, nil

	case strings.Contains(script, "__FS_NGINX_SCAN_BEGIN__"):
		conf := "# configuration file /etc/nginx/sites-enabled/site.conf:\n" +
			"server {\n" +
			"    listen 443 ssl;\n" +
			"    server_name example.com *.example.com;\n" +
			"    ssl_certificate " + r.certPath + ";\n" +
			"    ssl_certificate_key " + r.keyPath + ";\n" +
			"}\n"
		var b strings.Builder
		b.WriteString("__FS_NGINX_SCAN_BEGIN__\n")
		b.WriteString("server_time=1765900000\n")
		b.WriteString("config_rc=0\n")
		b.WriteString(nginxCertAppFrame("config", 0, "", "", "", []byte(conf)))
		b.WriteString("__FS_NGINX_SCAN_END__\n")
		return []byte(b.String()), 0, false, nil

	case strings.Contains(script, "__FS_NGINX_READ_BEGIN__"):
		var b strings.Builder
		b.WriteString("__FS_NGINX_READ_BEGIN__\n")
		b.WriteString(nginxCertAppFrame("cert", 0, r.certPath, r.certPath, "", r.currentCert))
		b.WriteString("__FS_NGINX_READ_END__\n")
		return []byte(b.String()), 0, false, nil

	case strings.Contains(script, "__FS_ACME_DEPLOY_OK__"):
		r.deployCount++
		if len(r.nextCertData) > 0 {
			r.currentCert = append([]byte(nil), r.nextCertData...)
		}
		return []byte("__FS_ACME_DEPLOY_OK__\n"), 0, false, nil

	case strings.Contains(script, "__FS_ACME_ROLLBACK_OK__"):
		r.rollbackCnt++
		return []byte("__FS_ACME_ROLLBACK_OK__\n"), 0, false, nil

	case strings.Contains(script, " -s reload"):
		r.reloadCount++
		return []byte(""), 0, false, nil

	case strings.Contains(script, " -t"):
		if r.failNginxT {
			return []byte("nginx: configuration file /etc/nginx/nginx.conf test failed\n"), 1, false, nil
		}
		return []byte("nginx: configuration file /etc/nginx/nginx.conf test is successful\n"), 0, false, nil

	default:
		return r.currentCert, 0, false, nil
	}
}

func TestNginxCertACMESettingsAndProviders(t *testing.T) {
	app, _ := newNginxCertTestApp(t)

	settings, err := app.GetNginxCertACMESettings()
	if err != nil {
		t.Fatalf("GetNginxCertACMESettings: %v", err)
	}
	if settings.CADir != define.NginxCertACMEProdDirectory || len(settings.Providers) != 0 {
		t.Fatalf("unexpected initial settings: %+v", settings)
	}

	if _, err := app.SaveNginxCertACMESettings(define.NginxCertACMEAccountSettingsInput{
		CADir: "http://insecure.example.com/dir",
	}); define.NginxCertCodeFromError(err) != define.NginxCertErrACMECADir {
		t.Fatalf("expected acme_ca_invalid, got %v", err)
	}

	updated, err := app.SaveNginxCertACMESettings(define.NginxCertACMEAccountSettingsInput{
		Email: "ops@example.com",
		CADir: define.NginxCertACMEStagingDirectory,
	})
	if err != nil {
		t.Fatalf("SaveNginxCertACMESettings: %v", err)
	}
	if updated.Email != "ops@example.com" || updated.CADir != define.NginxCertACMEStagingDirectory {
		t.Fatalf("unexpected updated settings: %+v", updated)
	}

	secretToken := "super-secret-cloudflare-api-token-999"
	p, err := app.AddNginxCertACMEDNSProvider(define.NginxCertACMEDNSProviderInput{
		Name:   "My Cloudflare",
		Type:   define.NginxCertDNSProviderCloudflare,
		Config: map[string]string{"apiToken": secretToken},
	})
	if err != nil {
		t.Fatalf("AddNginxCertACMEDNSProvider: %v", err)
	}
	if p.ID == "" || p.Name != "My Cloudflare" || p.Type != define.NginxCertDNSProviderCloudflare {
		t.Fatalf("unexpected provider: %+v", p)
	}

	// 验证磁盘上的状态文件不含明文 API Token。
	statePath, err := app.nginxCertRuntimeState().acmeStore.FilePath()
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), secretToken) {
		t.Fatalf("plaintext API token leaked to disk!")
	}

	if err := app.DeleteNginxCertACMEDNSProvider(p.ID); err != nil {
		t.Fatalf("DeleteNginxCertACMEDNSProvider: %v", err)
	}
	after, err := app.GetNginxCertACMESettings()
	if err != nil {
		t.Fatalf("GetNginxCertACMESettings after delete: %v", err)
	}
	if len(after.Providers) != 0 {
		t.Fatalf("expected 0 providers, got %d", len(after.Providers))
	}
}

func TestIssueAndRenewNginxCertACMEFlow(t *testing.T) {
	app, machineID := newNginxCertTestApp(t)
	now := time.Unix(1765900000, 0)
	initialCert, _, _ := makeTestSelfSignedCert(t, []string{"example.com", "*.example.com"}, now.Add(-80*24*time.Hour), now.Add(5*24*time.Hour), 101)
	issuedCert, issuedKey, issuedFP := makeTestSelfSignedCert(t, []string{"example.com", "*.example.com"}, now.Add(-time.Hour), now.Add(90*24*time.Hour), 202)
	renewedCert, renewedKey, renewedFP := makeTestSelfSignedCert(t, []string{"example.com", "*.example.com"}, now, now.Add(90*24*time.Hour), 303)

	runner := &acmeFlowFakeRunner{
		serverTime:  now.Unix(),
		certPath:    "/etc/nginx/ssl/site.fullchain.pem",
		keyPath:     "/etc/nginx/ssl/site.key",
		currentCert: initialCert,
	}
	rt := app.nginxCertRuntimeState()
	rt.runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
		return runner, func() {}, nil
	}
	rt.createDNSProvider = func(string, map[string]string) (acmeclient.DNSProvider, error) {
		return fakeACMEDNSProvider{}, nil
	}

	obtainCalls := 0
	rt.obtainCertificate = func(_ context.Context, input acmeclient.ObtainInput) (*acmeclient.ObtainResult, error) {
		obtainCalls++
		if obtainCalls == 1 {
			runner.nextCertData = issuedCert
			return &acmeclient.ObtainResult{
				CertificatePEM: issuedCert,
				PrivateKeyPEM:  issuedKey,
				AccountURI:     "https://acme.test/acct/1",
				Fingerprint:    issuedFP,
				Domains:        input.Domains,
			}, nil
		}
		runner.nextCertData = renewedCert
		return &acmeclient.ObtainResult{
			CertificatePEM: renewedCert,
			PrivateKeyPEM:  renewedKey,
			AccountURI:     "https://acme.test/acct/1",
			Fingerprint:    renewedFP,
			Domains:        input.Domains,
		}, nil
	}

	// 添加 DNS 服务商。
	provider, err := app.AddNginxCertACMEDNSProvider(define.NginxCertACMEDNSProviderInput{
		Name:   "AliDNS Prod",
		Type:   define.NginxCertDNSProviderAliDNS,
		Config: map[string]string{"accessKeyId": "ak", "accessKeySecret": "sk"},
	})
	if err != nil {
		t.Fatalf("AddNginxCertACMEDNSProvider: %v", err)
	}

	// 首次检测（远端无 certbot）：应标记 canIssueAcme=true, canIssue=false。
	view, err := app.DetectNginxCerts(machineID)
	if err != nil {
		t.Fatalf("DetectNginxCerts: %v", err)
	}
	if len(view.Certificates) != 1 {
		t.Fatalf("expected 1 cert, got %d", len(view.Certificates))
	}
	cert := view.Certificates[0]
	if cert.CanIssue || !cert.CanIssueACME {
		t.Fatalf("expected canIssue=false, canIssueAcme=true; got %+v", cert)
	}

	// 本地 ACME + DNS-01 签发并部署。
	issueRes, err := app.IssueNginxCertACME(machineID, define.NginxCertACMEIssueRequest{
		MachineID:  machineID,
		CertID:     cert.ID,
		ProviderID: provider.ID,
	})
	if err != nil {
		t.Fatalf("IssueNginxCertACME: %v", err)
	}
	if !issueRes.Issued || !issueRes.Reloaded || issueRes.Backend != define.NginxCertBackendACME || issueRes.Provider != "AliDNS Prod" {
		t.Fatalf("unexpected issue result: %+v", issueRes)
	}
	if runner.deployCount != 1 || runner.reloadCount != 1 {
		t.Fatalf("expected deploy=1 reload=1, got deploy=%d reload=%d", runner.deployCount, runner.reloadCount)
	}

	// 已被接管，删除正在使用的 DNS 服务商应被拒绝。
	if err := app.DeleteNginxCertACMEDNSProvider(provider.ID); define.NginxCertCodeFromError(err) != define.NginxCertErrACMEProviderInUse {
		t.Fatalf("expected acme_provider_in_use, got %v", err)
	}

	// 刷新视图：证书现应由本地 ACME 托管并可续期。
	afterIssue, err := app.GetNginxCertView(machineID)
	if err != nil {
		t.Fatalf("GetNginxCertView: %v", err)
	}
	managed := afterIssue.Certificates[0]
	if managed.Backend != define.NginxCertBackendACME || !managed.Renewable || managed.ACMEProviderName != "AliDNS Prod" {
		t.Fatalf("expected ACME managed cert, got %+v", managed)
	}

	// 强制续期已由本地 ACME 托管的证书（仍然无需主机 certbot）。
	renewRes, err := app.RenewNginxCerts(machineID, define.NginxCertRenewRequest{
		MachineID: machineID,
		CertIDs:   []string{cert.ID},
		Force:     true,
	})
	if err != nil {
		t.Fatalf("RenewNginxCerts: %v", err)
	}
	if len(renewRes.Succeeded) != 1 || renewRes.Succeeded[0].Result != define.NginxCertOutcomeUpdated || !renewRes.Reloaded {
		t.Fatalf("unexpected renew result: %+v", renewRes)
	}
	if runner.deployCount != 2 || runner.reloadCount != 2 {
		t.Fatalf("expected deploy=2 reload=2, got deploy=%d reload=%d", runner.deployCount, runner.reloadCount)
	}

	// Forget 机器后，托管记录被清理，此时允许删除 DNS 服务商。
	if err := app.ForgetNginxCertState(machineID); err != nil {
		t.Fatalf("ForgetNginxCertState: %v", err)
	}
	if err := app.DeleteNginxCertACMEDNSProvider(provider.ID); err != nil {
		t.Fatalf("DeleteNginxCertACMEDNSProvider after forget: %v", err)
	}
}

func TestIssueNginxCertACMERollbackOnNginxTestFailure(t *testing.T) {
	app, machineID := newNginxCertTestApp(t)
	now := time.Unix(1765900000, 0)
	initialCert, _, _ := makeTestSelfSignedCert(t, []string{"example.com"}, now.Add(-80*24*time.Hour), now.Add(5*24*time.Hour), 101)
	issuedCert, issuedKey, issuedFP := makeTestSelfSignedCert(t, []string{"example.com"}, now.Add(-time.Hour), now.Add(90*24*time.Hour), 202)

	runner := &acmeFlowFakeRunner{
		serverTime:   now.Unix(),
		certPath:     "/etc/nginx/ssl/site.fullchain.pem",
		keyPath:      "/etc/nginx/ssl/site.key",
		currentCert:  initialCert,
		nextCertData: issuedCert,
		failNginxT:   true,
	}
	rt := app.nginxCertRuntimeState()
	rt.runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
		return runner, func() {}, nil
	}
	rt.createDNSProvider = func(string, map[string]string) (acmeclient.DNSProvider, error) {
		return fakeACMEDNSProvider{}, nil
	}
	rt.obtainCertificate = func(_ context.Context, input acmeclient.ObtainInput) (*acmeclient.ObtainResult, error) {
		return &acmeclient.ObtainResult{
			CertificatePEM: issuedCert,
			PrivateKeyPEM:  issuedKey,
			AccountURI:     "https://acme.test/acct/1",
			Fingerprint:    issuedFP,
			Domains:        input.Domains,
		}, nil
	}

	provider, err := app.AddNginxCertACMEDNSProvider(define.NginxCertACMEDNSProviderInput{
		Name:   "DNSPod",
		Type:   define.NginxCertDNSProviderDNSPod,
		Config: map[string]string{"apiId": "10", "apiToken": "tok"},
	})
	if err != nil {
		t.Fatalf("AddNginxCertACMEDNSProvider: %v", err)
	}
	view, err := app.DetectNginxCerts(machineID)
	if err != nil {
		t.Fatalf("DetectNginxCerts: %v", err)
	}
	_, err = app.IssueNginxCertACME(machineID, define.NginxCertACMEIssueRequest{
		MachineID:  machineID,
		CertID:     view.Certificates[0].ID,
		ProviderID: provider.ID,
	})
	if define.NginxCertCodeFromError(err) != define.NginxCertErrTestFailed {
		t.Fatalf("expected nginx_test_failed, got %v", err)
	}
	if runner.rollbackCnt != 1 || runner.reloadCount != 0 {
		t.Fatalf("expected rollback=1 reload=0, got rollback=%d reload=%d", runner.rollbackCnt, runner.reloadCount)
	}
	state, err := rt.acmeStore.Get()
	if err != nil {
		t.Fatalf("acmeStore.Get: %v", err)
	}
	if len(state.Certificates) != 0 {
		t.Fatalf("expected no ACME certificate saved after rollback, got %d", len(state.Certificates))
	}
}

func TestIssueAndRenewNginxCertACMEHTTP01ZeroDNSProvider(t *testing.T) {
	app, machineID := newNginxCertTestApp(t)
	now := time.Unix(1765900000, 0)
	initialCert, _, _ := makeTestSelfSignedCert(t, []string{"aliangv.com"}, now.Add(-80*24*time.Hour), now.Add(5*24*time.Hour), 501)
	issuedCert, issuedKey, issuedFP := makeTestSelfSignedCert(t, []string{"aliangv.com"}, now.Add(-time.Hour), now.Add(90*24*time.Hour), 502)
	renewedCert, renewedKey, renewedFP := makeTestSelfSignedCert(t, []string{"aliangv.com"}, now, now.Add(90*24*time.Hour), 503)

	runner := &acmeFlowFakeRunner{
		serverTime:  now.Unix(),
		certPath:    "/root/aliangv.com_nginx/aliangv.com_bundle.crt",
		keyPath:     "/root/aliangv.com_nginx/aliangv.com.key",
		currentCert: initialCert,
	}
	rt := app.nginxCertRuntimeState()
	rt.runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
		return runner, func() {}, nil
	}

	calls := 0
	rt.obtainCertificate = func(_ context.Context, input acmeclient.ObtainInput) (*acmeclient.ObtainResult, error) {
		calls++
		if input.ChallengeType != define.NginxCertACMEChallengeHTTP01 || input.HTTPResponder == nil {
			t.Fatalf("expected http-01 challenge with HTTPResponder, got type=%q responder=%v", input.ChallengeType, input.HTTPResponder)
		}
		if calls == 1 {
			runner.nextCertData = issuedCert
			return &acmeclient.ObtainResult{
				CertificatePEM: issuedCert,
				PrivateKeyPEM:  issuedKey,
				AccountURI:     "https://acme.test/acct/http01",
				Fingerprint:    issuedFP,
				Domains:        input.Domains,
			}, nil
		}
		runner.nextCertData = renewedCert
		return &acmeclient.ObtainResult{
			CertificatePEM: renewedCert,
			PrivateKeyPEM:  renewedKey,
			AccountURI:     "https://acme.test/acct/http01",
			Fingerprint:    renewedFP,
			Domains:        input.Domains,
		}, nil
	}

	// 不配置任何 DNS 服务商，直接检测：单域名应标记 canIssueAcmeHttp=true。
	view, err := app.DetectNginxCerts(machineID)
	if err != nil {
		t.Fatalf("DetectNginxCerts: %v", err)
	}
	cert := view.Certificates[0]
	if !cert.CanIssueACMEHTTP || cert.CanIssueACME {
		t.Fatalf("expected canIssueAcmeHttp=true and canIssueAcme=false without DNS provider, got %+v", cert)
	}

	// 免 DNS 服务商直接走 HTTP-01 签发并部署。
	issueRes, err := app.IssueNginxCertACME(machineID, define.NginxCertACMEIssueRequest{
		MachineID: machineID,
		CertID:    cert.ID,
		Challenge: define.NginxCertACMEChallengeHTTP01,
	})
	if err != nil {
		t.Fatalf("IssueNginxCertACME HTTP-01: %v", err)
	}
	if !issueRes.Issued || !issueRes.Reloaded || issueRes.Provider != "HTTP-01" {
		t.Fatalf("unexpected HTTP-01 issue result: %+v", issueRes)
	}

	after, err := app.GetNginxCertView(machineID)
	if err != nil {
		t.Fatalf("GetNginxCertView: %v", err)
	}
	if !after.Certificates[0].Renewable || after.Certificates[0].ACMEChallenge != define.NginxCertACMEChallengeHTTP01 {
		t.Fatalf("expected renewable HTTP-01 ACME cert, got %+v", after.Certificates[0])
	}

	// 后续续期同样免 DNS 服务商、免 certbot。
	renewRes, err := app.RenewNginxCerts(machineID, define.NginxCertRenewRequest{
		MachineID: machineID,
		CertIDs:   []string{cert.ID},
		Force:     true,
	})
	if err != nil {
		t.Fatalf("RenewNginxCerts HTTP-01: %v", err)
	}
	if len(renewRes.Succeeded) != 1 || renewRes.Succeeded[0].Result != define.NginxCertOutcomeUpdated || !renewRes.Reloaded {
		t.Fatalf("unexpected HTTP-01 renew result: %+v", renewRes)
	}
}
