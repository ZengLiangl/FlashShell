package acmeclient

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"FlashDock/define"

	"golang.org/x/crypto/acme"
)

// ObtainInput 本地 ACME 签发的输入（支持 DNS-01 与 HTTP-01）。
type ObtainInput struct {
	CADir               string
	Email               string
	AccountKeyPEM       []byte
	AccountURI          string
	Domains             []string
	ChallengeType       string // "" / "dns-01" 或 "http-01"
	Provider            DNSProvider
	HTTPResponder       HTTP01Responder
	LookupTXT           TXTLookupFunc
	PropagationTimeout  time.Duration
	PropagationInterval time.Duration
	HTTPClient          *http.Client
	Progress            func(message string)
}

// ObtainResult 本地 ACME 签发结果。PrivateKeyPEM 只返回给调用方用于部署，不写入任何缓存。
type ObtainResult struct {
	CertificatePEM []byte
	PrivateKeyPEM  []byte
	AccountURI     string
	CertificateURL string
	Fingerprint    string
	NotBefore      time.Time
	NotAfter       time.Time
	Domains        []string
	Warnings       []string
}

var acmeDomainLabelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// NormalizeDomains 规范化并校验 DNS-01 可用域名。允许单个前导通配符标签；
// 拒绝 IP、非法标签和未知格式，保证服务商 API 调用只使用可信 DNS 名称。
func NormalizeDomains(raw []string) ([]string, error) {
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, value := range raw {
		name := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(value), "."))
		if name == "" {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "域名列表包含空值")
		}
		if net.ParseIP(name) != nil {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "DNS-01 不支持 IP 地址证书")
		}
		base := name
		if strings.HasPrefix(name, "*.") {
			base = strings.TrimPrefix(name, "*.")
			if strings.Contains(base, "*") {
				return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "域名通配符格式无效: "+value)
			}
		} else if strings.Contains(name, "*") {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "域名通配符格式无效: "+value)
		}
		if len(base) > 253 {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "域名过长: "+value)
		}
		labels := strings.Split(base, ".")
		if len(labels) < 2 {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "不是可公开验证的 DNS 域名: "+value)
		}
		for _, label := range labels {
			if !acmeDomainLabelPattern.MatchString(label) {
				return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "域名格式无效: "+value)
			}
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "没有可签发的 DNS 域名")
	}
	if len(out) > 100 {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "域名数量超过单张证书 100 个上限")
	}
	return out, nil
}

// GenerateAccountKeyPEM 生成 ACME 账户私钥（ECDSA P-256）的 PEM。
func GenerateAccountKeyPEM() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), nil
}

// ParseAccountKeyPEM 解析账户私钥，兼容 EC、PKCS#8 与 RSA。
func ParseAccountKeyPEM(data []byte) (crypto.Signer, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("ACME 账户私钥 PEM 无效")
	}
	if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		switch k := key.(type) {
		case *ecdsa.PrivateKey:
			return k, nil
		case *rsa.PrivateKey:
			return k, nil
		}
		return nil, fmt.Errorf("ACME 账户私钥类型不支持")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, fmt.Errorf("无法解析 ACME 账户私钥")
}

func acmeCADir(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return define.NginxCertACMEProdDirectory
	}
	return value
}

func normalizeEmailContact(email string) []string {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil
	}
	if strings.HasPrefix(strings.ToLower(email), "mailto:") {
		return []string{email}
	}
	return []string{"mailto:" + email}
}

func acmeProgress(input ObtainInput, message string) {
	if input.Progress != nil {
		input.Progress(message)
	}
}

// ObtainCertificate 用本地 ACME 客户端完成一次 DNS-01 或 HTTP-01 签发，返回证书链与新的证书私钥。
// 该方法不会修改远端证书文件，也不保存私钥；调用方负责部署和本地记录。
func ObtainCertificate(ctx context.Context, input ObtainInput) (result *ObtainResult, retErr error) {
	challengeType := strings.ToLower(strings.TrimSpace(input.ChallengeType))
	if challengeType == "" {
		challengeType = define.NginxCertACMEChallengeDNS01
	}
	switch challengeType {
	case define.NginxCertACMEChallengeDNS01:
		if input.Provider == nil {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEProvider, "未配置 DNS-01 服务商")
		}
	case define.NginxCertACMEChallengeHTTP01:
		if input.HTTPResponder == nil {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "未提供 HTTP-01 验证处理器")
		}
	default:
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "不支持的 ACME 验证方式: "+challengeType)
	}
	domains, err := NormalizeDomains(input.Domains)
	if err != nil {
		return nil, err
	}
	if challengeType == define.NginxCertACMEChallengeHTTP01 {
		for _, d := range domains {
			if strings.HasPrefix(d, "*.") {
				return nil, define.NewNginxCertError(define.NginxCertErrIssueUnsupported, "HTTP-01 不支持通配符域名（"+d+"），请使用 DNS-01")
			}
		}
	}
	signer, err := ParseAccountKeyPEM(input.AccountKeyPEM)
	if err != nil {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEAccount, err.Error())
	}
	httpClient := input.HTTPClient
	if httpClient == nil {
		httpClient = defaultHTTPClient()
	}
	client := &acme.Client{
		Key:          signer,
		DirectoryURL: acmeCADir(input.CADir),
		HTTPClient:   httpClient,
		UserAgent:    "FlashShell-ACME/1.0",
	}
	accountURI := strings.TrimSpace(input.AccountURI)
	if accountURI == "" {
		acmeProgress(input, "正在注册 ACME 账号…")
		account := &acme.Account{Contact: normalizeEmailContact(input.Email)}
		registered, regErr := client.Register(ctx, account, func(string) bool { return true })
		if regErr == nil {
			accountURI = registered.URI
		} else if errors.Is(regErr, acme.ErrAccountAlreadyExists) {
			existing, getErr := client.GetReg(ctx, "")
			if getErr != nil {
				return nil, define.NewNginxCertError(define.NginxCertErrACMEAccount, "ACME 账号已存在但读取失败: "+getErr.Error())
			}
			accountURI = existing.URI
		} else {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEAccount, "注册 ACME 账号失败: "+regErr.Error())
		}
	}
	if accountURI == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEAccount, "ACME 账号未返回账号 URL")
	}
	client.KID = acme.KeyID(accountURI)
	result = &ObtainResult{AccountURI: accountURI, Domains: domains}

	type createdDNSRecord struct {
		fqdn string
		id   string
	}
	type createdHTTPChallenge struct {
		domain string
		token  string
	}
	var createdDNS []createdDNSRecord
	var createdHTTP []createdHTTPChallenge
	defer func() {
		if len(createdDNS) > 0 {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			for i := len(createdDNS) - 1; i >= 0; i-- {
				record := createdDNS[i]
				if delErr := input.Provider.DeleteTXT(cleanupCtx, record.fqdn, record.id); delErr != nil {
					if result != nil {
						result.Warnings = append(result.Warnings, "清理 DNS-01 TXT 记录失败: "+delErr.Error())
					}
				}
			}
			cancel()
		}
		if len(createdHTTP) > 0 {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			for i := len(createdHTTP) - 1; i >= 0; i-- {
				item := createdHTTP[i]
				if cleanErr := input.HTTPResponder.CleanUp(cleanupCtx, item.domain, item.token); cleanErr != nil {
					if result != nil {
						result.Warnings = append(result.Warnings, "清理 HTTP-01 验证配置失败: "+cleanErr.Error())
					}
				}
			}
			cancel()
		}
	}()

	acmeProgress(input, "正在创建证书订单…")
	order, err := client.AuthorizeOrder(ctx, acme.DomainIDs(domains...))
	if err != nil {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "创建 ACME 订单失败: "+err.Error())
	}

	type pendingAuthz struct {
		url       string
		challenge *acme.Challenge
	}
	pending := make([]pendingAuthz, 0, len(order.AuthzURLs))
	expected := make(map[string][]string)
	for _, authzURL := range order.AuthzURLs {
		authz, err := client.GetAuthorization(ctx, authzURL)
		if err != nil {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "读取 ACME 授权失败: "+err.Error())
		}
		if authz.Status == acme.StatusValid {
			continue
		}
		if authz.Status != acme.StatusPending {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder,
				fmt.Sprintf("ACME 授权 %s 状态异常: %s", authz.Identifier.Value, authz.Status))
		}
		identifier := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(authz.Identifier.Value)), ".")
		if identifier == "" || authz.Identifier.Type != "dns" {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "ACME 授权标识不是 DNS 域名")
		}
		var challenge *acme.Challenge
		for _, candidate := range authz.Challenges {
			if candidate.Type == challengeType {
				challenge = candidate
				break
			}
		}
		if challenge == nil {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "ACME 未提供 "+challengeType+" challenge")
		}
		if challengeType == define.NginxCertACMEChallengeHTTP01 {
			keyAuth, err := client.HTTP01ChallengeResponse(challenge.Token)
			if err != nil {
				return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "计算 HTTP-01 响应值失败: "+err.Error())
			}
			acmeProgress(input, "正在准备 HTTP-01 验证路由: "+identifier)
			if err := input.HTTPResponder.Present(ctx, identifier, challenge.Token, keyAuth); err != nil {
				return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "准备 HTTP-01 验证失败: "+err.Error())
			}
			createdHTTP = append(createdHTTP, createdHTTPChallenge{domain: identifier, token: challenge.Token})
			pending = append(pending, pendingAuthz{url: authzURL, challenge: challenge})
			continue
		}

		recordValue, err := client.DNS01ChallengeRecord(challenge.Token)
		if err != nil {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEDNS, "计算 DNS-01 记录值失败: "+err.Error())
		}
		fqdn := normalizeRecordFQDN("_acme-challenge." + identifier)
		acmeProgress(input, "正在写入 DNS-01 TXT 记录: "+fqdn)
		recordID, err := input.Provider.AddTXT(ctx, fqdn, recordValue)
		if err != nil {
			return nil, dnsProviderError("DNS-01", err)
		}
		createdDNS = append(createdDNS, createdDNSRecord{fqdn: fqdn, id: recordID})
		expected[fqdn] = append(expected[fqdn], recordValue)
		pending = append(pending, pendingAuthz{url: authzURL, challenge: challenge})
	}

	if len(pending) > 0 {
		if challengeType == define.NginxCertACMEChallengeDNS01 {
			acmeProgress(input, "等待 DNS-01 TXT 记录传播…")
			lookup := input.LookupTXT
			if lookup == nil {
				lookup = DefaultTXTLookup
			}
			if err := waitForTXTRecords(ctx, expected, lookup, input.PropagationInterval, input.PropagationTimeout); err != nil {
				return nil, err
			}
			acmeProgress(input, "DNS 记录已生效，正在通知 ACME CA 进行验证…")
		} else {
			acmeProgress(input, "HTTP-01 验证路由已就绪，正在通知 ACME CA 进行验证…")
		}
		for _, item := range pending {
			if _, err := client.Accept(ctx, item.challenge); err != nil {
				return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "提交 "+challengeType+" challenge 失败: "+err.Error())
			}
		}
		for _, item := range pending {
			if _, err := client.WaitAuthorization(ctx, item.url); err != nil {
				return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, challengeType+" 授权验证失败: "+err.Error())
			}
		}
	}
	if _, err := client.WaitOrder(ctx, order.URI); err != nil {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "ACME 订单未就绪: "+err.Error())
	}

	acmeProgress(input, "ACME 验证通过，正在生成证书私钥与 CSR…")
	certKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "生成证书私钥失败: "+err.Error())
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject:  pkix.Name{},
		DNSNames: domains,
	}, certKey)
	if err != nil {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "生成 CSR 失败: "+err.Error())
	}
	ders, certURL, err := client.CreateOrderCert(ctx, order.FinalizeURL, csrDER, true)
	if err != nil {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "签发证书失败: "+err.Error())
	}
	if len(ders) == 0 {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "ACME 未返回证书")
	}
	leaf, err := x509.ParseCertificate(ders[0])
	if err != nil {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "解析 ACME 返回证书失败: "+err.Error())
	}
	keyDER, err := x509.MarshalECPrivateKey(certKey)
	if err != nil {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "编码证书私钥失败: "+err.Error())
	}
	var certPEM bytes.Buffer
	for _, der := range ders {
		if err := pem.Encode(&certPEM, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
			return nil, define.NewNginxCertError(define.NginxCertErrACMEOrder, "编码证书链失败: "+err.Error())
		}
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	fp := sha256.Sum256(leaf.Raw)
	if result == nil {
		result = &ObtainResult{}
	}
	result.CertificatePEM = certPEM.Bytes()
	result.PrivateKeyPEM = keyPEM
	result.CertificateURL = certURL
	result.Fingerprint = hex.EncodeToString(fp[:])
	result.NotBefore = leaf.NotBefore
	result.NotAfter = leaf.NotAfter
	acmeProgress(input, "证书已签发，正在清理 DNS-01 TXT 记录…")
	return result, nil
}
