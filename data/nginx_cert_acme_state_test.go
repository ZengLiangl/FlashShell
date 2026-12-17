package data

import (
	"os"
	"runtime"
	"testing"

	"FlashDock/define"
)

func TestNginxCertACMEStateStoreRoundTrip(t *testing.T) {
	t.Setenv(ConfigHomeEnv, t.TempDir())
	store := NewNginxCertACMEStateStore()

	initial, err := store.Get()
	if err != nil {
		t.Fatalf("Get initial: %v", err)
	}
	if initial.CADir != define.NginxCertACMEProdDirectory {
		t.Fatalf("default CADir = %q", initial.CADir)
	}

	err = store.Update(func(state *NginxCertACMEState) error {
		state.Email = "admin@example.com"
		state.CADir = define.NginxCertACMEStagingDirectory
		state.Providers = append(state.Providers, NginxCertACMEDNSProvider{
			ID:              "dns_1",
			Name:            "CF",
			Type:            define.NginxCertDNSProviderCloudflare,
			EncryptedConfig: "enc-payload",
		})
		key := NginxCertACMECertificateKey("m1", "cert1")
		state.Certificates[key] = NginxCertACMECertificate{
			MachineID:     "m1",
			CertificateID: "cert1",
			CertPath:      "/etc/nginx/ssl/a.crt",
			KeyPath:       "/etc/nginx/ssl/a.key",
			ProviderID:    "dns_1",
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	loaded, err := store.Get()
	if err != nil {
		t.Fatalf("Get after update: %v", err)
	}
	if loaded.Email != "admin@example.com" || loaded.CADir != define.NginxCertACMEStagingDirectory {
		t.Fatalf("unexpected state: %+v", loaded)
	}
	if len(loaded.Providers) != 1 || loaded.Providers[0].ID != "dns_1" {
		t.Fatalf("unexpected providers: %+v", loaded.Providers)
	}
	if _, ok := loaded.Certificates["m1|cert1"]; !ok {
		t.Fatalf("expected certificate record m1|cert1")
	}

	path, err := store.FilePath()
	if err != nil {
		t.Fatalf("FilePath: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("Stat: %v", err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("expected 0600 permissions, got %o", info.Mode().Perm())
		}
	}

	if err := os.WriteFile(path, []byte("{corrupt"), 0600); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	if _, err := store.Get(); define.NginxCertCodeFromError(err) != define.NginxCertErrStateCorrupt {
		t.Fatalf("expected state corrupt error, got %v", err)
	}
}
