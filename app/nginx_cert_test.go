package app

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
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"FlashDock/data"
	"FlashDock/define"
	"FlashDock/machine"
)

type nginxCertAppTestRunner struct {
	probeOut string
	entered  chan struct{}
	release  chan struct{}
}

func (r *nginxCertAppTestRunner) Run(ctx context.Context, _ string, _ int) ([]byte, int, bool, error) {
	if r.entered != nil {
		select {
		case r.entered <- struct{}{}:
		default:
		}
	}
	if r.release != nil {
		select {
		case <-r.release:
		case <-ctx.Done():
			return nil, 255, false, ctx.Err()
		}
	}
	return []byte(r.probeOut), 0, false, nil
}

func newNginxCertTestApp(t *testing.T) (*App, string) {
	t.Helper()
	t.Setenv(data.ConfigHomeEnv, t.TempDir())
	dir := t.TempDir()
	gcm := data.NewGlobalConfigManager(filepath.Join(dir, "global_config.yaml"))
	if err := gcm.SaveGlobalConfig(&data.GlobalConfig{
		AppId:       "com.flashshell.test",
		WindowsName: "FlashShell",
		WorkPaths:   map[string]string{},
	}); err != nil {
		t.Fatalf("save global config: %v", err)
	}
	cm := data.NewConfigManager(filepath.Join(dir, "config.yaml"), nil)
	cm.SetGlobalConfigManagerForTest(gcm)
	m := &define.Machine{
		ID:      "machine-nginx-1",
		Name:    "nginx-host",
		KeyFile: "/home/tester/.ssh/id_ed25519",
	}
	if err := m.SetSensitiveData(&define.SensitiveData{
		Host:     "203.0.113.10",
		Port:     22,
		User:     "root",
		Password: "not-logged",
	}); err != nil {
		t.Fatalf("set sensitive data: %v", err)
	}
	if err := cm.AddMachineToGlobal(m); err != nil {
		t.Fatalf("add machine: %v", err)
	}
	app := NewApp("")
	app.configManager = cm
	return app, m.ID
}

func seedNginxCertStateAbsent(t *testing.T, app *App, machineID string) {
	t.Helper()
	stored := app.configManager.GetMachineFromGlobal(machineID)
	if stored == nil {
		t.Fatalf("machine %s not found", machineID)
	}
	fingerprint, err := data.NginxCertConnectionFingerprint(stored)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	err = app.nginxCertRuntimeState().store.Update(machineID, func(state *define.NginxCertMachineState) error {
		state.ConnectionFingerprint = fingerprint
		state.Capability = define.NginxCertCapability{
			State:     define.NginxCertCapabilityAbsent,
			MachineID: machineID,
		}
		state.Snapshot = nil
		return nil
	})
	if err != nil {
		t.Fatalf("seed absent state: %v", err)
	}
}

func TestNginxCertAbsentFastPathDoesNotCallRemote(t *testing.T) {
	app, machineID := newNginxCertTestApp(t)
	seedNginxCertStateAbsent(t, app, machineID)

	var factoryCalls atomic.Int32
	app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
		factoryCalls.Add(1)
		return &nginxCertAppTestRunner{}, func() {}, nil
	}

	view, err := app.GetNginxCertView(machineID)
	if err != nil {
		t.Fatalf("GetNginxCertView: %v", err)
	}
	if view.Capability.State != define.NginxCertCapabilityAbsent {
		t.Fatalf("view state = %q, want absent", view.Capability.State)
	}

	view, err = app.DetectNginxCerts(machineID)
	if err != nil {
		t.Fatalf("DetectNginxCerts: %v", err)
	}
	if view.Capability.State != define.NginxCertCapabilityAbsent {
		t.Fatalf("detect state = %q, want absent", view.Capability.State)
	}

	view, err = app.RefreshNginxCerts(machineID)
	if err != nil {
		t.Fatalf("RefreshNginxCerts: %v", err)
	}
	if view.Capability.State != define.NginxCertCapabilityAbsent {
		t.Fatalf("refresh state = %q, want absent", view.Capability.State)
	}

	_, err = app.RenewNginxCerts(machineID, define.NginxCertRenewRequest{MachineID: machineID})
	if err == nil {
		t.Fatal("renew on absent cache should return error")
	}
	if !strings.Contains(err.Error(), define.NginxCertErrAbsent) {
		t.Fatalf("renew error = %v, want nginx_absent", err)
	}

	// 反复打开/调用本地入口也不得触发远端工厂。
	for i := 0; i < 20; i++ {
		if _, err := app.GetNginxCertView(machineID); err != nil {
			t.Fatalf("GetNginxCertView loop: %v", err)
		}
	}
	if got := factoryCalls.Load(); got != 0 {
		t.Fatalf("absent fast path triggered remote runner factory %d times, want 0", got)
	}

	// 连接指纹不匹配时视图返回 unknown，不沿用旧快照。
	_ = app.nginxCertRuntimeState().store.Update(machineID, func(state *define.NginxCertMachineState) error {
		state.ConnectionFingerprint = "sha256:different"
		state.Capability = define.NginxCertCapability{
			State:          define.NginxCertCapabilityPresent,
			MachineID:      machineID,
			Version:        "1.24.0",
			Running:        true,
			HasCertbot:     true,
			CertbotVersion: "2.9.0",
		}
		state.Snapshot = &define.NginxCertSnapshot{
			ServerTime:   100,
			ScannedAt:    100,
			SnapshotTime: 200,
			Certificates: []define.NginxCertItem{{ID: "stale"}},
		}
		return nil
	})
	view, err = app.GetNginxCertView(machineID)
	if err != nil {
		t.Fatalf("GetNginxCertView after fingerprint mismatch: %v", err)
	}
	if view.Capability.State != define.NginxCertCapabilityUnknown || len(view.Certificates) != 0 {
		t.Fatalf("fingerprint mismatch view = %#v", view)
	}
	if got := factoryCalls.Load(); got != 0 {
		t.Fatalf("local view mismatch must not create SSH, factory calls=%d", got)
	}
}

func TestNginxCertSingleFlight(t *testing.T) {
	app, machineID := newNginxCertTestApp(t)
	runner := &nginxCertAppTestRunner{
		probeOut: "__FS_NGINX_PROBE__\nbinary=\nrunning=0\nversion_raw=\nvinfo=\nuid=1000\nprivilege=user\ncertbot=\ncertbot_version=\nserver_time=1700000000\n__FS_NGINX_PROBE_END__\n",
		entered:  make(chan struct{}, 1),
		release:  make(chan struct{}),
	}
	app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
		return runner, func() {}, nil
	}

	type result struct {
		view *define.NginxCertView
		err  error
	}
	done := make(chan result, 1)
	go func() {
		view, err := app.DetectNginxCerts(machineID)
		done <- result{view: view, err: err}
	}()
	select {
	case <-runner.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first operation did not enter remote probe")
	}

	_, err := app.DetectNginxCerts(machineID)
	if err == nil || !strings.Contains(err.Error(), define.NginxCertErrOperationInFlight) {
		t.Fatalf("second concurrent operation error = %v, want operation_in_progress", err)
	}
	close(runner.release)
	select {
	case first := <-done:
		if first.err != nil {
			t.Fatalf("first operation failed: %v", first.err)
		}
		if first.view == nil || first.view.Capability.State != define.NginxCertCapabilityAbsent {
			t.Fatalf("first operation result = %#v", first.view)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first operation did not finish")
	}

	// 操作结束后应释放 single-flight；Recheck 会强制重新探测，可验证锁已释放。
	capability, err := app.RecheckNginxCertCapability(machineID)
	if err != nil {
		t.Fatalf("Recheck after first operation: %v", err)
	}
	if capability.State != define.NginxCertCapabilityAbsent {
		t.Fatalf("state after first operation = %q", capability.State)
	}
}

func nginxCertTestItem(id, state string, renewable, cooling bool, notAfter int64) define.NginxCertItem {
	return define.NginxCertItem{
		ID:          id,
		CertPath:    "/etc/letsencrypt/live/" + id + "/fullchain.pem",
		Lineage:     id,
		State:       state,
		Renewable:   renewable,
		CoolingDown: cooling,
		NotAfter:    notAfter,
		DaysLeft:    int(notAfter / 1000),
	}
}

func TestSelectNginxCertRenewTargets(t *testing.T) {
	items := []define.NginxCertItem{
		nginxCertTestItem("a", define.NginxCertStateExpiring, true, false, 200),
		nginxCertTestItem("b", define.NginxCertStateValid, true, false, 500),
		nginxCertTestItem("c", define.NginxCertStateExpiring, true, true, 50),
		nginxCertTestItem("d", define.NginxCertStateExpired, false, false, 10),
		nginxCertTestItem("e", define.NginxCertStateExpired, true, false, 100),
	}

	selection, err := selectNginxCertRenewTargets(items, define.NginxCertRenewRequest{})
	if err != nil {
		t.Fatalf("batch selection: %v", err)
	}
	if len(selection.Targets) != 2 || selection.Targets[0].ID != "e" || selection.Targets[1].ID != "a" {
		t.Fatalf("batch targets = %#v", selection.Targets)
	}
	if len(selection.Skipped) != 0 {
		t.Fatalf("unexpected skipped: %#v", selection.Skipped)
	}

	if _, err := selectNginxCertRenewTargets(items, define.NginxCertRenewRequest{Force: true}); err == nil || define.NginxCertCodeFromError(err) != define.NginxCertErrInvalidRequest {
		t.Fatalf("force batch error = %v", err)
	}

	noneDue := []define.NginxCertItem{nginxCertTestItem("x", define.NginxCertStateValid, true, false, 500)}
	if _, err := selectNginxCertRenewTargets(noneDue, define.NginxCertRenewRequest{}); err == nil || define.NginxCertCodeFromError(err) != define.NginxCertErrNoDueCertificates {
		t.Fatalf("none due error = %v", err)
	}

	// 显式指定但未到期且未强制：跳过并要求确认。
	selection, err = selectNginxCertRenewTargets(items, define.NginxCertRenewRequest{CertIDs: []string{"b"}})
	if err != nil {
		t.Fatalf("explicit selection: %v", err)
	}
	if len(selection.Targets) != 0 || len(selection.Skipped) != 1 || selection.Skipped[0].Code != define.NginxCertErrForceRequired {
		t.Fatalf("explicit non-due selection = %#v skipped=%#v", selection.Targets, selection.Skipped)
	}

	// 显式指定未到期并强制：允许。
	selection, err = selectNginxCertRenewTargets(items, define.NginxCertRenewRequest{CertIDs: []string{"b"}, Force: true})
	if err != nil || len(selection.Targets) != 1 || selection.Targets[0].ID != "b" {
		t.Fatalf("explicit force selection = %#v err=%v", selection.Targets, err)
	}

	// 冷却中的到期证书：批量排除，但行内显式允许（确认由前端完成）。
	selection, err = selectNginxCertRenewTargets(items, define.NginxCertRenewRequest{CertIDs: []string{"c"}})
	if err != nil || len(selection.Targets) != 1 || selection.Targets[0].ID != "c" {
		t.Fatalf("explicit cooling selection = %#v err=%v", selection.Targets, err)
	}

	// 不存在的 ID：跳过而不是整体失败。
	selection, err = selectNginxCertRenewTargets(items, define.NginxCertRenewRequest{CertIDs: []string{"missing"}})
	if err != nil || len(selection.Skipped) != 1 || selection.Skipped[0].Code != define.NginxCertErrCertNotFound {
		t.Fatalf("missing selection = %#v err=%v", selection.Skipped, err)
	}

	// 批量超过 50 张时只处理 50 张，其余进入 skipped。
	many := make([]define.NginxCertItem, 0, 55)
	for i := 0; i < 55; i++ {
		id := fmt.Sprintf("cert-%02d", i)
		many = append(many, nginxCertTestItem(id, define.NginxCertStateExpiring, true, false, int64(1000+i)))
	}
	selection, err = selectNginxCertRenewTargets(many, define.NginxCertRenewRequest{})
	if err != nil {
		t.Fatalf("many selection: %v", err)
	}
	if len(selection.Targets) != define.NginxCertMaxRenewTargets || len(selection.Skipped) != 5 {
		t.Fatalf("limit selection targets=%d skipped=%d", len(selection.Targets), len(selection.Skipped))
	}
	for _, skipped := range selection.Skipped {
		if skipped.Code != define.NginxCertErrMaxTargetsExceeded {
			t.Fatalf("limit skip code = %q", skipped.Code)
		}
	}
}

func nginxCertAppTestPEM(t *testing.T, notBefore, notAfter time.Time, dnsNames []string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(0x5678),
		Subject:               pkix.Name{CommonName: dnsNames[0]},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		DNSNames:              dnsNames,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func nginxCertAppFrame(kind string, idx int, path, canonical, errText string, data []byte) string {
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

const nginxCertAppConfigBody = `# configuration file /etc/nginx/nginx.conf:
http {
  server {
    server_name example.com;
    ssl_certificate /etc/nginx/certs/site.pem;
    ssl_certificate_key /etc/nginx/certs/site.key;
  }
}
`
const nginxCertAppRenewalBody = `cert = /etc/letsencrypt/live/example.com/cert.pem
fullchain = /etc/letsencrypt/live/example.com/fullchain.pem
[renewalparams]
authenticator = nginx
`

func nginxCertAppProbeOutput(serverTime int64) string {
	return fmt.Sprintf(`__FS_NGINX_PROBE__
binary=/usr/sbin/nginx
running=1
version_raw=nginx version: nginx/1.24.0
vinfo=nginx version: nginx/1.24.0 --prefix=/etc/nginx --conf-path=/etc/nginx/nginx.conf
uid=1000
privilege=sudo
certbot=/usr/bin/certbot
certbot_version=certbot 2.9.0
server_time=%d
__FS_NGINX_PROBE_END__
`, serverTime)
}

type nginxCertAppRenewRunner struct {
	oldPEM, newPEM       []byte
	oldServer, newServer int64
	unchanged            bool
	testExit             int
	reloadExit           int

	scanRound    int
	certbotCalls int
	testCalls    int
	reloadCalls  int
}

func (r *nginxCertAppRenewRunner) scanPEM(round int) []byte {
	if !r.unchanged && round >= 2 {
		return r.newPEM
	}
	return r.oldPEM
}

func (r *nginxCertAppRenewRunner) scanOutput(serverTime int64, pemData []byte) string {
	var b strings.Builder
	b.WriteString("__FS_NGINX_SCAN_BEGIN__\n")
	b.WriteString("server_time=" + strconv.FormatInt(serverTime, 10) + "\n")
	b.WriteString("config_rc=0\n")
	b.WriteString(nginxCertAppFrame("config", 0, "", "", "", []byte(nginxCertAppConfigBody)))
	b.WriteString(nginxCertAppFrame("renewal", 0, "/etc/letsencrypt/renewal/example.com.conf", "", "", []byte(nginxCertAppRenewalBody)))
	b.WriteString("__FS_NGINX_SCAN_END__\n")
	return b.String()
}

func (r *nginxCertAppRenewRunner) readScanOutput(pemData []byte) string {
	var b strings.Builder
	b.WriteString("__FS_NGINX_READ_BEGIN__\n")
	b.WriteString(nginxCertAppFrame("cert", 0, "/etc/nginx/certs/site.pem",
		"/etc/letsencrypt/archive/example.com/fullchain1.pem", "", pemData))
	b.WriteString(nginxCertAppFrame("ref", 0, "/etc/letsencrypt/live/example.com/fullchain.pem",
		"/etc/letsencrypt/archive/example.com/fullchain1.pem", "", nil))
	b.WriteString(nginxCertAppFrame("ref", 1, "/etc/letsencrypt/live/example.com/cert.pem",
		"/etc/letsencrypt/archive/example.com/cert1.pem", "", nil))
	b.WriteString("__FS_NGINX_READ_END__\n")
	return b.String()
}

func (r *nginxCertAppRenewRunner) postFingerprintOutput(pemData []byte) string {
	var b strings.Builder
	b.WriteString("__FS_NGINX_READ_BEGIN__\n")
	b.WriteString(nginxCertAppFrame("cert", 0, "/etc/nginx/certs/site.pem", "/etc/nginx/certs/site.pem", "", pemData))
	b.WriteString("__FS_NGINX_READ_END__\n")
	return b.String()
}

func (r *nginxCertAppRenewRunner) Run(_ context.Context, script string, _ int) ([]byte, int, bool, error) {
	switch {
	case strings.Contains(script, "__FS_NGINX_SCAN_BEGIN__"):
		r.scanRound++
		serverTime := r.oldServer
		if !r.unchanged && r.scanRound >= 2 {
			serverTime = r.newServer
		}
		return []byte(r.scanOutput(serverTime, r.scanPEM(r.scanRound))), 0, false, nil
	case strings.Contains(script, "renew --cert-name"):
		r.certbotCalls++
		return []byte("Successfully renewed certificate example.com"), 0, false, nil
	case strings.Contains(script, " -s reload"):
		r.reloadCalls++
		return []byte(""), r.reloadExit, false, nil
	case strings.Contains(script, " -t "):
		r.testCalls++
		if r.testExit != 0 {
			return []byte("nginx: [emerg] invalid configuration"), r.testExit, false, nil
		}
		return []byte("nginx: configuration file /etc/nginx/nginx.conf test is successful"), 0, false, nil
	case strings.Contains(script, "emit_ref ref"):
		return []byte(r.readScanOutput(r.scanPEM(r.scanRound))), 0, false, nil
	case strings.Contains(script, "__FS_NGINX_READ_BEGIN__"):
		pemData := r.newPEM
		if r.unchanged {
			pemData = r.oldPEM
		}
		return []byte(r.postFingerprintOutput(pemData)), 0, false, nil
	case strings.Contains(script, "__FS_NGINX_PROBE__"):
		return []byte(nginxCertAppProbeOutput(r.oldServer)), 0, false, nil
	default:
		return []byte("unexpected script: " + script), 1, false, nil
	}
}

func TestRenewNginxCertsOrchestration(t *testing.T) {
	oldServer := int64(2_000_000_000)
	newServer := oldServer + 60
	oldPEM := nginxCertAppTestPEM(t,
		time.Unix(oldServer-60*86400, 0),
		time.Unix(oldServer+10*86400, 0),
		[]string{"example.com"},
	)
	newPEM := nginxCertAppTestPEM(t,
		time.Unix(newServer-86400, 0),
		time.Unix(newServer+80*86400, 0),
		[]string{"example.com"},
	)

	t.Run("updated reloads once and refreshes snapshot", func(t *testing.T) {
		app, machineID := newNginxCertTestApp(t)
		runner := &nginxCertAppRenewRunner{oldPEM: oldPEM, newPEM: newPEM, oldServer: oldServer, newServer: newServer}
		app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
			return runner, func() {}, nil
		}
		result, err := app.RenewNginxCerts(machineID, define.NginxCertRenewRequest{MachineID: machineID})
		if err != nil {
			t.Fatalf("RenewNginxCerts: %v", err)
		}
		if len(result.Succeeded) != 1 || result.Succeeded[0].Result != define.NginxCertOutcomeUpdated {
			t.Fatalf("result outcomes = %#v", result)
		}
		if result.Reloaded != true || result.ReloadError != "" || !result.Refreshed || result.RefreshError != "" {
			t.Fatalf("reload/refresh fields = %#v", result)
		}
		if runner.certbotCalls != 1 || runner.testCalls != 1 || runner.reloadCalls != 1 {
			t.Fatalf("calls certbot=%d test=%d reload=%d", runner.certbotCalls, runner.testCalls, runner.reloadCalls)
		}
		view, err := app.GetNginxCertView(machineID)
		if err != nil {
			t.Fatalf("GetNginxCertView: %v", err)
		}
		if view.Capability.State != define.NginxCertCapabilityPresent || len(view.Certificates) != 1 {
			t.Fatalf("view after renew = %#v", view)
		}
		item := view.Certificates[0]
		if item.State != define.NginxCertStateValid || item.DaysLeft != 80 || !item.Renewable {
			t.Fatalf("refreshed item = %#v", item)
		}
		if item.LastAttemptAt <= 0 || item.LastAttemptError != "" || item.CoolingDown {
			t.Fatalf("attempt metadata = %#v", item)
		}
	})

	t.Run("nginx -t failure does not reload", func(t *testing.T) {
		app, machineID := newNginxCertTestApp(t)
		runner := &nginxCertAppRenewRunner{oldPEM: oldPEM, newPEM: newPEM, oldServer: oldServer, newServer: newServer, testExit: 1}
		app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
			return runner, func() {}, nil
		}
		result, err := app.RenewNginxCerts(machineID, define.NginxCertRenewRequest{MachineID: machineID})
		if err != nil {
			t.Fatalf("RenewNginxCerts: %v", err)
		}
		if result.Reloaded || result.ReloadError == "" || !strings.Contains(result.ReloadError, define.NginxCertErrTestFailed) {
			t.Fatalf("reload fields = %#v", result)
		}
		if runner.testCalls != 1 || runner.reloadCalls != 0 {
			t.Fatalf("calls test=%d reload=%d, want 1/0", runner.testCalls, runner.reloadCalls)
		}
		if len(result.Succeeded) != 1 || result.Succeeded[0].Result != define.NginxCertOutcomeUpdated {
			t.Fatalf("outcomes = %#v", result.Succeeded)
		}
	})

	t.Run("unchanged certificate skips nginx test and reload", func(t *testing.T) {
		app, machineID := newNginxCertTestApp(t)
		runner := &nginxCertAppRenewRunner{oldPEM: oldPEM, newPEM: newPEM, oldServer: oldServer, newServer: newServer, unchanged: true}
		app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
			return runner, func() {}, nil
		}
		result, err := app.RenewNginxCerts(machineID, define.NginxCertRenewRequest{MachineID: machineID})
		if err != nil {
			t.Fatalf("RenewNginxCerts: %v", err)
		}
		if len(result.Succeeded) != 1 || result.Succeeded[0].Result != define.NginxCertOutcomeUnchanged {
			t.Fatalf("outcomes = %#v", result.Succeeded)
		}
		if result.Reloaded || result.ReloadError != "" || runner.testCalls != 0 || runner.reloadCalls != 0 {
			t.Fatalf("reload fields=%#v calls test=%d reload=%d", result, runner.testCalls, runner.reloadCalls)
		}
		view, err := app.GetNginxCertView(machineID)
		if err != nil {
			t.Fatalf("GetNginxCertView: %v", err)
		}
		if len(view.Certificates) != 1 || view.Certificates[0].State != define.NginxCertStateExpiring {
			t.Fatalf("unchanged refreshed item = %#v", view.Certificates)
		}
	})
}

type nginxCertAppIssueRunner struct {
	oldPEM, newPEM       []byte
	oldServer, newServer int64
	lineage              string
	issued               bool
	issueExit            int

	probeCalls    int
	scanCalls     int
	certbotCalls  int
	takeoverCalls int
	rollbackCalls int
	testCalls     int
	reloadCalls   int
	testExit      int
}

func (r *nginxCertAppIssueRunner) currentPEM() []byte {
	if r.issued {
		return r.newPEM
	}
	return r.oldPEM
}

func (r *nginxCertAppIssueRunner) currentServerTime() int64 {
	if r.issued {
		return r.newServer
	}
	return r.oldServer
}

func (r *nginxCertAppIssueRunner) scanOutput() string {
	var b strings.Builder
	b.WriteString("__FS_NGINX_SCAN_BEGIN__\n")
	b.WriteString("server_time=" + strconv.FormatInt(r.currentServerTime(), 10) + "\n")
	b.WriteString("config_rc=0\n")
	b.WriteString(nginxCertAppFrame("config", 0, "", "", "", []byte(nginxCertAppConfigBody)))
	if r.issued {
		renewal := fmt.Sprintf("cert = /etc/letsencrypt/live/%s/cert.pem\nfullchain = /etc/letsencrypt/live/%s/fullchain.pem\n[renewalparams]\nauthenticator = nginx\n", r.lineage, r.lineage)
		b.WriteString(nginxCertAppFrame("renewal", 0, "/etc/letsencrypt/renewal/"+r.lineage+".conf", "", "", []byte(renewal)))
	}
	b.WriteString("__FS_NGINX_SCAN_END__\n")
	return b.String()
}

func (r *nginxCertAppIssueRunner) readOutput() string {
	var b strings.Builder
	b.WriteString("__FS_NGINX_READ_BEGIN__\n")
	canonical := "/etc/nginx/certs/site.pem"
	if r.issued {
		canonical = "/etc/letsencrypt/archive/" + r.lineage + "/fullchain1.pem"
	}
	b.WriteString(nginxCertAppFrame("cert", 0, "/etc/nginx/certs/site.pem", canonical, "", r.currentPEM()))
	if r.issued {
		b.WriteString(nginxCertAppFrame("ref", 0, "/etc/letsencrypt/live/"+r.lineage+"/fullchain.pem",
			"/etc/letsencrypt/archive/"+r.lineage+"/fullchain1.pem", "", nil))
		b.WriteString(nginxCertAppFrame("ref", 1, "/etc/letsencrypt/live/"+r.lineage+"/cert.pem",
			"/etc/letsencrypt/archive/"+r.lineage+"/cert1.pem", "", nil))
	}
	b.WriteString("__FS_NGINX_READ_END__\n")
	return b.String()
}

func (r *nginxCertAppIssueRunner) Run(_ context.Context, script string, _ int) ([]byte, int, bool, error) {
	switch {
	case strings.Contains(script, "__FS_NGINX_PROBE__"):
		r.probeCalls++
		return []byte(nginxCertAppProbeOutput(r.oldServer)), 0, false, nil
	case strings.Contains(script, "__FS_NGINX_SCAN_BEGIN__"):
		r.scanCalls++
		return []byte(r.scanOutput()), 0, false, nil
	case strings.Contains(script, "certonly --nginx"):
		r.certbotCalls++
		if r.issueExit != 0 {
			return []byte("Some challenges have failed."), r.issueExit, false, nil
		}
		r.issued = true
		return []byte("Successfully received certificate."), 0, false, nil
	case strings.Contains(script, "__FS_ROLLBACK_OK__"):
		r.rollbackCalls++
		return []byte("__FS_ROLLBACK_OK__\n"), 0, false, nil
	case strings.Contains(script, "__FS_TAKEOVER_OK__"):
		r.takeoverCalls++
		return []byte("__FS_TAKEOVER_OK__\n"), 0, false, nil
	case strings.Contains(script, " -s reload"):
		r.reloadCalls++
		return []byte(""), 0, false, nil
	case strings.Contains(script, " -t "):
		r.testCalls++
		if r.testExit != 0 {
			return []byte("nginx: [emerg] invalid configuration"), r.testExit, false, nil
		}
		return []byte("nginx: configuration file /etc/nginx/nginx.conf test is successful"), 0, false, nil
	case strings.Contains(script, "__FS_NGINX_READ_BEGIN__"):
		return []byte(r.readOutput()), 0, false, nil
	default:
		return []byte("unexpected script: " + script), 1, false, nil
	}
}

func TestIssueNginxCertOrchestration(t *testing.T) {
	oldServer := int64(2_000_000_000)
	newServer := oldServer + 60
	oldPEM := nginxCertAppTestPEM(t,
		time.Unix(oldServer-60*86400, 0),
		time.Unix(oldServer+10*86400, 0),
		[]string{"example.com", "www.example.com"},
	)
	newPEM := nginxCertAppTestPEM(t,
		time.Unix(newServer-86400, 0),
		time.Unix(newServer+80*86400, 0),
		[]string{"example.com", "www.example.com"},
	)
	lineage := machine.NginxCertIssueLineageName("/etc/nginx/certs/site.pem")

	t.Run("issue and takeover become certbot managed", func(t *testing.T) {
		app, machineID := newNginxCertTestApp(t)
		runner := &nginxCertAppIssueRunner{
			oldPEM: oldPEM, newPEM: newPEM, oldServer: oldServer, newServer: newServer, lineage: lineage,
		}
		app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
			return runner, func() {}, nil
		}
		result, err := app.IssueNginxCert(machineID, define.NginxCertIssueRequest{MachineID: machineID, CertID: "dummy"})
		if err == nil {
			// 先用错误的 certId 触发一次，确认会拒绝；随后用真实 ID 继续。
			t.Fatalf("wrong cert id should fail, got result %#v", result)
		}
		if !strings.Contains(err.Error(), define.NginxCertErrCertNotFound) {
			t.Fatalf("wrong cert id error = %v", err)
		}
		if runner.certbotCalls != 0 || runner.takeoverCalls != 0 {
			t.Fatalf("wrong cert id must not start certbot/takeover")
		}

		// 第一次错误的 certId 会让缓存写入 fresh 快照；重新用真实 ID 操作即可。
		// 从第一次扫描中可推算出 ID，但更简单：调用 GetNginxCertView 取回真实 ID。
		view, err := app.GetNginxCertView(machineID)
		if err != nil || view == nil || len(view.Certificates) != 1 {
			t.Fatalf("view before issue: %#v err=%v", view, err)
		}
		certID := view.Certificates[0].ID
		if !view.Certificates[0].CanIssue {
			t.Fatalf("certificate should be issuable: %#v", view.Certificates[0])
		}
		result, err = app.IssueNginxCert(machineID, define.NginxCertIssueRequest{MachineID: machineID, CertID: certID})
		if err != nil {
			t.Fatalf("IssueNginxCert: %v", err)
		}
		if !result.Issued || !result.Reloaded || !result.Refreshed || result.ReloadError != "" || result.RefreshError != "" {
			t.Fatalf("result = %#v", result)
		}
		if result.Lineage != lineage {
			t.Fatalf("lineage = %q, want %q", result.Lineage, lineage)
		}
		if result.BackupCertPath == "" || result.BackupKeyPath == "" {
			t.Fatalf("backup paths missing: %#v", result)
		}
		if runner.certbotCalls != 1 || runner.takeoverCalls != 1 || runner.rollbackCalls != 0 || runner.testCalls != 1 || runner.reloadCalls != 1 {
			t.Fatalf("calls: certbot=%d takeover=%d rollback=%d test=%d reload=%d",
				runner.certbotCalls, runner.takeoverCalls, runner.rollbackCalls, runner.testCalls, runner.reloadCalls)
		}
		view, err = app.GetNginxCertView(machineID)
		if err != nil || view == nil || len(view.Certificates) != 1 {
			t.Fatalf("view after issue: %#v err=%v", view, err)
		}
		item := view.Certificates[0]
		if !item.Renewable || item.Backend != define.NginxCertBackendCertbot || item.Lineage != lineage || item.CanIssue {
			t.Fatalf("item after issue = %#v", item)
		}
		if item.State != define.NginxCertStateValid || item.DaysLeft != 80 {
			t.Fatalf("new certificate state=%q days=%d", item.State, item.DaysLeft)
		}
	})

	t.Run("nginx test failure rolls back", func(t *testing.T) {
		app, machineID := newNginxCertTestApp(t)
		runner := &nginxCertAppIssueRunner{
			oldPEM: oldPEM, newPEM: newPEM, oldServer: oldServer, newServer: newServer, lineage: lineage, testExit: 1,
		}
		app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
			return runner, func() {}, nil
		}
		view, err := app.DetectNginxCerts(machineID)
		if err != nil || len(view.Certificates) != 1 {
			t.Fatalf("detect before issue: view=%#v err=%v", view, err)
		}
		certID := view.Certificates[0].ID
		_, err = app.IssueNginxCert(machineID, define.NginxCertIssueRequest{MachineID: machineID, CertID: certID})
		if err == nil {
			t.Fatal("nginx -t failure should fail issue")
		}
		if !strings.Contains(err.Error(), define.NginxCertErrTestFailed) {
			t.Fatalf("issue error = %v", err)
		}
		if runner.rollbackCalls != 1 || runner.reloadCalls != 0 {
			t.Fatalf("calls: rollback=%d reload=%d", runner.rollbackCalls, runner.reloadCalls)
		}
	})

	t.Run("certbot failure stops before takeover", func(t *testing.T) {
		app, machineID := newNginxCertTestApp(t)
		runner := &nginxCertAppIssueRunner{
			oldPEM: oldPEM, newPEM: newPEM, oldServer: oldServer, newServer: newServer, lineage: lineage, issueExit: 1,
		}
		app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
			return runner, func() {}, nil
		}
		view, err := app.DetectNginxCerts(machineID)
		if err != nil || len(view.Certificates) != 1 {
			t.Fatalf("detect before issue: view=%#v err=%v", view, err)
		}
		_, err = app.IssueNginxCert(machineID, define.NginxCertIssueRequest{MachineID: machineID, CertID: view.Certificates[0].ID})
		if err == nil {
			t.Fatal("certbot failure should fail issue")
		}
		if !strings.Contains(err.Error(), define.NginxCertErrCertbotFailed) {
			t.Fatalf("issue error = %v", err)
		}
		if runner.takeoverCalls != 0 || runner.testCalls != 0 || runner.reloadCalls != 0 {
			t.Fatalf("certbot failure must not take over or reload")
		}
	})
}

func nginxCertAppProbeOutputWithCertbot(serverTime int64, hasCertbot bool, privilege string) string {
	certbotPath := ""
	certbotVersion := ""
	hasLine := "certbot="
	if hasCertbot {
		certbotPath = "/usr/bin/certbot"
		certbotVersion = "certbot 2.9.0"
		hasLine = "certbot=" + certbotPath
	}
	return fmt.Sprintf(`__FS_NGINX_PROBE__
binary=/usr/sbin/nginx
running=1
version_raw=nginx version: nginx/1.18.0
vinfo=nginx version: nginx/1.18.0 --prefix=/etc/nginx --conf-path=/etc/nginx/nginx.conf
uid=0
privilege=%s
%s
certbot_version=%s
server_time=%d
__FS_NGINX_PROBE_END__
`, privilege, hasLine, certbotVersion, serverTime)
}

type nginxCertAppInstallRunner struct {
	oldPEM       []byte
	serverTime   int64
	hasCertbot   bool
	privilege    string
	installCalls int
	probeCalls   int
	scanCalls    int
}

func (r *nginxCertAppInstallRunner) Run(_ context.Context, script string, _ int) ([]byte, int, bool, error) {
	switch {
	case strings.Contains(script, "__FS_INSTALL_METHOD__"):
		r.installCalls++
		r.hasCertbot = true
		return []byte("__FS_INSTALL_METHOD__ apt-get\nSetting up certbot\n"), 0, false, nil
	case strings.Contains(script, "__FS_NGINX_PROBE__"):
		r.probeCalls++
		return []byte(nginxCertAppProbeOutputWithCertbot(r.serverTime, r.hasCertbot, r.privilege)), 0, false, nil
	case strings.Contains(script, "__FS_NGINX_SCAN_BEGIN__"):
		r.scanCalls++
		var b strings.Builder
		b.WriteString("__FS_NGINX_SCAN_BEGIN__\n")
		b.WriteString("server_time=" + strconv.FormatInt(r.serverTime, 10) + "\n")
		b.WriteString("config_rc=0\n")
		b.WriteString(nginxCertAppFrame("config", 0, "", "", "", []byte(nginxCertAppConfigBody)))
		b.WriteString("__FS_NGINX_SCAN_END__\n")
		return []byte(b.String()), 0, false, nil
	case strings.Contains(script, "__FS_NGINX_READ_BEGIN__"):
		var b strings.Builder
		b.WriteString("__FS_NGINX_READ_BEGIN__\n")
		b.WriteString(nginxCertAppFrame("cert", 0, "/etc/nginx/certs/site.pem", "/etc/nginx/certs/site.pem", "", r.oldPEM))
		b.WriteString("__FS_NGINX_READ_END__\n")
		return []byte(b.String()), 0, false, nil
	default:
		return []byte("unexpected script: " + script), 1, false, nil
	}
}

func TestInstallNginxCertbotFlow(t *testing.T) {
	serverTime := int64(2_000_000_000)
	oldPEM := nginxCertAppTestPEM(t,
		time.Unix(serverTime-60*86400, 0),
		time.Unix(serverTime+10*86400, 0),
		[]string{"example.com", "www.example.com"},
	)

	t.Run("installs certbot and refreshes eligibility", func(t *testing.T) {
		app, machineID := newNginxCertTestApp(t)
		runner := &nginxCertAppInstallRunner{oldPEM: oldPEM, serverTime: serverTime, privilege: "sudo"}
		app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
			return runner, func() {}, nil
		}
		result, err := app.InstallNginxCertbot(machineID)
		if err != nil {
			t.Fatalf("InstallNginxCertbot: %v", err)
		}
		if !result.Installed || result.AlreadyInstalled || result.Method != "apt-get" || !result.Refreshed || result.RefreshError != "" {
			t.Fatalf("install result = %#v", result)
		}
		if runner.installCalls != 1 || runner.probeCalls != 2 || runner.scanCalls != 1 {
			t.Fatalf("calls: install=%d probe=%d scan=%d", runner.installCalls, runner.probeCalls, runner.scanCalls)
		}
		view, err := app.GetNginxCertView(machineID)
		if err != nil || view == nil || !view.Capability.HasCertbot || len(view.Certificates) != 1 {
			t.Fatalf("view after install: %#v err=%v", view, err)
		}
		if !view.Certificates[0].CanIssue || view.Certificates[0].Reason == "" {
			t.Fatalf("certificate should become issuable after certbot install: %#v", view.Certificates[0])
		}
	})

	t.Run("already installed does not run package manager", func(t *testing.T) {
		app, machineID := newNginxCertTestApp(t)
		runner := &nginxCertAppInstallRunner{oldPEM: oldPEM, serverTime: serverTime, privilege: "root", hasCertbot: true}
		app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
			return runner, func() {}, nil
		}
		result, err := app.InstallNginxCertbot(machineID)
		if err != nil {
			t.Fatalf("InstallNginxCertbot: %v", err)
		}
		if result.Installed || !result.AlreadyInstalled || !result.Refreshed || runner.installCalls != 0 {
			t.Fatalf("already installed result=%#v installCalls=%d", result, runner.installCalls)
		}
	})

	t.Run("unprivileged user cannot install", func(t *testing.T) {
		app, machineID := newNginxCertTestApp(t)
		runner := &nginxCertAppInstallRunner{oldPEM: oldPEM, serverTime: serverTime, privilege: "user"}
		app.nginxCertRuntimeState().runnerFactory = func(*define.Machine) (machine.RemoteRunner, func(), error) {
			return runner, func() {}, nil
		}
		_, err := app.InstallNginxCertbot(machineID)
		if err == nil || !strings.Contains(err.Error(), define.NginxCertErrNotPrivileged) {
			t.Fatalf("unprivileged install error = %v", err)
		}
		if runner.installCalls != 0 {
			t.Fatalf("unprivileged install must not run package manager, calls=%d", runner.installCalls)
		}
	})
}
