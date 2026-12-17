package acmeclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"FlashDock/define"
)

func TestNormalizeDomains(t *testing.T) {
	got, err := NormalizeDomains([]string{"Example.COM.", "*.example.com", "example.com", "api.example.com"})
	if err != nil {
		t.Fatalf("NormalizeDomains failed: %v", err)
	}
	want := []string{"example.com", "*.example.com", "api.example.com"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}

	invalidCases := [][]string{
		{},
		{""},
		{"1.2.3.4"},
		{"2001:db8::1"},
		{"localhost"},
		{"*.*.example.com"},
		{"a.*.example.com"},
		{"bad_domain.example.com"},
	}
	for _, tc := range invalidCases {
		if _, err := NormalizeDomains(tc); err == nil {
			t.Fatalf("expected error for %v", tc)
		}
	}
}

func TestValidateProviderConfig(t *testing.T) {
	if err := ValidateProviderConfig(ProviderCloudflare, map[string]string{"apiToken": "tok"}); err != nil {
		t.Fatalf("cloudflare valid: %v", err)
	}
	if err := ValidateProviderConfig(ProviderCloudflare, map[string]string{}); err == nil {
		t.Fatalf("cloudflare missing token should fail")
	}
	if err := ValidateProviderConfig(ProviderAliDNS, map[string]string{"accessKeyId": "id", "accessKeySecret": "sec"}); err != nil {
		t.Fatalf("alidns valid: %v", err)
	}
	if err := ValidateProviderConfig(ProviderAliDNS, map[string]string{"accessKeyId": "id"}); err == nil {
		t.Fatalf("alidns missing secret should fail")
	}
	if err := ValidateProviderConfig(ProviderDNSPod, map[string]string{"apiId": "123", "apiToken": "tok"}); err != nil {
		t.Fatalf("dnspod valid: %v", err)
	}
	if err := ValidateProviderConfig(ProviderDNSPod, map[string]string{"apiId": "123"}); err == nil {
		t.Fatalf("dnspod missing token should fail")
	}
	if err := ValidateProviderConfig("unknown", map[string]string{}); err == nil {
		t.Fatalf("unknown provider should fail")
	}
}

func TestCloudflareProvider(t *testing.T) {
	var createdPayload map[string]any
	deletedPath := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":9109,"message":"bad token"}]}`))
			return
		}
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/zones"):
			if r.URL.Query().Get("name") == "example.com" {
				_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"zone-1","name":"example.com"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":true,"result":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/zones/zone-1/dns_records":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &createdPayload)
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"rec-99"}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/zones/zone-1/dns_records/rec-99":
			deletedPath = r.URL.Path
			_, _ = w.Write([]byte(`{"success":true,"result":{"id":"rec-99"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := newCloudflareProvider(map[string]string{"apiToken": "cf-secret-token"}, srv.URL, srv.Client())
	recID, err := p.AddTXT(context.Background(), "_acme-challenge.api.example.com", "challenge-val")
	if err != nil {
		t.Fatalf("AddTXT failed: %v", err)
	}
	if recID != "zone-1|rec-99" {
		t.Fatalf("unexpected record ID: %q", recID)
	}
	if createdPayload["name"] != "_acme-challenge.api.example.com" || createdPayload["content"] != "challenge-val" {
		t.Fatalf("unexpected create payload: %#v", createdPayload)
	}
	if err := p.DeleteTXT(context.Background(), "_acme-challenge.api.example.com", recID); err != nil {
		t.Fatalf("DeleteTXT failed: %v", err)
	}
	if deletedPath != "/zones/zone-1/dns_records/rec-99" {
		t.Fatalf("unexpected delete path: %q", deletedPath)
	}
}

func TestAliDNSProvider(t *testing.T) {
	var actions []string
	var addedRR, addedDomain, addedValue, deletedID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("Signature") == "" || q.Get("AccessKeyId") != "ak-id" || q.Get("SignatureMethod") != "HMAC-SHA1" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"Code":"InvalidSignature","Message":"missing signature"}`))
			return
		}
		action := q.Get("Action")
		actions = append(actions, action)
		switch action {
		case "DescribeDomains":
			_, _ = w.Write([]byte(`{"TotalCount":1,"Domains":{"Domain":[{"DomainName":"example.com"}]}}`))
		case "AddDomainRecord":
			addedDomain = q.Get("DomainName")
			addedRR = q.Get("RR")
			addedValue = q.Get("Value")
			_, _ = w.Write([]byte(`{"RecordId":"ali-rec-1"}`))
		case "DeleteDomainRecord":
			deletedID = q.Get("RecordId")
			_, _ = w.Write([]byte(`{"RecordId":"ali-rec-1"}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	p := newAliDNSProvider(map[string]string{"accessKeyId": "ak-id", "accessKeySecret": "ak-sec"}, srv.URL, srv.Client())
	recID, err := p.AddTXT(context.Background(), "_acme-challenge.sub.example.com", "ali-token")
	if err != nil {
		t.Fatalf("AddTXT failed: %v", err)
	}
	if recID != "ali-rec-1" || addedDomain != "example.com" || addedRR != "_acme-challenge.sub" || addedValue != "ali-token" {
		t.Fatalf("unexpected AddTXT result: id=%q domain=%q rr=%q val=%q", recID, addedDomain, addedRR, addedValue)
	}
	if err := p.DeleteTXT(context.Background(), "_acme-challenge.sub.example.com", recID); err != nil {
		t.Fatalf("DeleteTXT failed: %v", err)
	}
	if deletedID != "ali-rec-1" {
		t.Fatalf("unexpected deletedID: %q", deletedID)
	}
}

func TestDNSPodProvider(t *testing.T) {
	var createdSub, createdValue, removedID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.FormValue("login_token") != "1001,dp-tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"status":{"code":"-1","message":"bad token"}}`))
			return
		}
		switch strings.TrimPrefix(r.URL.Path, "/") {
		case "Domain.List":
			_, _ = w.Write([]byte(`{"status":{"code":"1","message":"ok"},"info":{"domain_total":1},"domains":[{"id":7788,"name":"example.com"}]}`))
		case "Record.Create":
			createdSub = r.FormValue("sub_domain")
			createdValue = r.FormValue("value")
			_, _ = w.Write([]byte(`{"status":{"code":"1","message":"ok"},"record":{"id":5566}}`))
		case "Record.Remove":
			removedID = r.FormValue("record_id")
			_, _ = w.Write([]byte(`{"status":{"code":"1","message":"ok"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := newDNSPodProvider(map[string]string{"apiId": "1001", "apiToken": "dp-tok"}, srv.URL+"/", srv.Client())
	recID, err := p.AddTXT(context.Background(), "_acme-challenge.example.com", "dp-val")
	if err != nil {
		t.Fatalf("AddTXT failed: %v", err)
	}
	if recID != "7788|5566" || createdSub != "_acme-challenge" || createdValue != "dp-val" {
		t.Fatalf("unexpected AddTXT: id=%q sub=%q val=%q", recID, createdSub, createdValue)
	}
	if err := p.DeleteTXT(context.Background(), "_acme-challenge.example.com", recID); err != nil {
		t.Fatalf("DeleteTXT failed: %v", err)
	}
	if removedID != "5566" {
		t.Fatalf("unexpected removedID: %q", removedID)
	}
}

func TestLookupTXTDoHAndWait(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Status":0,"Answer":[{"type":16,"data":"\"tok-1\""},{"type":1,"data":"1.2.3.4"}]}`))
	}))
	defer srv.Close()

	vals, err := lookupTXTDoH(context.Background(), srv.Client(), srv.URL, true, "_acme-challenge.example.com")
	if err != nil {
		t.Fatalf("lookupTXTDoH failed: %v", err)
	}
	if len(vals) != 1 || vals[0] != "tok-1" {
		t.Fatalf("unexpected TXT values: %v", vals)
	}

	calls := 0
	err = waitForTXTRecords(context.Background(), map[string][]string{
		"_acme-challenge.example.com": {"tok-1"},
	}, func(context.Context, string) ([]string, error) {
		calls++
		if calls < 2 {
			return []string{}, nil
		}
		return []string{`"tok-1"`}, nil
	}, 5*time.Millisecond, 500*time.Millisecond)
	if err != nil {
		t.Fatalf("waitForTXTRecords failed: %v", err)
	}
	if calls < 2 {
		t.Fatalf("expected at least 2 poll calls, got %d", calls)
	}

	err = waitForTXTRecords(context.Background(), map[string][]string{
		"_acme-challenge.example.com": {"never-appears"},
	}, func(context.Context, string) ([]string, error) {
		return []string{}, nil
	}, 5*time.Millisecond, 30*time.Millisecond)
	if define.NginxCertCodeFromError(err) != define.NginxCertErrACMEDNS {
		t.Fatalf("expected acme_dns_failed on timeout, got %v", err)
	}
}

type memoryDNSProvider struct {
	mu      sync.Mutex
	records map[string]map[string]string // fqdn -> id -> value
	added   int
	deleted int
}

func newMemoryDNSProvider() *memoryDNSProvider {
	return &memoryDNSProvider{records: make(map[string]map[string]string)}
}

func (m *memoryDNSProvider) AddTXT(_ context.Context, fqdn, value string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.added++
	id := "rec-" + big.NewInt(int64(m.added)).String()
	if m.records[fqdn] == nil {
		m.records[fqdn] = make(map[string]string)
	}
	m.records[fqdn][id] = value
	return id, nil
}

func (m *memoryDNSProvider) DeleteTXT(_ context.Context, fqdn, recordID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleted++
	if m.records[fqdn] != nil {
		delete(m.records[fqdn], recordID)
	}
	return nil
}

func (m *memoryDNSProvider) Lookup(_ context.Context, fqdn string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0)
	for _, val := range m.records[fqdn] {
		out = append(out, val)
	}
	return out, nil
}

func TestObtainCertificateEndToEnd(t *testing.T) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gen ca key: %v", err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test ACME Root CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create ca cert: %v", err)
	}

	var srvURL string
	var issuedCertPEM []byte
	var mu sync.Mutex
	challengeAccepted := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "test-nonce-12345")
		switch r.URL.Path {
		case "/directory":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"newNonce":   srvURL + "/new-nonce",
				"newAccount": srvURL + "/new-account",
				"newOrder":   srvURL + "/new-order",
			})
		case "/new-nonce":
			w.WriteHeader(http.StatusOK)
		case "/new-account":
			w.Header().Set("Location", srvURL+"/acct/1")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"status":"valid"}`))
		case "/new-order":
			w.Header().Set("Location", srvURL+"/order/1")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":         "pending",
				"identifiers":    []map[string]string{{"type": "dns", "value": "example.com"}, {"type": "dns", "value": "*.example.com"}},
				"authorizations": []string{srvURL + "/authz/1"},
				"finalize":       srvURL + "/finalize/1",
			})
		case "/authz/1":
			mu.Lock()
			status := "pending"
			chalStatus := "pending"
			if challengeAccepted {
				status = "valid"
				chalStatus = "valid"
			}
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":     status,
				"identifier": map[string]string{"type": "dns", "value": "example.com"},
				"challenges": []map[string]any{
					{"type": "dns-01", "url": srvURL + "/chal/1", "token": "dns01-test-token", "status": chalStatus},
				},
			})
		case "/chal/1":
			mu.Lock()
			challengeAccepted = true
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"type": "dns-01", "url": srvURL + "/chal/1", "token": "dns01-test-token", "status": "valid",
			})
		case "/order/1":
			w.Header().Set("Content-Type", "application/json")
			mu.Lock()
			certReady := len(issuedCertPEM) > 0
			mu.Unlock()
			resp := map[string]any{
				"status":         "ready",
				"authorizations": []string{srvURL + "/authz/1"},
				"finalize":       srvURL + "/finalize/1",
			}
			if certReady {
				resp["status"] = "valid"
				resp["certificate"] = srvURL + "/cert/1"
			}
			_ = json.NewEncoder(w).Encode(resp)
		case "/finalize/1":
			raw, _ := io.ReadAll(r.Body)
			var jws struct {
				Payload string `json:"payload"`
			}
			_ = json.Unmarshal(raw, &jws)
			payloadBytes, _ := base64.RawURLEncoding.DecodeString(jws.Payload)
			var fin struct {
				CSR string `json:"csr"`
			}
			_ = json.Unmarshal(payloadBytes, &fin)
			csrDER, err := base64.RawURLEncoding.DecodeString(fin.CSR)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			csr, err := x509.ParseCertificateRequest(csrDER)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			leafTmpl := &x509.Certificate{
				SerialNumber: big.NewInt(42),
				Subject:      pkix.Name{CommonName: "example.com"},
				DNSNames:     csr.DNSNames,
				NotBefore:    time.Now().Add(-time.Minute),
				NotAfter:     time.Now().Add(90 * 24 * time.Hour),
				KeyUsage:     x509.KeyUsageDigitalSignature,
				ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			}
			leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caTmpl, csr.PublicKey, caKey)
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			var bundle []byte
			bundle = append(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})...)
			bundle = append(bundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...)
			mu.Lock()
			issuedCertPEM = bundle
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":      "valid",
				"certificate": srvURL + "/cert/1",
				"finalize":    srvURL + "/finalize/1",
			})
		case "/cert/1":
			w.Header().Set("Content-Type", "application/pem-certificate-chain")
			mu.Lock()
			_, _ = w.Write(issuedCertPEM)
			mu.Unlock()
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	acctKeyPEM, err := GenerateAccountKeyPEM()
	if err != nil {
		t.Fatalf("GenerateAccountKeyPEM: %v", err)
	}
	dns := newMemoryDNSProvider()
	res, err := ObtainCertificate(context.Background(), ObtainInput{
		CADir:               srvURL + "/directory",
		Email:               "ops@example.com",
		AccountKeyPEM:       acctKeyPEM,
		Domains:             []string{"example.com", "*.example.com"},
		Provider:            dns,
		LookupTXT:           dns.Lookup,
		PropagationInterval: 5 * time.Millisecond,
		PropagationTimeout:  2 * time.Second,
		HTTPClient:          srv.Client(),
	})
	if err != nil {
		t.Fatalf("ObtainCertificate failed: %v", err)
	}
	if res.AccountURI != srvURL+"/acct/1" {
		t.Fatalf("unexpected account URI: %q", res.AccountURI)
	}
	if len(res.CertificatePEM) == 0 || len(res.PrivateKeyPEM) == 0 || res.Fingerprint == "" {
		t.Fatalf("missing cert/key/fingerprint in result")
	}
	if dns.added != 1 || dns.deleted != 1 {
		t.Fatalf("expected 1 TXT added and 1 deleted, got added=%d deleted=%d", dns.added, dns.deleted)
	}
}
