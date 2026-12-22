package machine

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"FlashDock/define"

	"github.com/google/uuid"
)

// FileSessionPrefix 独立文件会话 ID 前缀，与终端会话区分
const FileSessionPrefix = "fs:"

// IsFileSessionID 是否为独立文件会话 ID
func IsFileSessionID(id string) bool {
	return strings.HasPrefix(strings.TrimSpace(id), FileSessionPrefix)
}

// NewFileSessionID 生成文件会话 ID
func NewFileSessionID() string {
	return FileSessionPrefix + uuid.NewString()
}

// FileSession 一个文件会话：客户端 + 展示状态
type FileSession struct {
	Client RemoteFileClient
	Status define.FileSessionStatus
}

// FileSessionPool 文件会话池
type FileSessionPool struct {
	mu       sync.RWMutex
	sessions map[string]*FileSession
}

// NewFileSessionPool 创建会话池
func NewFileSessionPool() *FileSessionPool {
	return &FileSessionPool{sessions: map[string]*FileSession{}}
}

// Add 登记会话
func (p *FileSessionPool) Add(s *FileSession) {
	if p == nil || s == nil || s.Status.SessionID == "" {
		return
	}
	p.mu.Lock()
	old := p.sessions[s.Status.SessionID]
	p.sessions[s.Status.SessionID] = s
	p.mu.Unlock()
	if old != nil && old.Client != nil && old.Client != s.Client {
		_ = old.Client.Close()
	}
}

// Get 获取会话
func (p *FileSessionPool) Get(id string) (*FileSession, error) {
	if p == nil {
		return nil, fmt.Errorf("文件会话不存在")
	}
	p.mu.RLock()
	s := p.sessions[strings.TrimSpace(id)]
	p.mu.RUnlock()
	if s == nil || s.Client == nil {
		return nil, fmt.Errorf("文件会话不存在或已断开")
	}
	return s, nil
}

// Client 获取会话客户端
func (p *FileSessionPool) Client(id string) (RemoteFileClient, error) {
	s, err := p.Get(id)
	if err != nil {
		return nil, err
	}
	if !s.Client.IsAlive() {
		return nil, fmt.Errorf("文件会话已断开，请重新连接")
	}
	return s.Client, nil
}

// Remove 断开并移除会话
func (p *FileSessionPool) Remove(id string) error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	s := p.sessions[strings.TrimSpace(id)]
	delete(p.sessions, strings.TrimSpace(id))
	p.mu.Unlock()
	if s == nil || s.Client == nil {
		return nil
	}
	return s.Client.Close()
}

// List 列出会话状态（按连接时间）
func (p *FileSessionPool) List() []define.FileSessionStatus {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	out := make([]define.FileSessionStatus, 0, len(p.sessions))
	for _, s := range p.sessions {
		st := s.Status
		st.Connected = s.Client != nil && s.Client.IsAlive()
		out = append(out, st)
	}
	p.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ConnectedAt < out[j].ConnectedAt })
	return out
}

// DisconnectAll 断开全部会话（退出 / 锁定保险库）
func (p *FileSessionPool) DisconnectAll() {
	if p == nil {
		return
	}
	p.mu.Lock()
	all := p.sessions
	p.sessions = map[string]*FileSession{}
	p.mu.Unlock()
	for _, s := range all {
		if s != nil && s.Client != nil {
			_ = s.Client.Close()
		}
	}
}

// Len 会话数量
func (p *FileSessionPool) Len() int {
	if p == nil {
		return 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.sessions)
}
