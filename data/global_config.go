package data

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"FlashDock/define"

	"gopkg.in/yaml.v3"
)

// ThemeSettings 主题设置
type ThemeSettings struct {
	Mode            string  `yaml:"mode" json:"mode"`                       // light, dark, system
	UiAccent        string  `yaml:"uiAccent" json:"uiAccent"`               // 预设 id（blue/hotpink/...）或自定义 hex（#rrggbb）
	TerminalPreset  string  `yaml:"terminalPreset" json:"terminalPreset"`   // classic, monokai, ...
	UiFontFamily    string  `yaml:"uiFontFamily" json:"uiFontFamily"`       // 界面字体 id
	UiFontSize      int     `yaml:"uiFontSize" json:"uiFontSize"`           // 界面字号，默认 14
	ShellFontFamily string  `yaml:"shellFontFamily" json:"shellFontFamily"` // 终端字体 id
	ShellFontSize   int     `yaml:"shellFontSize" json:"shellFontSize"`     // Shell 终端字号，默认 13
	ShellLineHeight float64 `yaml:"shellLineHeight" json:"shellLineHeight"` // Shell 终端行高倍数，默认 1.2
	// ShellMemorySaver 离开 Shell 时卸载工作区 UI（Go 端会话保持，回 Shell 时重建终端）
	ShellMemorySaver bool `yaml:"shellMemorySaver" json:"shellMemorySaver"`
	// ShellAutoReconnect Shell 意外断开时自动重连（默认关闭）
	ShellAutoReconnect bool `yaml:"shellAutoReconnect" json:"shellAutoReconnect"`
	// ShellUseWebgl 终端使用 WebGL 渲染器（失败时回退 canvas；默认关闭）
	ShellUseWebgl bool `yaml:"shellUseWebgl" json:"shellUseWebgl"`
	// ShellTabHibernate 非活动且非分屏标签休眠（停 fit/卸载 xterm，缓冲保留回放；nil 表示默认开启）
	ShellTabHibernate *bool `yaml:"shellTabHibernate,omitempty" json:"shellTabHibernate"`
}

// ProxySettings HTTP/SOCKS 代理
type ProxySettings struct {
	Mode string `yaml:"mode" json:"mode"` // none | manual
	Type string `yaml:"type" json:"type"` // http | socks
	Host string `yaml:"host" json:"host"`
	Port int    `yaml:"port" json:"port"`
	// User 可选代理认证用户名
	User string `yaml:"user,omitempty" json:"user"`
	// EncryptedPassword 加密后的代理密码（落盘）；不回传前端
	EncryptedPassword string `yaml:"encryptedPassword,omitempty" json:"-"`
	// Password 明文密码，仅运行时 / 前端表单；不落盘
	Password string `yaml:"-" json:"password"`
}

// ShellLogHighlightColors Shell 日志高亮配色（hex，如 #92d050）
type ShellLogHighlightColors struct {
	Timestamp string `yaml:"timestamp" json:"timestamp"`
	ThreadId  string `yaml:"threadId" json:"threadId"`
	Info      string `yaml:"info" json:"info"`
	Debug     string `yaml:"debug" json:"debug"`
	Warn      string `yaml:"warn" json:"warn"`
	Error     string `yaml:"error" json:"error"`
	Logger    string `yaml:"logger" json:"logger"`
	Sql       string `yaml:"sql" json:"sql"`
	Label     string `yaml:"label" json:"label"`
}

// ShellLogHighlightRuleKeys 可单独关闭的高亮项
var ShellLogHighlightRuleKeys = []string{
	"timestamp", "threadId", "info", "debug", "warn", "error", "logger", "sql", "label",
}

// ShellLogHighlightCustomKeyword 用户自定义日志高亮关键字
type ShellLogHighlightCustomKeyword struct {
	Keyword string `yaml:"keyword" json:"keyword"`
	Color   string `yaml:"color" json:"color"`
	Enabled *bool  `yaml:"enabled,omitempty" json:"enabled,omitempty"` // nil/缺省视为开启
}

// ShellLogCustomKeywordEnabled 自定义关键字是否启用
func ShellLogCustomKeywordEnabled(k ShellLogHighlightCustomKeyword) bool {
	if k.Enabled == nil {
		return true
	}
	return *k.Enabled
}

// NormalizeShellLogHighlightKeywords 清洗自定义关键字列表（最多 64 条，按关键字去重）
func NormalizeShellLogHighlightKeywords(list []ShellLogHighlightCustomKeyword) []ShellLogHighlightCustomKeyword {
	if len(list) == 0 {
		return nil
	}
	out := make([]ShellLogHighlightCustomKeyword, 0, len(list))
	seen := map[string]struct{}{}
	for _, item := range list {
		kw := strings.TrimSpace(item.Keyword)
		if kw == "" {
			continue
		}
		key := strings.ToLower(kw)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		color := strings.TrimSpace(item.Color)
		if !isHexColor(color) {
			color = "#e5c07b"
		}
		en := ShellLogCustomKeywordEnabled(item)
		out = append(out, ShellLogHighlightCustomKeyword{
			Keyword: kw,
			Color:   color,
			Enabled: &en,
		})
		if len(out) >= 64 {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// NormalizeShellLogHighlightDisabled 校验并去重 disabled 列表
func NormalizeShellLogHighlightDisabled(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	allowed := map[string]struct{}{
		"timestamp": {}, "threadId": {}, "info": {}, "debug": {}, "warn": {},
		"error": {}, "logger": {}, "sql": {}, "label": {},
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(list))
	for _, k := range list {
		k = strings.TrimSpace(k)
		if _, ok := allowed[k]; !ok {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// DefaultShellLogHighlightColors 默认配色（接近 WindTerm）
func DefaultShellLogHighlightColors() ShellLogHighlightColors {
	return ShellLogHighlightColors{
		Timestamp: "#92d050",
		ThreadId:  "#c586c0",
		Info:      "#569cd6",
		Debug:     "#ce9178",
		Warn:      "#dcdcaa",
		Error:     "#f44747",
		Logger:    "#4ec9b0",
		Sql:       "#dcdcaa",
		Label:     "#9cdcfe",
	}
}

// NormalizeShellLogHighlightColors 合并缺省项并校验 hex
func NormalizeShellLogHighlightColors(c ShellLogHighlightColors) ShellLogHighlightColors {
	def := DefaultShellLogHighlightColors()
	out := def
	if isHexColor(c.Timestamp) {
		out.Timestamp = c.Timestamp
	}
	if isHexColor(c.ThreadId) {
		out.ThreadId = c.ThreadId
	}
	if isHexColor(c.Info) {
		out.Info = c.Info
	}
	if isHexColor(c.Debug) {
		out.Debug = c.Debug
	}
	if isHexColor(c.Warn) {
		out.Warn = c.Warn
	}
	if isHexColor(c.Error) {
		out.Error = c.Error
	}
	if isHexColor(c.Logger) {
		out.Logger = c.Logger
	}
	if isHexColor(c.Sql) {
		out.Sql = c.Sql
	}
	if isHexColor(c.Label) {
		out.Label = c.Label
	}
	return out
}

func isHexColor(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, ch := range s[1:] {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

// MachineGroupDefaults 分组级默认连接配置
type MachineGroupDefaults struct {
	Name            string                       `yaml:"name" json:"name"`
	User            string                       `yaml:"user,omitempty" json:"user,omitempty"`
	KeyFile         string                       `yaml:"keyFile,omitempty" json:"keyFile,omitempty"`
	ProxyJump       string                       `yaml:"proxyJump,omitempty" json:"proxyJump,omitempty"`
	StartupCommand  string                       `yaml:"startupCommand,omitempty" json:"startupCommand,omitempty"`
	SftpEncoding    string                       `yaml:"sftpEncoding,omitempty" json:"sftpEncoding,omitempty"`
	AgentForwarding bool                         `yaml:"agentForwarding,omitempty" json:"agentForwarding,omitempty"`
	LocalEcho       bool                         `yaml:"localEcho,omitempty" json:"localEcho,omitempty"`
	ProxyOverride   *define.MachineProxyOverride `yaml:"proxyOverride,omitempty" json:"proxyOverride,omitempty"`
	Tags            []string                     `yaml:"tags,omitempty" json:"tags,omitempty"`
}

// GlobalConfig 全局配置结构
type GlobalConfig struct {
	AppId                    string                 `yaml:"appId" json:"appId"`
	WindowsName              string                 `yaml:"windowsName" json:"windowsName"`
	ConfigFiles              []string               `yaml:"configFile" json:"configFile"`
	LastOpenedFile           string                 `yaml:"lastOpenedFile" json:"lastOpenedFile"`
	LastTaskProject          string                 `yaml:"lastTaskProject,omitempty" json:"lastTaskProject,omitempty"`
	WorkPaths                map[string]string      `yaml:"workPaths" json:"workPaths"`
	Machines                 []define.Machine       `yaml:"machines,omitempty" json:"machines,omitempty"`
	MachineGroups            []string               `yaml:"machineGroups,omitempty" json:"machineGroups,omitempty"`
	MachineGroupDefaultsList []MachineGroupDefaults `yaml:"machineGroupDefaults,omitempty" json:"machineGroupDefaults,omitempty"`
	GlobalAccounts           []GlobalAccount        `yaml:"globalAccounts,omitempty" json:"globalAccounts,omitempty"`
	// FileServers 独立文件服务器（SFTP / FTP），与终端主机列表隔离
	FileServers   []define.FileServer `yaml:"fileServers,omitempty" json:"fileServers,omitempty"`
	ThemeSettings ThemeSettings       `yaml:"themeSettings" json:"themeSettings"`
	ProxySettings ProxySettings       `yaml:"proxySettings" json:"proxySettings"`
	// ShellMonitorIntervalMs Shell 监控面板刷新间隔（毫秒），默认 1000
	ShellMonitorIntervalMs int `yaml:"shellMonitorIntervalMs" json:"shellMonitorIntervalMs"`
	// SSHHandshakeTimeoutSec SSH 握手超时（秒）：TCP 连接 + SSH 协商，Shell 与任务远程执行共用，默认 30
	SSHHandshakeTimeoutSec int `yaml:"sshHandshakeTimeoutSec" json:"sshHandshakeTimeoutSec"`
	// ShellTerminalScrollback xterm 滚动缓冲行数上限，默认 2000
	ShellTerminalScrollback int `yaml:"shellTerminalScrollback" json:"shellTerminalScrollback"`
	// TaskOutputMaxLines 任务执行终端输出行数上限，默认 1000
	TaskOutputMaxLines int `yaml:"taskOutputMaxLines" json:"taskOutputMaxLines"`
	// ShellCommandHistoryMax Shell 命令历史每作用域条数上限，默认 200
	ShellCommandHistoryMax int `yaml:"shellCommandHistoryMax" json:"shellCommandHistoryMax"`
	// AppIconPreset Dock/任务栏图标预设：default | helm | pipeline | shell | split | broadcast | sftp | tunnel | yaml | parallel | secure | custom
	AppIconPreset string `yaml:"appIconPreset" json:"appIconPreset"`
	// StartupFullscreen 启动时最大化窗口（非系统独占全屏）
	StartupFullscreen bool `yaml:"startupFullscreen" json:"startupFullscreen"`
	// WindowOpacity 主窗口不透明度，0.4–1；0 或缺省视为 1
	WindowOpacity float64 `yaml:"windowOpacity,omitempty" json:"windowOpacity"`
	// CloseToTray 点关闭时隐藏到托盘而不是退出（Windows 托盘；其它平台隐藏窗口）
	CloseToTray bool `yaml:"closeToTray,omitempty" json:"closeToTray"`
	// MinimizeToTray 点最小化时隐藏到托盘
	MinimizeToTray bool `yaml:"minimizeToTray,omitempty" json:"minimizeToTray"`
	// HomeMinimizedZone 首页分区最小化："" 双栏；"task" 收起任务；"shell" 收起 Shell（另一侧多列展示）
	HomeMinimizedZone string `yaml:"homeMinimizedZone,omitempty" json:"homeMinimizedZone"`
	// ShellMonitorIntervalSec 旧字段（秒），仅用于迁移
	ShellMonitorIntervalSec int `yaml:"shellMonitorIntervalSec,omitempty" json:"-"`
	// ShellLogHighlight Shell 终端日志关键字高亮；nil 表示默认开启
	ShellLogHighlight *bool `yaml:"shellLogHighlight,omitempty" json:"shellLogHighlight"`
	// ShellLogHighlightColors 日志高亮配色
	ShellLogHighlightColors ShellLogHighlightColors `yaml:"shellLogHighlightColors,omitempty" json:"shellLogHighlightColors"`
	// ShellLogHighlightDisabled 关闭高亮的关键字（缺省或空表示全部开启）
	ShellLogHighlightDisabled []string `yaml:"shellLogHighlightDisabled,omitempty" json:"shellLogHighlightDisabled"`
	// ShellLogHighlightKeywords 自定义高亮关键字
	ShellLogHighlightKeywords []ShellLogHighlightCustomKeyword `yaml:"shellLogHighlightKeywords,omitempty" json:"shellLogHighlightKeywords"`
	// ShellAsciiInput Shell 终端获得焦点时临时关闭中文组词（失焦/离开 Shell 后恢复）；nil 表示默认开启
	ShellAsciiInput *bool `yaml:"shellAsciiInput,omitempty" json:"shellAsciiInput"`
	// SftpUseCompressedUpload 目录上传默认走压缩包（zip）再远端解压；nil 表示默认开启
	SftpUseCompressedUpload *bool `yaml:"sftpUseCompressedUpload,omitempty" json:"sftpUseCompressedUpload"`
	// SftpSkipUnchanged 传输时跳过大小与修改时间均一致的文件；nil 表示默认开启
	SftpSkipUnchanged *bool `yaml:"sftpSkipUnchanged,omitempty" json:"sftpSkipUnchanged,omitempty"`
	// SftpTransferMaxConcurrent 全局传输并发数；0/缺省表示 8，范围 1–16
	SftpTransferMaxConcurrent int `yaml:"sftpTransferMaxConcurrent,omitempty" json:"sftpTransferMaxConcurrent,omitempty"`
	// ShellSessionRestore 应用重启后恢复上次关闭前的 Shell 标签页；nil/缺省表示关闭
	ShellSessionRestore *bool `yaml:"shellSessionRestore,omitempty" json:"shellSessionRestore"`
	// ShellCursorLineHighlight 终端光标行高亮；nil/缺省表示关闭
	ShellCursorLineHighlight *bool `yaml:"shellCursorLineHighlight,omitempty" json:"shellCursorLineHighlight"`
	// ShellLineTimestamps 新输出行前缀时间戳；nil/缺省表示关闭
	ShellLineTimestamps *bool `yaml:"shellLineTimestamps,omitempty" json:"shellLineTimestamps"`
	// ShellPasswordAssist 检测到 Password:/密码 提示时显示终端底部输入条；nil 表示默认开启
	ShellPasswordAssist *bool `yaml:"shellPasswordAssist,omitempty" json:"shellPasswordAssist"`
	// SftpDefaultOpener 无扩展名关联时的默认打开方式：ask | builtin-editor | system-app（空等同 ask）
	SftpDefaultOpener string `yaml:"sftpDefaultOpener,omitempty" json:"sftpDefaultOpener,omitempty"`
	// SftpDefaultSystemApp 默认打开方式为 system-app 时的应用程序
	SftpDefaultSystemApp *SftpSystemApp `yaml:"sftpDefaultSystemApp,omitempty" json:"sftpDefaultSystemApp,omitempty"`
	// SftpAutoSync 外置应用打开后监听本地改动并回传远端；nil 表示默认开启
	SftpAutoSync *bool `yaml:"sftpAutoSync,omitempty" json:"sftpAutoSync,omitempty"`
	// SftpFileAssociations 按扩展名的打开方式（键为无点扩展名，如 go；无扩展名用 file）
	SftpFileAssociations map[string]SftpFileAssociation `yaml:"sftpFileAssociations,omitempty" json:"sftpFileAssociations,omitempty"`
	// ExternalEditorCommand 外置编辑器命令（空则系统默认打开）；可用 {path} 占位；兼容旧配置
	ExternalEditorCommand string `yaml:"externalEditorCommand,omitempty" json:"externalEditorCommand,omitempty"`
	// FileAssociations 扩展名 → 打开命令（如 ".go": "code {path}"）；兼容旧配置
	FileAssociations map[string]string `yaml:"fileAssociations,omitempty" json:"fileAssociations,omitempty"`
}

// SftpSystemApp 用于打开远端文件的本地应用程序
type SftpSystemApp struct {
	Path string `yaml:"path" json:"path"`
	Name string `yaml:"name" json:"name"`
}

// SftpFileAssociation 扩展名打开关联
type SftpFileAssociation struct {
	OpenerType string         `yaml:"openerType" json:"openerType"` // builtin-editor | system-app
	SystemApp  *SftpSystemApp `yaml:"systemApp,omitempty" json:"systemApp,omitempty"`
}

// ShellSessionRestoreEnabled 应用重启后是否恢复 Shell 标签页（默认关闭）
func ShellSessionRestoreEnabled(cfg *GlobalConfig) bool {
	if cfg == nil || cfg.ShellSessionRestore == nil {
		return false
	}
	return *cfg.ShellSessionRestore
}

// NormalizeHomeMinimizedZone 校验首页最小化分区
func NormalizeHomeMinimizedZone(zone string) string {
	switch strings.TrimSpace(zone) {
	case "task", "shell":
		return strings.TrimSpace(zone)
	default:
		return ""
	}
}

// NormalizeWindowsName 窗口标题：空值或旧默认名 FlashDock 归一为 FlashShell
func NormalizeWindowsName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "FlashDock" {
		return "FlashShell"
	}
	return name
}

// NormalizeAppIconPreset 校验 Dock 图标预设 id
func NormalizeAppIconPreset(preset string) string {
	switch strings.TrimSpace(preset) {
	case "glass", "obsidian", "sunset", "emerald", "glacier", "nebula",
		"bolt-glass", "bolt-obsidian", "bolt-sunset", "bolt-emerald", "bolt-glacier", "bolt-nebula",
		"helm", "pipeline", "shell", "split", "broadcast", "sftp", "tunnel", "yaml", "parallel", "secure", "custom":
		return strings.TrimSpace(preset)
	// 兼容旧预设 id → 相近风格
	case "aurora", "ocean":
		return "glass"
	case "midnight", "slate":
		return "obsidian"
	case "lime", "teal", "green":
		return "emerald"
	case "frost":
		return "glacier"
	case "gold", "amber":
		return "sunset"
	case "purple", "rose":
		return "nebula"
	case "ember":
		return "secure"
	default:
		return "default"
	}
}

// GlobalConfigManager 全局配置管理器
type GlobalConfigManager struct {
	configPath string
	config     *GlobalConfig
}

// NewGlobalConfigManager 创建全局配置管理器
func NewGlobalConfigManager(configPath string) *GlobalConfigManager {
	if configPath == "" {
		configHome, err := ConfigHomeDir()
		if err != nil {
			configPath = "global_config.yaml"
		} else {
			configPath = filepath.Join(configHome, "global_config.yaml")
		}
	}
	return &GlobalConfigManager{
		configPath: configPath,
	}
}

// LoadGlobalConfig 加载全局配置文件
func (gcm *GlobalConfigManager) LoadGlobalConfig() (*GlobalConfig, error) {
	expandedPath := expandPath(gcm.configPath)

	configDir := filepath.Dir(expandedPath)
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return nil, fmt.Errorf("创建配置目录失败: %w", err)
	}

	data, err := os.ReadFile(expandedPath)
	if err != nil {
		if os.IsNotExist(err) {
			if err := gcm.createDefaultGlobalConfig(); err != nil {
				return nil, fmt.Errorf("创建默认全局配置失败: %w", err)
			}
			data, err = os.ReadFile(expandedPath)
			if err != nil {
				return nil, fmt.Errorf("读取全局配置文件失败: %w", err)
			}
		} else {
			return nil, fmt.Errorf("读取全局配置文件失败: %w", err)
		}
	}

	// 文件已存在但为空时，不覆盖为默认配置
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, fmt.Errorf("全局配置文件为空: %s", expandedPath)
	}

	var config GlobalConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("解析全局配置文件失败: %w", err)
	}

	gcm.config = &config
	dirty := gcm.ensureMachineIDs() || gcm.ensureGlobalAccountIDs()
	if gcm.ensureFileServerIDs() {
		dirty = true
	}
	if gcm.migrateShellMonitorInterval() {
		dirty = true
	}
	normalizedZone := NormalizeHomeMinimizedZone(gcm.config.HomeMinimizedZone)
	if gcm.config.HomeMinimizedZone != normalizedZone {
		gcm.config.HomeMinimizedZone = normalizedZone
		dirty = true
	}
	if dirty {
		if err := gcm.SaveGlobalConfig(gcm.config); err != nil {
			return nil, fmt.Errorf("迁移配置失败: %w", err)
		}
	}
	return &config, nil
}

// migrateShellMonitorInterval 将旧的秒级间隔迁到毫秒
func (gcm *GlobalConfigManager) migrateShellMonitorInterval() bool {
	if gcm.config == nil {
		return false
	}
	if gcm.config.ShellMonitorIntervalMs > 0 {
		if gcm.config.ShellMonitorIntervalSec != 0 {
			gcm.config.ShellMonitorIntervalSec = 0
			return true
		}
		return false
	}
	if gcm.config.ShellMonitorIntervalSec > 0 {
		gcm.config.ShellMonitorIntervalMs = gcm.config.ShellMonitorIntervalSec * 1000
		gcm.config.ShellMonitorIntervalSec = 0
		return true
	}
	return false
}

// migrateLegacyLogPath 已废弃（执行日志功能已移除）

// SaveGlobalConfig 保存全局配置文件
func (gcm *GlobalConfigManager) SaveGlobalConfig(config *GlobalConfig) error {
	data, err := yaml.Marshal(config)
	if err != nil {
		return fmt.Errorf("序列化全局配置失败: %w", err)
	}

	expandedPath := expandPath(gcm.configPath)

	// 确保目录存在
	configDir := filepath.Dir(expandedPath)
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}

	if err := os.WriteFile(expandedPath, data, 0644); err != nil {
		return fmt.Errorf("保存全局配置文件失败: %w", err)
	}

	gcm.config = config
	return nil
}

// GetConfig 获取全局配置
func (gcm *GlobalConfigManager) GetConfig() *GlobalConfig {
	return gcm.config
}

// GetConfigPath 获取全局配置文件路径
func (gcm *GlobalConfigManager) GetConfigPath() string {
	return gcm.configPath
}

// normalizeConfigPath 规范化路径用于比较（Windows 下忽略大小写）
func normalizeConfigPath(path string) string {
	path = expandPath(path)
	path = filepath.Clean(path)
	return strings.ToLower(path)
}

// UpdateLastOpenedFile 更新最后打开的配置文件（仅在实际变更时写入磁盘）
func (gcm *GlobalConfigManager) UpdateLastOpenedFile(filePath string) error {
	if gcm.config == nil {
		if _, err := gcm.LoadGlobalConfig(); err != nil {
			return err
		}
	}

	if normalizeConfigPath(gcm.config.LastOpenedFile) == normalizeConfigPath(filePath) {
		return nil
	}

	gcm.config.LastOpenedFile = filePath
	return gcm.SaveGlobalConfig(gcm.config)
}

// GetLastOpenedFile 获取最后打开的配置文件路径
func (gcm *GlobalConfigManager) GetLastOpenedFile() string {
	if gcm.config == nil {
		return ""
	}
	return gcm.config.LastOpenedFile
}

// UpdateLastTaskProject 记住任务模式最后一次进入的项目（仅变更时写盘）
func (gcm *GlobalConfigManager) UpdateLastTaskProject(name string) error {
	name = strings.TrimSpace(name)
	if gcm.config == nil {
		if _, err := gcm.LoadGlobalConfig(); err != nil {
			return err
		}
	}
	if strings.TrimSpace(gcm.config.LastTaskProject) == name {
		return nil
	}
	gcm.config.LastTaskProject = name
	return gcm.SaveGlobalConfig(gcm.config)
}

// GetLastTaskProject 任务模式上次进入的项目名
func (gcm *GlobalConfigManager) GetLastTaskProject() string {
	if gcm.config == nil {
		return ""
	}
	return strings.TrimSpace(gcm.config.LastTaskProject)
}

// AddConfigFile 添加配置文件路径
func (gcm *GlobalConfigManager) AddConfigFile(filePath string) error {
	if gcm.config == nil {
		if _, err := gcm.LoadGlobalConfig(); err != nil {
			return err
		}
	}

	// 检查是否已存在
	for _, existing := range gcm.config.ConfigFiles {
		if existing == filePath {
			return nil // 已存在，不需要添加
		}
	}

	gcm.config.ConfigFiles = append(gcm.config.ConfigFiles, filePath)
	return gcm.SaveGlobalConfig(gcm.config)
}

// RemoveConfigFile 移除配置文件路径
func (gcm *GlobalConfigManager) RemoveConfigFile(filePath string) error {
	if gcm.config == nil {
		if _, err := gcm.LoadGlobalConfig(); err != nil {
			return err
		}
	}

	for i, existing := range gcm.config.ConfigFiles {
		if existing == filePath {
			gcm.config.ConfigFiles = append(gcm.config.ConfigFiles[:i], gcm.config.ConfigFiles[i+1:]...)
			break
		}
	}

	return gcm.SaveGlobalConfig(gcm.config)
}

// ReplaceWorkPaths 替换字符串中的工作路径变量
func (gcm *GlobalConfigManager) ReplaceWorkPaths(input string) string {
	if gcm.config == nil || gcm.config.WorkPaths == nil {
		return input
	}

	result := input
	for key, value := range gcm.config.WorkPaths {
		placeholder := fmt.Sprintf("${%s}", key)
		result = strings.ReplaceAll(result, placeholder, value)
	}

	return result
}

// createDefaultGlobalConfig 创建默认全局配置
func (gcm *GlobalConfigManager) createDefaultGlobalConfig() error {
	defaultCfgPath := DefaultConfigPath()
	defaultConfig := &GlobalConfig{
		AppId:       "com.runner",
		WindowsName: "FlashShell",
		ConfigFiles: []string{
			defaultCfgPath,
		},
		LastOpenedFile: defaultCfgPath,
		WorkPaths: map[string]string{
			"HOME": "~",
		},
		ThemeSettings: ThemeSettings{
			Mode:            "light",
			UiAccent:        "blue",
			TerminalPreset:  "classic",
			UiFontFamily:    "system",
			UiFontSize:      14,
			ShellFontFamily: "consolas",
			ShellFontSize:   13,
			ShellLineHeight: 1.2,
		},
		ProxySettings: ProxySettings{
			Mode: "none",
			Type: "http",
			Host: "",
			Port: 7890,
		},
		ShellMonitorIntervalMs:  1000,
		SSHHandshakeTimeoutSec:  30,
		ShellTerminalScrollback: 2000,
		TaskOutputMaxLines:      1000,
		ShellCommandHistoryMax:  200,
		AppIconPreset:           "default",
		ShellLogHighlight:       boolPtr(true),
		ShellLogHighlightColors: DefaultShellLogHighlightColors(),
		ShellAsciiInput:         boolPtr(true),
		SftpUseCompressedUpload: boolPtr(true),
	}

	return gcm.SaveGlobalConfig(defaultConfig)
}

func boolPtr(v bool) *bool { return &v }

// ShellLogHighlightEnabled 日志高亮是否开启（缺省 true）
func ShellLogHighlightEnabled(cfg *GlobalConfig) bool {
	if cfg == nil || cfg.ShellLogHighlight == nil {
		return true
	}
	return *cfg.ShellLogHighlight
}

// ShellAsciiInputEnabled Shell 终端临时英文输入是否开启（缺省 true）
func ShellAsciiInputEnabled(cfg *GlobalConfig) bool {
	if cfg == nil || cfg.ShellAsciiInput == nil {
		return true
	}
	return *cfg.ShellAsciiInput
}

// SftpUseCompressedUploadEnabled 目录上传是否默认压缩（缺省 true）
func SftpUseCompressedUploadEnabled(cfg *GlobalConfig) bool {
	if cfg == nil || cfg.SftpUseCompressedUpload == nil {
		return true
	}
	return *cfg.SftpUseCompressedUpload
}

// SftpSkipUnchangedEnabled 是否跳过未变更文件（缺省 true）
func SftpSkipUnchangedEnabled(cfg *GlobalConfig) bool {
	if cfg == nil || cfg.SftpSkipUnchanged == nil {
		return true
	}
	return *cfg.SftpSkipUnchanged
}

// NormalizeSftpTransferMaxConcurrent 校验传输并发（默认 8，范围 1–16）
func NormalizeSftpTransferMaxConcurrent(n int) int {
	if n <= 0 {
		return 8
	}
	if n > 16 {
		return 16
	}
	return n
}

// SftpTransferMaxConcurrentValue 读取传输并发配置
func SftpTransferMaxConcurrentValue(cfg *GlobalConfig) int {
	if cfg == nil {
		return 8
	}
	return NormalizeSftpTransferMaxConcurrent(cfg.SftpTransferMaxConcurrent)
}

// SftpAutoSyncEnabled 外置打开是否自动回传（缺省 true）
func SftpAutoSyncEnabled(cfg *GlobalConfig) bool {
	if cfg == nil || cfg.SftpAutoSync == nil {
		return true
	}
	return *cfg.SftpAutoSync
}

// NormalizeSftpDefaultOpener 校验默认打开方式
func NormalizeSftpDefaultOpener(v string) string {
	switch strings.TrimSpace(v) {
	case "builtin-editor", "system-app":
		return strings.TrimSpace(v)
	default:
		return "ask"
	}
}

// NormalizeSftpFileExtension 规范化扩展名键（无前导点，小写；空 → file）
func NormalizeSftpFileExtension(ext string) string {
	ext = strings.TrimSpace(strings.ToLower(ext))
	ext = strings.TrimPrefix(ext, ".")
	if ext == "" {
		return "file"
	}
	return ext
}

// NormalizeSftpFileAssociations 清洗扩展名关联表
func NormalizeSftpFileAssociations(m map[string]SftpFileAssociation) map[string]SftpFileAssociation {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]SftpFileAssociation, len(m))
	for k, v := range m {
		ext := NormalizeSftpFileExtension(k)
		opener := strings.TrimSpace(v.OpenerType)
		if opener != "builtin-editor" && opener != "system-app" {
			continue
		}
		entry := SftpFileAssociation{OpenerType: opener}
		if opener == "system-app" && v.SystemApp != nil {
			path := strings.TrimSpace(v.SystemApp.Path)
			if path == "" {
				continue
			}
			name := strings.TrimSpace(v.SystemApp.Name)
			if name == "" {
				name = filepath.Base(path)
				name = strings.TrimSuffix(name, filepath.Ext(name))
			}
			entry.SystemApp = &SftpSystemApp{Path: path, Name: name}
		} else if opener == "system-app" {
			continue
		}
		out[ext] = entry
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ShellCursorLineHighlightEnabled 光标行高亮是否开启（缺省 false）
func ShellCursorLineHighlightEnabled(cfg *GlobalConfig) bool {
	if cfg == nil || cfg.ShellCursorLineHighlight == nil {
		return false
	}
	return *cfg.ShellCursorLineHighlight
}

// ShellLineTimestampsEnabled 行时间戳是否开启（缺省 false）
func ShellLineTimestampsEnabled(cfg *GlobalConfig) bool {
	if cfg == nil || cfg.ShellLineTimestamps == nil {
		return false
	}
	return *cfg.ShellLineTimestamps
}

// ShellTabHibernateEnabled 非活动标签是否休眠（缺省 true）
func ShellTabHibernateEnabled(cfg *GlobalConfig) bool {
	if cfg == nil || cfg.ThemeSettings.ShellTabHibernate == nil {
		return true
	}
	return *cfg.ThemeSettings.ShellTabHibernate
}

// ThemeShellTabHibernateEnabled 主题设置中的标签休眠开关（缺省 true）
func ThemeShellTabHibernateEnabled(ts ThemeSettings) bool {
	if ts.ShellTabHibernate == nil {
		return true
	}
	return *ts.ShellTabHibernate
}

// ShellPasswordAssistEnabled 密码提示辅助输入是否开启（缺省 true）
func ShellPasswordAssistEnabled(cfg *GlobalConfig) bool {
	if cfg == nil || cfg.ShellPasswordAssist == nil {
		return true
	}
	return *cfg.ShellPasswordAssist
}

// AddMachine 添加或更新机器配置（按 ID）
func (gcm *GlobalConfigManager) AddMachine(machine *define.Machine) error {
	if gcm.config == nil {
		if _, err := gcm.LoadGlobalConfig(); err != nil {
			return err
		}
	}

	machine.EnsureID()
	gcm.EnsureMachineGroupRegistered(machine.Group)
	for i, existing := range gcm.config.Machines {
		if existing.ID == machine.ID {
			gcm.config.Machines[i] = *machine
			return gcm.SaveGlobalConfig(gcm.config)
		}
	}

	gcm.config.Machines = append(gcm.config.Machines, *machine)
	return gcm.SaveGlobalConfig(gcm.config)
}

// GetMachine 根据 ID 获取机器配置
func (gcm *GlobalConfigManager) GetMachine(id string) *define.Machine {
	if gcm.config == nil || id == "" {
		return nil
	}

	for _, machine := range gcm.config.Machines {
		if machine.ID == id {
			return &machine
		}
	}
	return nil
}

// GetMachineByName 根据名称获取机器配置
func (gcm *GlobalConfigManager) GetMachineByName(name string) *define.Machine {
	if gcm.config == nil || name == "" {
		return nil
	}

	for _, machine := range gcm.config.Machines {
		if machine.Name == name {
			return &machine
		}
	}
	return nil
}

// RemoveMachine 按 ID 移除机器配置
func (gcm *GlobalConfigManager) RemoveMachine(id string) error {
	if gcm.config == nil {
		if _, err := gcm.LoadGlobalConfig(); err != nil {
			return err
		}
	}

	for i, machine := range gcm.config.Machines {
		if machine.ID == id {
			gcm.config.Machines = append(gcm.config.Machines[:i], gcm.config.Machines[i+1:]...)
			return gcm.SaveGlobalConfig(gcm.config)
		}
	}

	return fmt.Errorf("机器配置 '%s' 不存在", id)
}

func (gcm *GlobalConfigManager) ensureMachineIDs() bool {
	if gcm.config == nil {
		return false
	}
	changed := false
	for i := range gcm.config.Machines {
		if gcm.config.Machines[i].ID == "" {
			gcm.config.Machines[i].EnsureID()
			changed = true
		}
	}
	return changed
}

// GetAllMachines 获取所有机器配置
func (gcm *GlobalConfigManager) GetAllMachines() []define.Machine {
	if gcm.config == nil {
		return []define.Machine{}
	}

	return gcm.config.Machines
}

// AddWorkPath 添加工作路径
func (gcm *GlobalConfigManager) AddWorkPath(key, value string) error {
	if gcm.config == nil {
		if _, err := gcm.LoadGlobalConfig(); err != nil {
			return err
		}
	}

	if gcm.config.WorkPaths == nil {
		gcm.config.WorkPaths = make(map[string]string)
	}

	gcm.config.WorkPaths[key] = value
	return gcm.SaveGlobalConfig(gcm.config)
}

// UpdateWorkPath 更新工作路径
func (gcm *GlobalConfigManager) UpdateWorkPath(key, value string) error {
	return gcm.AddWorkPath(key, value) // 添加和更新逻辑相同
}

// RemoveWorkPath 移除工作路径
func (gcm *GlobalConfigManager) RemoveWorkPath(key string) error {
	if gcm.config == nil {
		if _, err := gcm.LoadGlobalConfig(); err != nil {
			return err
		}
	}

	if gcm.config.WorkPaths == nil {
		return fmt.Errorf("工作路径 '%s' 不存在", key)
	}

	if _, exists := gcm.config.WorkPaths[key]; !exists {
		return fmt.Errorf("工作路径 '%s' 不存在", key)
	}

	delete(gcm.config.WorkPaths, key)
	return gcm.SaveGlobalConfig(gcm.config)
}

// GetWorkPath 获取工作路径
func (gcm *GlobalConfigManager) GetWorkPath(key string) (string, bool) {
	if gcm.config == nil || gcm.config.WorkPaths == nil {
		return "", false
	}

	value, exists := gcm.config.WorkPaths[key]
	return value, exists
}

// GetAllWorkPaths 获取所有工作路径
func (gcm *GlobalConfigManager) GetAllWorkPaths() map[string]string {
	if gcm.config == nil {
		return make(map[string]string)
	}

	if gcm.config.WorkPaths == nil {
		return make(map[string]string)
	}

	// 返回副本，避免外部修改
	result := make(map[string]string)
	for k, v := range gcm.config.WorkPaths {
		result[k] = v
	}

	return result
}
