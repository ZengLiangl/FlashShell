package app

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"FlashDock/define"
	"FlashDock/machine"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// dockerLogStream 一条容器日志跟随流的运行时状态。
type dockerLogStream struct {
	id          string
	machineName string
	containerID string
	aux         *machine.ShellAuxManager
	stop        func()
	mu          sync.Mutex
	stopped     bool
}

var dockerLogSeq uint64

// GetShellDockerContainers 获取容器列表（只读）。
func (a *App) GetShellDockerContainers(machineName string) *define.ShellDockerContainers {
	aux, err := a.getShellAux(machineName)
	if err != nil {
		return &define.ShellDockerContainers{
			MachineName: machineName,
			Containers:  []define.ShellDockerContainer{},
			Error:       err.Error(),
			UpdatedAt:   time.Now().Unix(),
		}
	}
	out := aux.FetchDockerContainers()
	if out.MachineName == "" {
		out.MachineName = machineName
	}
	return out
}

// GetShellDockerImages 获取本地镜像列表（按需）。
func (a *App) GetShellDockerImages(machineName string) *define.ShellDockerImages {
	aux, err := a.getShellAux(machineName)
	if err != nil {
		return &define.ShellDockerImages{
			MachineName: machineName,
			Images:      []define.ShellDockerImage{},
			Error:       err.Error(),
			UpdatedAt:   time.Now().Unix(),
		}
	}
	out := aux.FetchDockerImages()
	if out.MachineName == "" {
		out.MachineName = machineName
	}
	return out
}

// GetShellDockerDiskUsage 获取磁盘占用（按需）。
func (a *App) GetShellDockerDiskUsage(machineName string) *define.ShellDockerDiskUsage {
	aux, err := a.getShellAux(machineName)
	if err != nil {
		return &define.ShellDockerDiskUsage{
			MachineName: machineName,
			Rows:        []define.ShellDockerDiskRow{},
			Error:       err.Error(),
			UpdatedAt:   time.Now().Unix(),
		}
	}
	out := aux.FetchDockerDiskUsage()
	if out.MachineName == "" {
		out.MachineName = machineName
	}
	return out
}

// ShellDockerAction 执行白名单容器动作：start/stop/restart/pause/unpause/remove。
func (a *App) ShellDockerAction(machineName, containerID, action string) error {
	if !machine.IsDockerContainerID(containerID) {
		return fmt.Errorf("容器 ID 非法")
	}
	aux, err := a.getShellAux(machineName)
	if err != nil {
		return err
	}
	return aux.RunDockerAction(action, containerID)
}

// OpenContainerTerminal 新建远程会话并在 shell 就绪后进入容器。
func (a *App) OpenContainerTerminal(machineName, containerID string) (string, error) {
	if machine.IsLocalShellID(machineName) {
		return "", fmt.Errorf("本地终端不支持进入容器")
	}
	if err := a.requireUnlocked(); err != nil {
		return "", err
	}
	if !machine.IsDockerContainerID(containerID) {
		return "", fmt.Errorf("容器 ID 非法")
	}
	configName := a.remoteConfigName(machineName)
	machineConfig := a.configManager.GetMachine(configName)
	if machineConfig == nil {
		return "", fmt.Errorf("未找到机器配置: %s", configName)
	}
	prepared, err := a.machineForConnect(machineConfig)
	if err != nil {
		return "", err
	}
	workVars := a.configManager.GetWorkPathVars()
	execCmd := machine.DockerExecCommand(containerID) + "\n"
	sessionID, err := a.shellPool.Connect(prepared, workVars, a.shellHandlerFor, func(id string, connectErr error) {
		if connectErr == nil {
			a.onRemoteShellConnected(id, machineConfig, configName)
			// 等 shell 就绪后进入容器（对齐 on-connect 片段的发送时机）
			go func() {
				time.Sleep(700 * time.Millisecond)
				_ = a.SendShellInput(id, execCmd)
			}()
		}
		a.emitShellSessions()
	})
	if err != nil {
		return "", err
	}
	go a.emitShellSessions()
	return sessionID, nil
}

// StartContainerLogs 建立容器日志跟随流，返回 streamID；前端用 StopContainerLogs 关闭。
func (a *App) StartContainerLogs(machineName, containerID string, opts define.ShellDockerLogOptions) (string, error) {
	if !machine.IsDockerContainerID(containerID) {
		return "", fmt.Errorf("容器 ID 非法")
	}
	aux, err := a.getShellAux(machineName)
	if err != nil {
		return "", err
	}
	if opts.Tail < 0 {
		opts.Tail = 200
	}

	streamID := fmt.Sprintf("dl-%d-%d", time.Now().UnixNano(), atomic.AddUint64(&dockerLogSeq, 1))
	stream := &dockerLogStream{
		id:          streamID,
		machineName: machineName,
		containerID: containerID,
		aux:         aux,
	}

	sink := func(line string) {
		a.emitDockerLogChunk(streamID, line)
	}
	onEnd := func(runErr error) {
		stream.mu.Lock()
		already := stream.stopped
		stream.mu.Unlock()
		a.removeDockerLogStream(streamID)
		if !already {
			a.emitDockerLogEnd(streamID, runErr)
		}
	}
	// 先把流放进注册表再启动：一次性日志可能瞬间结束，否则 onEnd 会先删（不存在）
	// 再被下面的赋值重新插入，留下空壳。
	a.dockerLogMu.Lock()
	a.dockerLogs[streamID] = stream
	a.dockerLogMu.Unlock()

	stop, err := aux.StreamDockerLogs(containerID, opts, sink, onEnd)
	if err != nil {
		a.removeDockerLogStream(streamID)
		return "", err
	}
	stream.stop = func() {
		stream.mu.Lock()
		stream.stopped = true
		stream.mu.Unlock()
		stop()
	}
	return streamID, nil
}

// StopContainerLogs 关闭指定日志流。
func (a *App) StopContainerLogs(streamID string) error {
	stream := a.takeDockerLogStream(streamID)
	if stream == nil {
		return nil
	}
	stream.stop()
	return nil
}

func (a *App) emitDockerLogChunk(streamID, line string) {
	if a.ctx == nil {
		return
	}
	wailsRuntime.EventsEmit(a.ctx, "docker:logs", map[string]interface{}{
		"streamId": streamID,
		"line":     line,
	})
}

func (a *App) emitDockerLogEnd(streamID string, runErr error) {
	if a.ctx == nil {
		return
	}
	errText := ""
	if runErr != nil {
		errText = runErr.Error()
	}
	wailsRuntime.EventsEmit(a.ctx, "docker:logs-end", map[string]interface{}{
		"streamId": streamID,
		"error":    errText,
	})
}

func (a *App) removeDockerLogStream(streamID string) {
	a.dockerLogMu.Lock()
	delete(a.dockerLogs, streamID)
	a.dockerLogMu.Unlock()
}

func (a *App) takeDockerLogStream(streamID string) *dockerLogStream {
	a.dockerLogMu.Lock()
	defer a.dockerLogMu.Unlock()
	s := a.dockerLogs[streamID]
	delete(a.dockerLogs, streamID)
	return s
}

// stopAllDockerLogs 应用退出/断线清理时统一关闭所有日志流。
func (a *App) stopAllDockerLogs() {
	a.dockerLogMu.Lock()
	streams := make([]*dockerLogStream, 0, len(a.dockerLogs))
	for _, s := range a.dockerLogs {
		streams = append(streams, s)
	}
	a.dockerLogs = make(map[string]*dockerLogStream)
	a.dockerLogMu.Unlock()
	for _, s := range streams {
		s.stop()
	}
}

// DockerContainerStateLabel 供前端或日志使用的中文状态（保留未知态）。
func DockerContainerStateLabel(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "running":
		return "运行中"
	case "exited":
		return "已停止"
	case "created":
		return "已创建"
	case "paused":
		return "已暂停"
	case "restarting":
		return "重启中"
	case "dead":
		return "已停止"
	default:
		return state
	}
}
