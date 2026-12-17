package data

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"FlashDock/define"
)

const (
	nginxCertACMEStateFileName    = "nginx_cert_acme_state.json"
	nginxCertACMEStateFileVersion = 1
)

// nginxCertACMEStateProcessMu 与 Nginx 证书缓存分开，避免两套状态互相阻塞。
var nginxCertACMEStateProcessMu sync.Mutex

// NginxCertACMEAccount 本地 ACME 账户状态（按 CADir 分开保存）。
// EncryptedKey 是 vault 加密后的账户私钥 PEM；明文永远不落盘。
type NginxCertACMEAccount struct {
	CADir        string `json:"caDir"`
	Email        string `json:"email,omitempty"`
	EncryptedKey string `json:"encryptedKey,omitempty"`
	URI          string `json:"uri,omitempty"`
	RegisteredAt int64  `json:"registeredAt,omitempty"`
}

// NginxCertACMEDNSProvider 本地 DNS 服务商配置。EncryptedConfig 保存非公开/密钥字段的加密 JSON。
type NginxCertACMEDNSProvider struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Type            string `json:"type"`
	EncryptedConfig string `json:"encryptedConfig,omitempty"`
	CreatedAt       int64  `json:"createdAt,omitempty"`
	UpdatedAt       int64  `json:"updatedAt,omitempty"`
}

// NginxCertACMECertificate 由 FlashShell 本地 ACME 签发并部署到 Nginx 路径的证书记录。
type NginxCertACMECertificate struct {
	MachineID     string   `json:"machineId,omitempty"`
	CertificateID string   `json:"certificateId"`
	CertPath      string   `json:"certPath"`
	KeyPath       string   `json:"keyPath"`
	Domains       []string `json:"domains"`
	Challenge     string   `json:"challenge,omitempty"` // dns-01|http-01
	ProviderID    string   `json:"providerId,omitempty"`
	ProviderName  string   `json:"providerName,omitempty"`
	CADir         string   `json:"caDir,omitempty"`
	Fingerprint   string   `json:"fingerprint,omitempty"`
	IssuedAt      int64    `json:"issuedAt,omitempty"`
	UpdatedAt     int64    `json:"updatedAt,omitempty"`
}

// NginxCertACMEState 本机 ACME 账户、DNS 服务商与已接管证书记录。
// 该文件包含 vault 加密后的凭据，权限固定为 0600。
type NginxCertACMEState struct {
	Version      int                                 `json:"version"`
	Email        string                              `json:"email,omitempty"`
	CADir        string                              `json:"caDir,omitempty"`
	Accounts     map[string]NginxCertACMEAccount     `json:"accounts,omitempty"`
	Providers    []NginxCertACMEDNSProvider          `json:"providers,omitempty"`
	Certificates map[string]NginxCertACMECertificate `json:"certificates,omitempty"`
}

// NginxCertACMEStateStore 读写 ~/.flashshell/nginx_cert_acme_state.json。
type NginxCertACMEStateStore struct{}

func NewNginxCertACMEStateStore() *NginxCertACMEStateStore {
	return &NginxCertACMEStateStore{}
}

// FilePath 返回 ACME 状态文件绝对路径（测试/诊断用）。
func (s *NginxCertACMEStateStore) FilePath() (string, error) {
	home, err := ConfigHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, nginxCertACMEStateFileName), nil
}

func (s *NginxCertACMEStateStore) emptyState() *NginxCertACMEState {
	return &NginxCertACMEState{
		Version:      nginxCertACMEStateFileVersion,
		CADir:        define.NginxCertACMEProdDirectory,
		Accounts:     make(map[string]NginxCertACMEAccount),
		Providers:    []NginxCertACMEDNSProvider{},
		Certificates: make(map[string]NginxCertACMECertificate),
	}
}

func (s *NginxCertACMEStateStore) withFile(writable bool, fn func(*NginxCertACMEState) error) error {
	path, err := s.FilePath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("创建 ACME 状态目录失败: %w", err)
	}
	nginxCertACMEStateProcessMu.Lock()
	defer nginxCertACMEStateProcessMu.Unlock()
	lockFile, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("打开 ACME 状态锁失败: %w", err)
	}
	defer lockFile.Close()
	if err := lockNginxCertStateFile(lockFile); err != nil {
		return fmt.Errorf("锁定 ACME 状态失败: %w", err)
	}
	defer func() { _ = unlockNginxCertStateFile(lockFile) }()

	state := s.emptyState()
	raw, err := os.ReadFile(path)
	if err == nil {
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, state); err != nil {
				return define.NewNginxCertError(define.NginxCertErrStateCorrupt, "解析 ACME 状态文件失败: "+err.Error())
			}
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("读取 ACME 状态文件失败: %w", err)
	}
	if state.Version > nginxCertACMEStateFileVersion {
		return define.NewNginxCertError(define.NginxCertErrStateCorrupt, "ACME 状态文件版本过高，请升级 FlashShell")
	}
	if state.Version == 0 {
		state.Version = nginxCertACMEStateFileVersion
	}
	if strings.TrimSpace(state.CADir) == "" {
		state.CADir = define.NginxCertACMEProdDirectory
	}
	if state.Accounts == nil {
		state.Accounts = make(map[string]NginxCertACMEAccount)
	}
	if state.Certificates == nil {
		state.Certificates = make(map[string]NginxCertACMECertificate)
	}
	if state.Providers == nil {
		state.Providers = []NginxCertACMEDNSProvider{}
	}
	if err := fn(state); err != nil {
		return err
	}
	if !writable {
		return nil
	}
	encoded, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化 ACME 状态失败: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".nginx_cert_acme_state-*.tmp")
	if err != nil {
		return fmt.Errorf("创建 ACME 状态临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("设置 ACME 状态文件权限失败: %w", err)
	}
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入 ACME 状态失败: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("同步 ACME 状态失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭 ACME 状态临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换 ACME 状态文件失败: %w", err)
	}
	cleanup = false
	return nil
}

// Get 返回 ACME 状态副本。
func (s *NginxCertACMEStateStore) Get() (*NginxCertACMEState, error) {
	var out *NginxCertACMEState
	err := s.withFile(false, func(state *NginxCertACMEState) error {
		out = state
		return nil
	})
	return out, err
}

// Update 在文件锁内读取-修改-写回 ACME 状态。
func (s *NginxCertACMEStateStore) Update(fn func(*NginxCertACMEState) error) error {
	return s.withFile(true, fn)
}

// NginxCertACMECertificateKey 生成本地 ACME 证书记录在状态 map 中的键。
// 证书 ID 是 sha256(Nginx 证书路径)，不同机器可能使用相同路径，因此必须带 machine ID。
func NginxCertACMECertificateKey(machineID, certificateID string) string {
	return strings.TrimSpace(machineID) + "|" + strings.TrimSpace(certificateID)
}
