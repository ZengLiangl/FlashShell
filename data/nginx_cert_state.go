package data

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"FlashDock/define"
)

const (
	nginxCertStateFileName    = "nginx_cert_state.json"
	nginxCertStateFileVersion = 1
)

// nginxCertStateProcessMu 进程内串行化对状态文件的读改写；跨进程再用文件锁。
var nginxCertStateProcessMu sync.Mutex

// NginxCertStateStore 读写 ~/.flashshell/nginx_cert_state.json。
// 每次读改写都会重新从磁盘读取，避免多窗口/多进程各自持有过期缓存。
type NginxCertStateStore struct{}

// NewNginxCertStateStore 创建本地状态存储。
func NewNginxCertStateStore() *NginxCertStateStore {
	return &NginxCertStateStore{}
}

// FilePath 返回状态文件绝对路径（测试/诊断用）。
func (s *NginxCertStateStore) FilePath() (string, error) {
	home, err := ConfigHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, nginxCertStateFileName), nil
}

func normalizeNginxCertStateFile(file *define.NginxCertStateFile) {
	if file.Version == 0 {
		file.Version = nginxCertStateFileVersion
	}
	if file.Machines == nil {
		file.Machines = make(map[string]define.NginxCertMachineState)
	}
	for id, entry := range file.Machines {
		if entry.RenewBeforeDays <= 0 {
			entry.RenewBeforeDays = define.NginxCertRenewBeforeDays
		}
		if entry.Capability.State == "" {
			entry.Capability.State = define.NginxCertCapabilityUnknown
		}
		if entry.Capability.MachineID == "" {
			entry.Capability.MachineID = id
		}
		if entry.Snapshot != nil && entry.Snapshot.Certificates == nil {
			entry.Snapshot.Certificates = []define.NginxCertItem{}
		}
		file.Machines[id] = entry
	}
}

func (s *NginxCertStateStore) withFile(writable bool, fn func(*define.NginxCertStateFile) error) error {
	path, err := s.FilePath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("创建 Nginx 证书状态目录失败: %w", err)
	}

	nginxCertStateProcessMu.Lock()
	defer nginxCertStateProcessMu.Unlock()

	lockFile, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("打开 Nginx 证书状态锁失败: %w", err)
	}
	defer lockFile.Close()
	if err := lockNginxCertStateFile(lockFile); err != nil {
		return fmt.Errorf("锁定 Nginx 证书状态失败: %w", err)
	}
	defer func() { _ = unlockNginxCertStateFile(lockFile) }()

	file := &define.NginxCertStateFile{
		Version:  nginxCertStateFileVersion,
		Machines: make(map[string]define.NginxCertMachineState),
	}
	raw, err := os.ReadFile(path)
	if err == nil {
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, file); err != nil {
				return define.NewNginxCertError(define.NginxCertErrStateCorrupt, "解析 Nginx 证书状态文件失败: "+err.Error())
			}
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("读取 Nginx 证书状态文件失败: %w", err)
	}
	if file.Version > nginxCertStateFileVersion {
		return define.NewNginxCertError(define.NginxCertErrStateCorrupt, "Nginx 证书状态文件版本过高，请升级 FlashShell")
	}
	normalizeNginxCertStateFile(file)

	if err := fn(file); err != nil {
		return err
	}
	if !writable {
		return nil
	}

	encoded, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化 Nginx 证书状态失败: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".nginx_cert_state-*.tmp")
	if err != nil {
		return fmt.Errorf("创建 Nginx 证书状态临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("设置 Nginx 证书状态文件权限失败: %w", err)
	}
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入 Nginx 证书状态失败: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("同步 Nginx 证书状态失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭 Nginx 证书状态临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换 Nginx 证书状态文件失败: %w", err)
	}
	cleanup = false
	return nil
}

// Get 读取一台机器的缓存条目；不存在时返回 false。
func (s *NginxCertStateStore) Get(machineID string) (define.NginxCertMachineState, bool, error) {
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return define.NginxCertMachineState{}, false, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器 ID 为空")
	}
	var entry define.NginxCertMachineState
	var found bool
	err := s.withFile(false, func(file *define.NginxCertStateFile) error {
		stored, ok := file.Machines[machineID]
		if ok {
			entry = stored
			found = true
		}
		return nil
	})
	return entry, found, err
}

// Update 在文件锁内读取-修改-写回一台机器的缓存。
func (s *NginxCertStateStore) Update(machineID string, fn func(*define.NginxCertMachineState) error) error {
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器 ID 为空")
	}
	return s.withFile(true, func(file *define.NginxCertStateFile) error {
		entry := file.Machines[machineID]
		if entry.RenewBeforeDays <= 0 {
			entry.RenewBeforeDays = define.NginxCertRenewBeforeDays
		}
		if entry.Capability.State == "" {
			entry.Capability.State = define.NginxCertCapabilityUnknown
		}
		entry.Capability.MachineID = machineID
		if err := fn(&entry); err != nil {
			return err
		}
		if entry.RenewBeforeDays <= 0 {
			entry.RenewBeforeDays = define.NginxCertRenewBeforeDays
		}
		entry.Capability.MachineID = machineID
		if entry.Capability.State == "" {
			entry.Capability.State = define.NginxCertCapabilityUnknown
		}
		file.Machines[machineID] = entry
		return nil
	})
}

// Forget 删除一台机器的缓存条目；不存在时也返回 nil。
func (s *NginxCertStateStore) Forget(machineID string) error {
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return nil
	}
	return s.withFile(true, func(file *define.NginxCertStateFile) error {
		delete(file.Machines, machineID)
		return nil
	})
}

// NginxCertConnectionFingerprint 计算连接指纹：
// sha256(host | port | user | keyFile | jumpChain | proxy | identityId |
// proxyJump)。不包含密码、密钥内容或主机名称。
//
// 修改主机/端口/用户/密钥路径/跳板/代理/身份会使缓存失效；仅修改名称、标签等不会。
func NginxCertConnectionFingerprint(m *define.Machine) (string, error) {
	if m == nil {
		return "", define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器配置为空")
	}
	sensitive, err := m.GetSensitiveData()
	if err != nil {
		return "", fmt.Errorf("读取连接信息失败: %w", err)
	}
	port := 22
	host := ""
	user := ""
	if sensitive != nil {
		host = strings.ToLower(strings.TrimSpace(sensitive.Host))
		user = strings.TrimSpace(sensitive.User)
		if sensitive.Port > 0 {
			port = sensitive.Port
		}
	}

	h := sha256.New()
	writeFingerprintField := func(value string) {
		// 长度前缀避免字段拼接歧义。
		_, _ = h.Write([]byte(strconv.Itoa(len(value))))
		_, _ = h.Write([]byte{':'})
		_, _ = h.Write([]byte(value))
		_, _ = h.Write([]byte{0})
	}
	writeFingerprintField(host)
	writeFingerprintField(strconv.Itoa(port))
	writeFingerprintField(user)
	writeFingerprintField(strings.TrimSpace(m.KeyFile))
	writeFingerprintField(strings.TrimSpace(m.IdentityID))
	writeFingerprintField(strings.Join(m.JumpChain, "\x1e"))
	writeFingerprintField(strings.TrimSpace(m.ProxyJump))
	if m.ProxyOverride == nil {
		writeFingerprintField("proxy:none")
	} else {
		po := m.ProxyOverride
		writeFingerprintField("proxy:" + strings.Join([]string{
			strings.TrimSpace(po.Mode),
			strings.TrimSpace(po.Type),
			strings.ToLower(strings.TrimSpace(po.Host)),
			strconv.Itoa(po.Port),
			strings.TrimSpace(po.User),
		}, "\x1f"))
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// IsNginxCertStateCorrupt 判断错误是否为状态文件损坏。
func IsNginxCertStateCorrupt(err error) bool {
	if err == nil {
		return false
	}
	var ce *define.NginxCertError
	if errors.As(err, &ce) {
		return ce.Code == define.NginxCertErrStateCorrupt
	}
	return false
}
