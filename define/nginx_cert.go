package define

import "fmt"

// Nginx 证书功能在前后端共享的 DTO 与固定字符串常量。
//
// 这里刻意只放公开元数据：证书路径、域名、issuer、有效期、指纹和错误摘要。
// 不包含 PEM 正文、私钥、密码、Nginx 配置全文或 ACME 凭证。

const (
	NginxCertCapabilityUnknown = "unknown"
	NginxCertCapabilityPresent = "present"
	NginxCertCapabilityAbsent  = "absent"

	NginxCertStateValid       = "valid"
	NginxCertStateExpiring    = "expiring"
	NginxCertStateExpired     = "expired"
	NginxCertStateUnreadable  = "unreadable"
	NginxCertStateDynamicPath = "dynamic_path"
	NginxCertStateUnresolved  = "unresolved"
	NginxCertStateUnknown     = "unknown"

	NginxCertBackendCertbot = "certbot"
	NginxCertBackendACME    = "acme"

	NginxCertACMEProdDirectory    = "https://acme-v02.api.letsencrypt.org/directory"
	NginxCertACMEStagingDirectory = "https://acme-staging-v02.api.letsencrypt.org/directory"

	NginxCertDNSProviderCloudflare = "cloudflare"
	NginxCertDNSProviderAliDNS     = "alidns"
	NginxCertDNSProviderDNSPod     = "dnspod"

	NginxCertACMEChallengeDNS01  = "dns-01"
	NginxCertACMEChallengeHTTP01 = "http-01"

	NginxCertOperationIdle    = "idle"
	NginxCertOperationProbe   = "probe"
	NginxCertOperationScan    = "scan"
	NginxCertOperationRenew   = "renew"
	NginxCertOperationIssue   = "issue"
	NginxCertOperationInstall = "install"

	NginxCertPhaseStarting  = "starting"
	NginxCertPhaseRenewing  = "renewing"
	NginxCertPhaseUpdated   = "updated"
	NginxCertPhaseUnchanged = "unchanged"
	NginxCertPhaseFailed    = "failed"
	NginxCertPhaseReloading = "reloading"
	NginxCertPhaseDone      = "done"

	NginxCertOutcomeUpdated   = "updated"
	NginxCertOutcomeUnchanged = "unchanged"
	NginxCertOutcomeFailed    = "failed"
	NginxCertOutcomeSkipped   = "skipped"

	// NginxCertRenewBeforeDays 默认续期判定阈值（天）。
	NginxCertRenewBeforeDays = 30
	// NginxCertShortLivedMaxDays 短生命周期证书的最大有效期（天）。
	NginxCertShortLivedMaxDays = 10
	// NginxCertMaxRenewTargets 单次续期最多处理的证书数。
	NginxCertMaxRenewTargets = 50
	// NginxCertMaxCertificates 单次扫描最多保留的证书条目。
	NginxCertMaxCertificates = 500
	// NginxCertFailureCooldownHours 失败后的冷却时间（小时）。
	NginxCertFailureCooldownHours = 12
)

// Nginx 证书建议错误码。错误文本统一为 "code: message"，前端可解析 code 后映射中文。
const (
	NginxCertErrAbsent             = "nginx_absent"
	NginxCertErrSSHConnect         = "ssh_connect_failed"
	NginxCertErrProbe              = "nginx_probe_failed"
	NginxCertErrConfigInvalid      = "nginx_config_invalid"
	NginxCertErrDumpDenied         = "nginx_dump_denied"
	NginxCertErrConfigTooLarge     = "nginx_config_too_large"
	NginxCertErrCertUnreadable     = "cert_unreadable"
	NginxCertErrCertbotMissing     = "certbot_missing"
	NginxCertErrLineageNotFound    = "lineage_not_found"
	NginxCertErrOperationInFlight  = "operation_in_progress"
	NginxCertErrNotPrivileged      = "not_privileged"
	NginxCertErrCertbotLocked      = "certbot_locked"
	NginxCertErrCertbotTimeout     = "certbot_timeout"
	NginxCertErrCertbotFailed      = "certbot_failed"
	NginxCertErrTestFailed         = "nginx_test_failed"
	NginxCertErrReloadFailed       = "nginx_reload_failed"
	NginxCertErrCancelled          = "cancelled"
	NginxCertErrNoDueCertificates  = "no_due_certificates"
	NginxCertErrForceRequired      = "force_required"
	NginxCertErrMaxTargetsExceeded = "max_targets_exceeded"
	NginxCertErrCertNotFound       = "certificate_not_found"
	NginxCertErrVerifyFailed       = "cert_verify_failed"
	NginxCertErrOperationTimeout   = "operation_timeout"
	NginxCertErrNginxNotRunning    = "nginx_not_running"
	NginxCertErrIssueUnsupported   = "issue_unsupported"
	NginxCertErrIssueFailed        = "issue_failed"
	NginxCertErrIssueRollback      = "issue_rollback_failed"
	NginxCertErrCertbotInstall     = "certbot_install_failed"
	NginxCertErrACMEAccount        = "acme_account_failed"
	NginxCertErrACMEDNS            = "acme_dns_failed"
	NginxCertErrACMEOrder          = "acme_order_failed"
	NginxCertErrACMEProvider       = "acme_provider_missing"
	NginxCertErrACMEProviderBad    = "acme_provider_invalid"
	NginxCertErrACMEProviderInUse  = "acme_provider_in_use"
	NginxCertErrACMECADir          = "acme_ca_invalid"
	NginxCertErrUnsupported        = "unsupported"
	NginxCertErrInvalidRequest     = "invalid_request"
	NginxCertErrStateCorrupt       = "nginx_cert_state_corrupt"
)

// NginxCertError 带稳定错误码的错误；Error() 输出 "code: message"。
type NginxCertError struct {
	Code    string
	Message string
}

func (e *NginxCertError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message == "" {
		return e.Code
	}
	if e.Code == "" {
		return e.Message
	}
	return e.Code + ": " + e.Message
}

// NewNginxCertError 构造带错误码的错误。
func NewNginxCertError(code, message string) error {
	return &NginxCertError{Code: code, Message: message}
}

// NginxCertCapability 远端 Nginx 能力探测结果。
type NginxCertCapability struct {
	State          string `json:"state"` // unknown|present|absent
	MachineID      string `json:"machineId"`
	Version        string `json:"version,omitempty"`
	Binary         string `json:"binary,omitempty"`
	Running        bool   `json:"running"`
	ServerTime     int64  `json:"serverTime,omitempty"`
	CheckedAt      int64  `json:"checkedAt,omitempty"`
	Privilege      string `json:"privilege,omitempty"` // root|sudo|user
	HasCertbot     bool   `json:"hasCertbot"`
	CertbotVersion string `json:"certbotVersion,omitempty"`
	Error          string `json:"error,omitempty"`
}

// NginxCertItem 单张 Nginx 生效配置引用的证书（只含公开元数据）。
type NginxCertItem struct {
	ID               string   `json:"id"` // sha256(规范化证书路径)
	CertPath         string   `json:"certPath"`
	KeyPath          string   `json:"keyPath,omitempty"`
	Domains          []string `json:"domains"`     // 证书 SAN（含 IP）
	ServerNames      []string `json:"serverNames"` // 来自 Nginx server_name
	ConfigFiles      []string `json:"configFiles"` // 来自 nginx -T 配置块标记
	Issuer           string   `json:"issuer,omitempty"`
	Serial           string   `json:"serial,omitempty"`
	Fingerprint      string   `json:"fingerprint,omitempty"` // leaf SHA-256
	NotBefore        int64    `json:"notBefore,omitempty"`
	NotAfter         int64    `json:"notAfter,omitempty"`
	DaysLeft         int      `json:"daysLeft"` // 按扫描时服务器时间；过期可为负
	State            string   `json:"state"`    // valid|expiring|expired|unreadable|dynamic_path|unresolved|unknown
	RenewAt          int64    `json:"renewAt,omitempty"`
	Backend          string   `json:"backend,omitempty"` // certbot 或空
	Lineage          string   `json:"lineage,omitempty"` // certbot cert-name
	Renewable        bool     `json:"renewable"`
	Reason           string   `json:"reason,omitempty"`       // 不可续期的原因，展示用
	CanIssue         bool     `json:"canIssue,omitempty"`     // 可由 certbot 签发新证书并接管当前路径
	IssueReason      string   `json:"issueReason,omitempty"`  // 不能签发接管的原因
	CanIssueACME          bool     `json:"canIssueAcme,omitempty"` // 可由本地 ACME（DNS-01 或 HTTP-01）签发并接管
	IssueACMEReason       string   `json:"issueAcmeReason,omitempty"`
	CanIssueACMEHTTP      bool     `json:"canIssueAcmeHttp,omitempty"` // 可由本地 ACME + HTTP-01（免 DNS 服务商）签发并接管
	IssueACMEHTTPReason   string   `json:"issueAcmeHttpReason,omitempty"`
	ACMEProviderName      string   `json:"acmeProviderName,omitempty"`
	ACMEChallenge         string   `json:"acmeChallenge,omitempty"` // dns-01|http-01
	LastAttemptAt    int64    `json:"lastAttemptAt,omitempty"`
	LastAttemptError string   `json:"lastAttemptError,omitempty"`
	CoolingDown      bool     `json:"coolingDown,omitempty"` // 12 小时内失败冷却（按扫描时服务器时间）
}

// NginxCertSnapshot 一次成功扫描的快照（只存公开元数据）。
type NginxCertSnapshot struct {
	ServerTime   int64           `json:"serverTime,omitempty"`
	ScannedAt    int64           `json:"scannedAt,omitempty"`    // 服务器时间
	SnapshotTime int64           `json:"snapshotTime,omitempty"` // 本地保存时间（Unix 秒）
	Certificates []NginxCertItem `json:"certificates"`
	Truncated    bool            `json:"truncated,omitempty"`
}

// NginxCertView 前端渲染区块所需的完整视图。
type NginxCertView struct {
	MachineID       string              `json:"machineId"`
	Capability      NginxCertCapability `json:"capability"`
	ServerTime      int64               `json:"serverTime,omitempty"`
	ScannedAt       int64               `json:"scannedAt,omitempty"`
	SnapshotTime    int64               `json:"snapshotTime,omitempty"`
	RenewBeforeDays int                 `json:"renewBeforeDays"`
	Certificates    []NginxCertItem     `json:"certificates"`
	Truncated       bool                `json:"truncated,omitempty"`
	Operation       string              `json:"operation,omitempty"` // idle|probe|scan|renew|issue|install
	MaxRenewTargets int                 `json:"maxRenewTargets"`
}

// NginxCertRenewRequest 续期请求。
// CertIDs 为空表示批量续期所有到期证书；Force 仅用于指定证书的行内强制续期。
type NginxCertRenewRequest struct {
	MachineID string   `json:"machineId"`
	CertIDs   []string `json:"certIds,omitempty"`
	Force     bool     `json:"force,omitempty"`
}

// NginxCertRenewOutcome 单张证书的续期结果。
type NginxCertRenewOutcome struct {
	CertificateID string   `json:"certificateId"`
	CertPath      string   `json:"certPath,omitempty"`
	Domains       []string `json:"domains,omitempty"`
	Lineage       string   `json:"lineage,omitempty"`
	Result        string   `json:"result"` // updated|unchanged|failed|skipped
	Code          string   `json:"code,omitempty"`
	Message       string   `json:"message,omitempty"`
	Output        string   `json:"output,omitempty"` // certbot 输出尾部（最多 8 KiB）
	ExitCode      int      `json:"exitCode,omitempty"`
}

// NginxCertRenewResult 一次续期操作的汇总。
type NginxCertRenewResult struct {
	MachineID    string                  `json:"machineId"`
	Succeeded    []NginxCertRenewOutcome `json:"succeeded"`
	Skipped      []NginxCertRenewOutcome `json:"skipped"`
	Failed       []NginxCertRenewOutcome `json:"failed"`
	Reloaded     bool                    `json:"reloaded"`
	ReloadError  string                  `json:"reloadError,omitempty"`
	Refreshed    bool                    `json:"refreshed"`
	RefreshError string                  `json:"refreshError,omitempty"`
}

// NginxCertIssueRequest 用主机 certbot 重新签发证书并接管当前 Nginx 证书路径的请求。
type NginxCertIssueRequest struct {
	MachineID string `json:"machineId"`
	CertID    string `json:"certId"`
}

// NginxCertACMEDNSProvider 是本地 ACME DNS-01 服务商的公开信息（不含密钥）。
type NginxCertACMEDNSProvider struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"` // cloudflare|alidns|dnspod
	CreatedAt int64  `json:"createdAt,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

// NginxCertACMEDNSProviderInput 新增 DNS 服务商配置；Config 中的密钥只加密保存在本机。
type NginxCertACMEDNSProviderInput struct {
	Name   string            `json:"name"`
	Type   string            `json:"type"`
	Config map[string]string `json:"config"`
}

// NginxCertACMEAccountSettings 本地 ACME 账户与 DNS 服务商设置。
type NginxCertACMEAccountSettings struct {
	Email             string                     `json:"email"`
	CADir             string                     `json:"caDir"`
	AccountRegistered bool                       `json:"accountRegistered"`
	Providers         []NginxCertACMEDNSProvider `json:"providers"`
}

// NginxCertACMEAccountSettingsInput 保存本地 ACME 账户设置。
type NginxCertACMEAccountSettingsInput struct {
	Email string `json:"email"`
	CADir string `json:"caDir"`
}

// NginxCertACMEIssueRequest 用 FlashShell 本地 ACME（DNS-01 或 HTTP-01）签发并接管证书。
// Challenge 为空或 "dns-01" 时需要 ProviderID；为 "http-01" 时无需 DNS 服务商。
type NginxCertACMEIssueRequest struct {
	MachineID  string `json:"machineId"`
	CertID     string `json:"certId"`
	Challenge  string `json:"challenge,omitempty"` // dns-01|http-01
	ProviderID string `json:"providerId,omitempty"`
}

// NginxCertIssueResult 一次签发接管操作的结果。
type NginxCertIssueResult struct {
	MachineID      string `json:"machineId"`
	CertificateID  string `json:"certificateId"`
	Lineage        string `json:"lineage,omitempty"`
	CertPath       string `json:"certPath,omitempty"`
	KeyPath        string `json:"keyPath,omitempty"`
	Issued         bool   `json:"issued"`
	Reloaded       bool   `json:"reloaded"`
	ReloadError    string `json:"reloadError,omitempty"`
	Refreshed      bool   `json:"refreshed"`
	RefreshError   string `json:"refreshError,omitempty"`
	Message        string `json:"message,omitempty"`
	Output         string `json:"output,omitempty"` // certbot 输出尾部（最多 8 KiB）
	BackupCertPath string `json:"backupCertPath,omitempty"`
	BackupKeyPath  string `json:"backupKeyPath,omitempty"`
	Backend        string `json:"backend,omitempty"`
	Provider       string `json:"provider,omitempty"`
}

// NginxCertInstallResult 自动安装主机 certbot 的结果。
type NginxCertInstallResult struct {
	MachineID          string `json:"machineId"`
	Installed          bool   `json:"installed"`
	AlreadyInstalled   bool   `json:"alreadyInstalled"`
	Method             string `json:"method,omitempty"` // apt-get|dnf|yum|snap
	CertbotVersion     string `json:"certbotVersion,omitempty"`
	NginxPluginMissing bool   `json:"nginxPluginMissing,omitempty"`
	Refreshed          bool   `json:"refreshed"`
	RefreshError       string `json:"refreshError,omitempty"`
	Message            string `json:"message,omitempty"`
	Output             string `json:"output,omitempty"` // 包管理输出尾部（最多 8 KiB）
}

// NginxCertProgress 进度事件 nginx-cert:progress 的 payload。
type NginxCertProgress struct {
	MachineID string `json:"machineId"`
	CertID    string `json:"certId,omitempty"`
	Phase     string `json:"phase"`
	Message   string `json:"message,omitempty"`
	At        int64  `json:"at"`
}

// NginxCertStateFile 本地缓存文件 ~/.flashshell/nginx_cert_state.json。
type NginxCertStateFile struct {
	Version  int                              `json:"version"`
	Machines map[string]NginxCertMachineState `json:"machines"`
}

// NginxCertMachineState 单台机器的缓存条目（按机器 ID 保存）。
// 这里重复定义一份，避免 data 包与 define 的序列化结构漂移。
type NginxCertMachineState struct {
	ConnectionFingerprint string              `json:"connectionFingerprint"`
	RenewBeforeDays       int                 `json:"renewBeforeDays"`
	Capability            NginxCertCapability `json:"capability"`
	Snapshot              *NginxCertSnapshot  `json:"snapshot,omitempty"`
}

// NginxCertCodeFromError 提取 NginxCertError 中的 code（便于测试/日志）。
func NginxCertCodeFromError(err error) string {
	if err == nil {
		return ""
	}
	if e, ok := err.(*NginxCertError); ok && e != nil {
		return e.Code
	}
	return ""
}

// FormatNginxCertError 以稳定格式构造错误文本。
func FormatNginxCertError(code, message string) string {
	if message == "" {
		return code
	}
	if code == "" {
		return message
	}
	return fmt.Sprintf("%s: %s", code, message)
}
