package define

import (
	"strings"

	"FlashDock/crypto"

	"github.com/google/uuid"
)

// 文件服务器协议
const (
	FileProtocolSFTP = "sftp"
	FileProtocolFTP  = "ftp"
)

// FTP TLS 模式
const (
	FTPTLSNone     = "none"
	FTPTLSExplicit = "explicit"
	FTPTLSImplicit = "implicit"
)

// FileServer 独立文件服务器（SFTP / FTP / FTPS），与终端主机列表隔离
type FileServer struct {
	ID            string `yaml:"id" json:"id"`
	Name          string `yaml:"name" json:"name"`
	Protocol      string `yaml:"protocol" json:"protocol"` // sftp | ftp
	EncryptedData string `yaml:"encrypted_data,omitempty" json:"-"`
	// RemotePath 连接后进入的远端目录（空=登录目录）
	RemotePath string `yaml:"remotePath,omitempty" json:"remotePath,omitempty"`
	// LocalPath 连接后左栏切换到的本地目录（空=保持当前）
	LocalPath string `yaml:"localPath,omitempty" json:"localPath,omitempty"`
	// KeyFile SFTP 私钥路径
	KeyFile string `yaml:"keyFile,omitempty" json:"keyFile,omitempty"`
	// Encoding 文件名编码：auto | utf-8 | gb18030
	Encoding string `yaml:"encoding,omitempty" json:"encoding,omitempty"`
	// FTPTLSMode FTP 加密：none | explicit | implicit
	FTPTLSMode string `yaml:"ftpTlsMode,omitempty" json:"ftpTlsMode,omitempty"`
	// FTPSkipTLSVerify 跳过 FTPS 证书校验（自签名证书）
	FTPSkipTLSVerify bool `yaml:"ftpSkipTlsVerify,omitempty" json:"ftpSkipTlsVerify,omitempty"`
	// FTPDisableEPSV 禁用 EPSV（部分老旧服务器 / NAT 环境）
	FTPDisableEPSV bool `yaml:"ftpDisableEpsv,omitempty" json:"ftpDisableEpsv,omitempty"`
	// ProxyOverride 代理覆盖（inherit=全局 | none=直连 | manual=独立代理）
	ProxyOverride *MachineProxyOverride `yaml:"proxyOverride,omitempty" json:"proxyOverride,omitempty"`
	Notes         string                `yaml:"notes,omitempty" json:"notes,omitempty"`
	// ListHost/ListPort/ListUser 列表展示用明文提示（密码仍在 encrypted_data）
	ListHost string `yaml:"list_host,omitempty" json:"host"`
	ListPort int    `yaml:"list_port,omitempty" json:"port"`
	ListUser string `yaml:"list_user,omitempty" json:"user"`
	// HasPassword 是否已保存密码（运行时填充，供编辑表单提示）
	HasPassword bool `yaml:"-" json:"hasPassword"`

	sensitive *SensitiveData `yaml:"-"`
}

// FileServerForm 前端新增/编辑文件服务器表单；Password 留空表示保留原密码
type FileServerForm struct {
	FileServer    `yaml:",inline"`
	Password      string `json:"password"`
	KeyPassphrase string `json:"keyPassphrase"`
	ClearPassword bool   `json:"clearPassword"`
}

// FileConnectSpec 建立文件会话的入参：三选一（已保存服务器 / 已有 SSH 主机 / 快速连接）
type FileConnectSpec struct {
	ServerID      string `json:"serverId"`
	MachineName   string `json:"machineName"`
	Protocol      string `json:"protocol"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	User          string `json:"user"`
	Password      string `json:"password"`
	KeyFile       string `json:"keyFile"`
	KeyPassphrase string `json:"keyPassphrase"`
	RemotePath    string `json:"remotePath"`
	Encoding      string `json:"encoding"`
	FTPTLSMode    string `json:"ftpTlsMode"`
	FTPSkipVerify bool   `json:"ftpSkipTlsVerify"`
}

// FileSessionStatus 文件会话状态
type FileSessionStatus struct {
	SessionID   string `json:"sessionId"`
	Protocol    string `json:"protocol"`
	Label       string `json:"label"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	HomeDir     string `json:"homeDir"`
	InitialDir  string `json:"initialDir"`
	LocalPath   string `json:"localPath,omitempty"`
	ServerID    string `json:"serverId,omitempty"`
	MachineName string `json:"machineName,omitempty"`
	CanChmod    bool   `json:"canChmod"`
	Connected   bool   `json:"connected"`
	ConnectedAt int64  `json:"connectedAt"`
}

// LocalQuickPath 本地快捷目录（主目录 / 下载 / 桌面 / 文稿 / 磁盘卷）
type LocalQuickPath struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Path  string `json:"path"`
	Kind  string `json:"kind"` // home | downloads | desktop | documents | volume
}

// FileTransferConflict 上传/下载冲突信息
type FileTransferConflict struct {
	Name        string `json:"fileName"`
	TargetPath  string `json:"targetPath"`
	LocalSize   int64  `json:"localSize"`
	LocalMtime  int64  `json:"localMtime"`
	LocalIsDir  bool   `json:"localIsDir"`
	RemoteSize  int64  `json:"remoteSize"`
	RemoteMtime int64  `json:"remoteMtime"`
	IsDir       bool   `json:"isDir"`
}

// EnsureID 确保有唯一 ID
func (s *FileServer) EnsureID() {
	if s != nil && s.ID == "" {
		s.ID = uuid.NewString()
	}
}

// NormalizeFileProtocol 协议归一：仅 sftp / ftp
func NormalizeFileProtocol(p string) string {
	if strings.EqualFold(strings.TrimSpace(p), FileProtocolFTP) {
		return FileProtocolFTP
	}
	return FileProtocolSFTP
}

// NormalizeFTPTLSMode TLS 模式归一
func NormalizeFTPTLSMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case FTPTLSExplicit:
		return FTPTLSExplicit
	case FTPTLSImplicit:
		return FTPTLSImplicit
	default:
		return FTPTLSNone
	}
}

// NormalizeFileEncoding 文件名编码归一
func NormalizeFileEncoding(e string) string {
	switch strings.ToLower(strings.TrimSpace(e)) {
	case "gb18030", "gbk":
		return "gb18030"
	case "utf-8", "utf8":
		return "utf-8"
	default:
		return "auto"
	}
}

// DefaultFilePort 协议默认端口：SFTP=22，FTP=21，FTPS 隐式=990
func DefaultFilePort(protocol, tlsMode string) int {
	if NormalizeFileProtocol(protocol) == FileProtocolFTP {
		if NormalizeFTPTLSMode(tlsMode) == FTPTLSImplicit {
			return 990
		}
		return 21
	}
	return 22
}

// Normalize 归一协议、端口、编码与 TLS 字段
func (s *FileServer) Normalize() {
	if s == nil {
		return
	}
	s.Name = strings.TrimSpace(s.Name)
	s.Protocol = NormalizeFileProtocol(s.Protocol)
	s.Encoding = NormalizeFileEncoding(s.Encoding)
	s.RemotePath = strings.TrimSpace(s.RemotePath)
	s.LocalPath = strings.TrimSpace(s.LocalPath)
	s.KeyFile = strings.TrimSpace(s.KeyFile)
	if s.Protocol == FileProtocolFTP {
		s.FTPTLSMode = NormalizeFTPTLSMode(s.FTPTLSMode)
		s.KeyFile = ""
	} else {
		s.FTPTLSMode = ""
		s.FTPSkipTLSVerify = false
		s.FTPDisableEPSV = false
	}
	if s.ListPort <= 0 || s.ListPort > 65535 {
		s.ListPort = DefaultFilePort(s.Protocol, s.FTPTLSMode)
	}
	if s.ProxyOverride != nil {
		NormalizeMachineProxyOverride(s.ProxyOverride)
		if s.ProxyOverride.Mode == "inherit" {
			s.ProxyOverride = nil
		}
	}
	if s.Name == "" {
		s.Name = s.ListHost
	}
}

// SetSensitiveData 加密保存主机/端口/用户/密码
func (s *FileServer) SetSensitiveData(data *SensitiveData) error {
	if s == nil || data == nil {
		return nil
	}
	enc, err := crypto.EncryptSensitiveData(&crypto.SensitiveData{
		Name:          s.Name,
		Host:          data.Host,
		Port:          data.Port,
		Username:      data.User,
		Password:      data.Password,
		KeyPassphrase: data.KeyPassphrase,
		KeyData:       []byte{},
	})
	if err != nil {
		return err
	}
	s.EncryptedData = enc
	s.sensitive = data
	s.ListHost = strings.TrimSpace(data.Host)
	s.ListPort = data.Port
	s.ListUser = strings.TrimSpace(data.User)
	return nil
}

// GetSensitiveData 解密敏感数据
func (s *FileServer) GetSensitiveData() (*SensitiveData, error) {
	if s.sensitive != nil {
		return s.sensitive, nil
	}
	if s.EncryptedData == "" {
		return &SensitiveData{Host: s.ListHost, Port: s.ListPort, User: s.ListUser}, nil
	}
	c, err := crypto.DecryptSensitiveData(s.EncryptedData)
	if err != nil {
		return nil, err
	}
	s.sensitive = &SensitiveData{
		Host:          c.Host,
		Port:          c.Port,
		User:          c.Username,
		Password:      c.Password,
		KeyPassphrase: c.KeyPassphrase,
	}
	return s.sensitive, nil
}

// ClearSensitiveData 清除解密缓存
func (s *FileServer) ClearSensitiveData() {
	if s != nil {
		s.sensitive = nil
	}
}

// ToMachine 构造用于 SFTP 连接的临时 Machine（不落盘）
func (s *FileServer) ToMachine() (*Machine, error) {
	sensitive, err := s.GetSensitiveData()
	if err != nil {
		return nil, err
	}
	m := &Machine{
		ID:            s.ID,
		Name:          s.Name,
		KeyFile:       s.KeyFile,
		ProxyOverride: s.ProxyOverride,
		SftpEncoding:  s.Encoding,
	}
	cp := *sensitive
	if cp.Port <= 0 {
		cp.Port = DefaultFilePort(s.Protocol, s.FTPTLSMode)
	}
	m.sensitiveData = &cp
	m.syncListHintsFromSensitive(&cp)
	return m, nil
}

// TransientFileMachine 快速连接用的临时 Machine（凭据仅驻内存，不落盘）
func TransientFileMachine(spec FileConnectSpec) *Machine {
	host := strings.TrimSpace(spec.Host)
	port := spec.Port
	if port <= 0 || port > 65535 {
		port = DefaultFilePort(spec.Protocol, spec.FTPTLSMode)
	}
	sensitive := &SensitiveData{
		Host:          host,
		Port:          port,
		User:          strings.TrimSpace(spec.User),
		Password:      spec.Password,
		KeyPassphrase: spec.KeyPassphrase,
	}
	m := &Machine{
		Name:         host,
		KeyFile:      strings.TrimSpace(spec.KeyFile),
		SftpEncoding: NormalizeFileEncoding(spec.Encoding),
	}
	m.sensitiveData = sensitive
	m.syncListHintsFromSensitive(sensitive)
	return m
}
