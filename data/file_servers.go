package data

import (
	"fmt"
	"sort"
	"strings"

	"FlashDock/define"
)

func (gcm *GlobalConfigManager) ensureFileServerIDs() bool {
	if gcm.config == nil {
		return false
	}
	changed := false
	for i := range gcm.config.FileServers {
		if gcm.config.FileServers[i].ID == "" {
			gcm.config.FileServers[i].EnsureID()
			changed = true
		}
	}
	return changed
}

// ListFileServers 返回文件服务器列表（仅明文提示字段，不解密）
func (gcm *GlobalConfigManager) ListFileServers() ([]define.FileServer, error) {
	cfg, err := gcm.LoadGlobalConfig()
	if err != nil {
		return nil, err
	}
	out := make([]define.FileServer, 0, len(cfg.FileServers))
	for _, s := range cfg.FileServers {
		s.HasPassword = s.EncryptedData != ""
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// GetFileServer 按 ID 取文件服务器副本
func (gcm *GlobalConfigManager) GetFileServer(id string) (*define.FileServer, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("文件服务器 ID 为空")
	}
	cfg, err := gcm.LoadGlobalConfig()
	if err != nil {
		return nil, err
	}
	for _, s := range cfg.FileServers {
		if s.ID == id {
			cp := s
			cp.HasPassword = cp.EncryptedData != ""
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("文件服务器不存在")
}

// SaveFileServer 新增或更新文件服务器；Password 留空且未要求清除时保留原密码
func (gcm *GlobalConfigManager) SaveFileServer(form *define.FileServerForm) (*define.FileServer, error) {
	if form == nil {
		return nil, fmt.Errorf("参数无效")
	}
	cfg, err := gcm.LoadGlobalConfig()
	if err != nil {
		return nil, err
	}
	server := form.FileServer
	server.ListHost = strings.TrimSpace(server.ListHost)
	server.ListUser = strings.TrimSpace(server.ListUser)
	if server.ListHost == "" {
		return nil, fmt.Errorf("请填写服务器地址")
	}
	server.Normalize()

	idx := -1
	if server.ID != "" {
		for i := range cfg.FileServers {
			if cfg.FileServers[i].ID == server.ID {
				idx = i
				break
			}
		}
	}
	server.EnsureID()

	password := form.Password
	passphrase := form.KeyPassphrase
	if idx >= 0 && !form.ClearPassword {
		old := cfg.FileServers[idx]
		if prev, err := old.GetSensitiveData(); err == nil && prev != nil {
			if password == "" {
				password = prev.Password
			}
			if passphrase == "" {
				passphrase = prev.KeyPassphrase
			}
		}
	}
	if server.ProxyOverride != nil {
		if server.ProxyOverride.Password == "" && idx >= 0 && cfg.FileServers[idx].ProxyOverride != nil {
			server.ProxyOverride.EncryptedPassword = cfg.FileServers[idx].ProxyOverride.EncryptedPassword
		} else if err := server.ProxyOverride.PrepareMachineProxyPasswordForSave(); err != nil {
			return nil, err
		}
		server.ProxyOverride.Password = ""
	}
	if err := server.SetSensitiveData(&define.SensitiveData{
		Host:          server.ListHost,
		Port:          server.ListPort,
		User:          server.ListUser,
		Password:      password,
		KeyPassphrase: passphrase,
	}); err != nil {
		return nil, err
	}
	server.ClearSensitiveData()
	server.HasPassword = false

	if idx >= 0 {
		cfg.FileServers[idx] = server
	} else {
		cfg.FileServers = append(cfg.FileServers, server)
	}
	if err := gcm.SaveGlobalConfig(cfg); err != nil {
		return nil, err
	}
	out := server
	out.HasPassword = password != ""
	return &out, nil
}

// DeleteFileServer 删除文件服务器
func (gcm *GlobalConfigManager) DeleteFileServer(id string) error {
	id = strings.TrimSpace(id)
	cfg, err := gcm.LoadGlobalConfig()
	if err != nil {
		return err
	}
	for i := range cfg.FileServers {
		if cfg.FileServers[i].ID == id {
			cfg.FileServers = append(cfg.FileServers[:i], cfg.FileServers[i+1:]...)
			return gcm.SaveGlobalConfig(cfg)
		}
	}
	return fmt.Errorf("文件服务器不存在")
}

// ListFileServers 文件服务器列表
func (cm *ConfigManager) ListFileServers() ([]define.FileServer, error) {
	if cm.globalConfigManager == nil {
		return nil, fmt.Errorf("全局配置管理器未初始化")
	}
	return cm.globalConfigManager.ListFileServers()
}

// GetFileServer 按 ID 获取文件服务器
func (cm *ConfigManager) GetFileServer(id string) (*define.FileServer, error) {
	if cm.globalConfigManager == nil {
		return nil, fmt.Errorf("全局配置管理器未初始化")
	}
	return cm.globalConfigManager.GetFileServer(id)
}

// SaveFileServer 保存文件服务器
func (cm *ConfigManager) SaveFileServer(form *define.FileServerForm) (*define.FileServer, error) {
	if cm.globalConfigManager == nil {
		return nil, fmt.Errorf("全局配置管理器未初始化")
	}
	return cm.globalConfigManager.SaveFileServer(form)
}

// DeleteFileServer 删除文件服务器
func (cm *ConfigManager) DeleteFileServer(id string) error {
	if cm.globalConfigManager == nil {
		return fmt.Errorf("全局配置管理器未初始化")
	}
	return cm.globalConfigManager.DeleteFileServer(id)
}
