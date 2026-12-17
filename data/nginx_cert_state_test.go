package data

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"FlashDock/define"
)

func nginxCertTestMachine(t *testing.T, host, user, password string) *define.Machine {
	t.Helper()
	m := &define.Machine{Name: "test-host", KeyFile: "/home/u/.ssh/id_ed25519"}
	if err := m.SetSensitiveData(&define.SensitiveData{
		Host:     host,
		Port:     22,
		User:     user,
		Password: password,
	}); err != nil {
		t.Fatalf("set sensitive data: %v", err)
	}
	return m
}

func TestNginxCertConnectionFingerprint(t *testing.T) {
	m := nginxCertTestMachine(t, "example.com", "root", "secret-one")
	base, err := NginxCertConnectionFingerprint(m)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	if !strings.HasPrefix(base, "sha256:") || len(base) != len("sha256:")+64 {
		t.Fatalf("unexpected fingerprint format: %q", base)
	}

	renamed := *m
	renamed.Name = "other-name"
	renamed.Tags = []string{"prod"}
	if got, _ := NginxCertConnectionFingerprint(&renamed); got != base {
		t.Fatal("rename/tags must not change connection fingerprint")
	}

	changedPassword := nginxCertTestMachine(t, "example.com", "root", "secret-two")
	if got, _ := NginxCertConnectionFingerprint(changedPassword); got != base {
		t.Fatal("password must not change connection fingerprint")
	}

	// 各项连接字段变化都必须使指纹失效。
	cases := []struct {
		name   string
		mutate func(*define.Machine)
	}{
		{"host", func(x *define.Machine) {
			_ = x.SetSensitiveData(&define.SensitiveData{Host: "other.example.com", Port: 22, User: "root"})
		}},
		{"port", func(x *define.Machine) {
			_ = x.SetSensitiveData(&define.SensitiveData{Host: "example.com", Port: 2222, User: "root"})
		}},
		{"user", func(x *define.Machine) {
			_ = x.SetSensitiveData(&define.SensitiveData{Host: "example.com", Port: 22, User: "ubuntu"})
		}},
		{"keyfile", func(x *define.Machine) { x.KeyFile = "/home/u/.ssh/other" }},
		{"identity", func(x *define.Machine) { x.IdentityID = "identity-1" }},
		{"proxyJump", func(x *define.Machine) { x.ProxyJump = "bastion" }},
		{"jumpChain", func(x *define.Machine) { x.JumpChain = []string{"bastion1", "bastion2"} }},
		{"proxy", func(x *define.Machine) {
			x.ProxyOverride = &define.MachineProxyOverride{Mode: "manual", Type: "http", Host: "proxy.local", Port: 7890, User: "pu"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changed := *m
			tc.mutate(&changed)
			got, err := NginxCertConnectionFingerprint(&changed)
			if err != nil {
				t.Fatalf("fingerprint: %v", err)
			}
			if got == base {
				t.Fatalf("%s change must invalidate fingerprint", tc.name)
			}
		})
	}

	if _, err := NginxCertConnectionFingerprint(nil); err == nil {
		t.Fatal("nil machine should error")
	}
}

func TestNginxCertStateStoreRoundTripAndForget(t *testing.T) {
	home := t.TempDir()
	t.Setenv(ConfigHomeEnv, home)
	store := NewNginxCertStateStore()
	path, err := store.FilePath()
	if err != nil {
		t.Fatalf("state path: %v", err)
	}
	if path != filepath.Join(home, "nginx_cert_state.json") {
		t.Fatalf("state path = %q", path)
	}

	snapshot := &define.NginxCertSnapshot{
		ServerTime:   1000,
		ScannedAt:    1000,
		SnapshotTime: 2000,
		Certificates: []define.NginxCertItem{{
			ID:          "abc",
			CertPath:    "/etc/letsencrypt/live/example.com/fullchain.pem",
			KeyPath:     "/etc/letsencrypt/live/example.com/privkey.pem",
			Domains:     []string{"example.com"},
			State:       define.NginxCertStateValid,
			DaysLeft:    42,
			Renewable:   true,
			Lineage:     "example.com",
			Fingerprint: "leaf-sha256",
		}},
	}
	err = store.Update("machine-1", func(state *define.NginxCertMachineState) error {
		state.ConnectionFingerprint = "sha256:fp1"
		state.Capability = define.NginxCertCapability{
			State:          define.NginxCertCapabilityPresent,
			MachineID:      "machine-1",
			Version:        "1.24.0",
			Privilege:      "sudo",
			HasCertbot:     true,
			CertbotVersion: "2.9.0",
		}
		state.Snapshot = snapshot
		return nil
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	entry, found, err := store.Get("machine-1")
	if err != nil || !found {
		t.Fatalf("get: found=%v err=%v", found, err)
	}
	if entry.ConnectionFingerprint != "sha256:fp1" || entry.RenewBeforeDays != define.NginxCertRenewBeforeDays {
		t.Fatalf("entry header = %#v", entry)
	}
	if entry.Snapshot == nil || len(entry.Snapshot.Certificates) != 1 {
		t.Fatalf("snapshot = %#v", entry.Snapshot)
	}
	gotCert := entry.Snapshot.Certificates[0]
	if gotCert.Lineage != "example.com" || gotCert.DaysLeft != 42 || !gotCert.Renewable {
		t.Fatalf("cert = %#v", gotCert)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	text := string(raw)
	for _, forbidden := range []string{"BEGIN CERTIFICATE", "BEGIN PRIVATE KEY", "password", "secret"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("state cache must not contain %q", forbidden)
		}
	}

	if err := store.Forget("machine-1"); err != nil {
		t.Fatalf("forget: %v", err)
	}
	if _, found, err := store.Get("machine-1"); err != nil || found {
		t.Fatalf("entry should be forgotten: found=%v err=%v", found, err)
	}
}

func TestNginxCertStateStoreCorruptFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv(ConfigHomeEnv, home)
	store := NewNginxCertStateStore()
	path, _ := store.FilePath()
	if err := os.WriteFile(path, []byte("{not-json"), 0644); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	_, _, err := store.Get("machine-1")
	if err == nil {
		t.Fatal("corrupt state should error")
	}
	if !IsNginxCertStateCorrupt(err) {
		t.Fatalf("error should carry corrupt code: %v", err)
	}
}
