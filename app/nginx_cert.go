package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"FlashDock/acmeclient"
	"FlashDock/data"
	"FlashDock/define"
	"FlashDock/machine"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	nginxCertProbeTimeout        = 10 * time.Second
	nginxCertScanTimeout         = 20 * time.Second
	nginxCertCertbotTimeout      = 300 * time.Second
	nginxCertVerifyTimeout       = 15 * time.Second
	nginxCertReloadTimeout       = 30 * time.Second
	nginxCertOperationBudget     = 30 * time.Minute
	nginxCertCertbotOutputLimit  = 256 * 1024
	nginxCertOutcomeOutputLimit  = 8 * 1024
	nginxCertCapabilityErrorMax  = 2048
	nginxCertLastAttemptErrorMax = 1024
)

// nginxCertRuntime 管理本进程内的 Nginx 证书状态存储与单机 single-flight。
// 这里没有 worker、ticker 或后台任务；操作都只在 Wails 调用生命周期内运行。
type nginxCertRuntime struct {
	mu            sync.Mutex
	store         *data.NginxCertStateStore
	acmeStore     *data.NginxCertACMEStateStore
	inFlight      map[string]string
	runnerFactory func(machineConfig *define.Machine) (machine.RemoteRunner, func(), error)

	// 本地 ACME 的可测试 seam；生产环境默认使用 acmeclient 的实现。
	obtainCertificate func(context.Context, acmeclient.ObtainInput) (*acmeclient.ObtainResult, error)
	createDNSProvider func(providerType string, config map[string]string) (acmeclient.DNSProvider, error)
}

func (a *App) nginxCertRuntimeState() *nginxCertRuntime {
	a.nginxCertOnce.Do(func() {
		if a.nginxCert == nil {
			a.nginxCert = &nginxCertRuntime{}
		}
		if a.nginxCert.store == nil {
			a.nginxCert.store = data.NewNginxCertStateStore()
		}
		if a.nginxCert.acmeStore == nil {
			a.nginxCert.acmeStore = data.NewNginxCertACMEStateStore()
		}
		if a.nginxCert.inFlight == nil {
			a.nginxCert.inFlight = make(map[string]string)
		}
		if a.nginxCert.obtainCertificate == nil {
			a.nginxCert.obtainCertificate = acmeclient.ObtainCertificate
		}
		if a.nginxCert.createDNSProvider == nil {
			a.nginxCert.createDNSProvider = acmeclient.NewDNSProvider
		}
	})
	return a.nginxCert
}

func (r *nginxCertRuntime) beginNginxCertOperation(machineID, operation string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inFlight == nil {
		r.inFlight = make(map[string]string)
	}
	if existing, ok := r.inFlight[machineID]; ok && existing != "" {
		return define.NewNginxCertError(define.NginxCertErrOperationInFlight, "该机器已有 Nginx 证书操作正在进行，请稍候")
	}
	r.inFlight[machineID] = operation
	return nil
}

func (r *nginxCertRuntime) endNginxCertOperation(machineID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.inFlight, machineID)
}

func (r *nginxCertRuntime) currentNginxCertOperation(machineID string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.inFlight[machineID]
}

// GetNginxCertView 只读本地缓存，不建立 SSH、不创建后台任务。
func (a *App) GetNginxCertView(machineID string) (*define.NginxCertView, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器 ID 为空")
	}
	if a.configManager == nil {
		return nil, fmt.Errorf("配置管理器未初始化")
	}
	_, fingerprint, err := a.nginxCertMachineAndFingerprint(machineID)
	if err != nil {
		return nil, err
	}
	runtime := a.nginxCertRuntimeState()
	operation := runtime.currentNginxCertOperation(machineID)
	if operation == "" {
		operation = define.NginxCertOperationIdle
	}
	return a.loadNginxCertViewFromStore(machineID, fingerprint, operation)
}

// DetectNginxCerts 首次检测：远端 probe；存在 Nginx 时继续 scan。
// 已缓存 absent 时直接本地返回，绝不建立 SSH。
func (a *App) DetectNginxCerts(machineID string) (*define.NginxCertView, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器 ID 为空")
	}
	m, fingerprint, err := a.nginxCertMachineAndFingerprint(machineID)
	if err != nil {
		return nil, err
	}
	runtime := a.nginxCertRuntimeState()
	old, found, err := a.nginxCertEffectiveState(machineID, fingerprint)
	if err != nil {
		return nil, err
	}
	// 已经知道结论时，检测入口本身不触发远端操作。
	if found && (old.Capability.State == define.NginxCertCapabilityPresent || old.Capability.State == define.NginxCertCapabilityAbsent) {
		view := buildNginxCertView(machineID, old, define.NginxCertOperationIdle)
		a.enrichNginxCertViewWithACME(machineID, view)
		return view, nil
	}
	if err := runtime.beginNginxCertOperation(machineID, define.NginxCertOperationScan); err != nil {
		return nil, err
	}
	defer runtime.endNginxCertOperation(machineID)
	return a.runNginxCertProbeAndScan(machineID, m, fingerprint, old, found)
}

// RefreshNginxCerts 重新 probe + scan；absent 缓存直接本地返回。
func (a *App) RefreshNginxCerts(machineID string) (*define.NginxCertView, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器 ID 为空")
	}
	m, fingerprint, err := a.nginxCertMachineAndFingerprint(machineID)
	if err != nil {
		return nil, err
	}
	runtime := a.nginxCertRuntimeState()
	old, found, err := a.nginxCertEffectiveState(machineID, fingerprint)
	if err != nil {
		return nil, err
	}
	if found && old.Capability.State == define.NginxCertCapabilityAbsent {
		view := buildNginxCertView(machineID, old, define.NginxCertOperationIdle)
		a.enrichNginxCertViewWithACME(machineID, view)
		return view, nil
	}
	if err := runtime.beginNginxCertOperation(machineID, define.NginxCertOperationScan); err != nil {
		return nil, err
	}
	defer runtime.endNginxCertOperation(machineID)
	return a.runNginxCertProbeAndScan(machineID, m, fingerprint, old, found)
}

// RecheckNginxCertCapability 高级选项中的“重新检测 Nginx”：忽略 absent 缓存强制 probe，
// 存在时继续扫描，使区块重新出现时立即带有清单。
func (a *App) RecheckNginxCertCapability(machineID string) (*define.NginxCertCapability, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器 ID 为空")
	}
	m, fingerprint, err := a.nginxCertMachineAndFingerprint(machineID)
	if err != nil {
		return nil, err
	}
	runtime := a.nginxCertRuntimeState()
	old, found, err := a.nginxCertEffectiveState(machineID, fingerprint)
	if err != nil {
		return nil, err
	}
	if err := runtime.beginNginxCertOperation(machineID, define.NginxCertOperationScan); err != nil {
		return nil, err
	}
	defer runtime.endNginxCertOperation(machineID)
	view, err := a.runNginxCertProbeAndScan(machineID, m, fingerprint, old, found)
	if err != nil {
		return nil, err
	}
	capability := view.Capability
	return &capability, nil
}

// ForgetNginxCertState 删除机器缓存；删除机器的 App 方法也会自动调用。
func (a *App) ForgetNginxCertState(machineID string) error {
	if err := a.requireUnlocked(); err != nil {
		return err
	}
	return a.forgetNginxCertState(machineID)
}

func (a *App) forgetNginxCertState(machineID string) error {
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return nil
	}
	err := a.nginxCertRuntimeState().store.Forget(machineID)
	_ = a.forgetNginxCertACMEForMachine(machineID)
	return err
}

// invalidateNginxCertStateIfChanged 连接保存后比较指纹；变化时把 capability 复位为 unknown 并清空快照。
func (a *App) invalidateNginxCertStateIfChanged(machineID string) {
	if a == nil || a.configManager == nil || strings.TrimSpace(machineID) == "" {
		return
	}
	runtime := a.nginxCertRuntimeState()
	entry, found, err := runtime.store.Get(machineID)
	if err != nil || !found {
		return
	}
	machineConfig := a.configManager.GetMachineFromGlobal(machineID)
	if machineConfig == nil {
		return
	}
	fingerprint, err := data.NginxCertConnectionFingerprint(machineConfig)
	if err != nil || fingerprint == "" {
		return
	}
	if entry.ConnectionFingerprint == fingerprint {
		return
	}
	_ = runtime.store.Update(machineID, func(state *define.NginxCertMachineState) error {
		state.ConnectionFingerprint = fingerprint
		state.RenewBeforeDays = defaultNginxCertRenewBeforeDays(state.RenewBeforeDays)
		state.Capability = define.NginxCertCapability{
			State:     define.NginxCertCapabilityUnknown,
			MachineID: machineID,
		}
		state.Snapshot = nil
		return nil
	})
}

func defaultNginxCertRenewBeforeDays(days int) int {
	if days <= 0 {
		return define.NginxCertRenewBeforeDays
	}
	return days
}

func (a *App) nginxCertMachineAndFingerprint(machineID string) (*define.Machine, string, error) {
	if a.configManager == nil {
		return nil, "", fmt.Errorf("配置管理器未初始化")
	}
	machineConfig := a.configManager.GetMachineFromGlobal(machineID)
	if machineConfig == nil {
		return nil, "", fmt.Errorf("未找到机器配置: %s", machineID)
	}
	fingerprint, err := data.NginxCertConnectionFingerprint(machineConfig)
	if err != nil {
		return nil, "", fmt.Errorf("计算连接指纹失败: %w", err)
	}
	// 连接用副本由 machineForConnect 单独准备。
	return machineConfig, fingerprint, nil
}

func (a *App) nginxCertEffectiveState(machineID, fingerprint string) (define.NginxCertMachineState, bool, error) {
	runtime := a.nginxCertRuntimeState()
	entry, found, err := runtime.store.Get(machineID)
	if err != nil {
		return define.NginxCertMachineState{}, false, err
	}
	if !found || entry.ConnectionFingerprint != fingerprint {
		return define.NginxCertMachineState{
			ConnectionFingerprint: fingerprint,
			RenewBeforeDays:       define.NginxCertRenewBeforeDays,
			Capability: define.NginxCertCapability{
				State:     define.NginxCertCapabilityUnknown,
				MachineID: machineID,
			},
		}, false, nil
	}
	if entry.RenewBeforeDays <= 0 {
		entry.RenewBeforeDays = define.NginxCertRenewBeforeDays
	}
	if entry.Capability.State == "" {
		entry.Capability.State = define.NginxCertCapabilityUnknown
	}
	entry.Capability.MachineID = machineID
	return entry, true, nil
}

func (a *App) loadNginxCertViewFromStore(machineID, fingerprint, operation string) (*define.NginxCertView, error) {
	entry, found, err := a.nginxCertRuntimeState().store.Get(machineID)
	if err != nil {
		return nil, err
	}
	if !found || entry.ConnectionFingerprint != fingerprint {
		entry = define.NginxCertMachineState{
			ConnectionFingerprint: fingerprint,
			RenewBeforeDays:       define.NginxCertRenewBeforeDays,
			Capability: define.NginxCertCapability{
				State:     define.NginxCertCapabilityUnknown,
				MachineID: machineID,
			},
		}
	}
	view := buildNginxCertView(machineID, entry, operation)
	a.enrichNginxCertViewWithACME(machineID, view)
	return view, nil
}

func buildNginxCertView(machineID string, entry define.NginxCertMachineState, operation string) *define.NginxCertView {
	capability := entry.Capability
	capability.MachineID = machineID
	if capability.State == "" {
		capability.State = define.NginxCertCapabilityUnknown
	}
	if operation == "" {
		operation = define.NginxCertOperationIdle
	}
	view := &define.NginxCertView{
		MachineID:       machineID,
		Capability:      capability,
		RenewBeforeDays: defaultNginxCertRenewBeforeDays(entry.RenewBeforeDays),
		Certificates:    []define.NginxCertItem{},
		Operation:       operation,
		MaxRenewTargets: define.NginxCertMaxRenewTargets,
	}
	if entry.Snapshot != nil {
		view.ServerTime = entry.Snapshot.ServerTime
		view.ScannedAt = entry.Snapshot.ScannedAt
		view.SnapshotTime = entry.Snapshot.SnapshotTime
		view.Truncated = entry.Snapshot.Truncated
		if entry.Snapshot.Certificates != nil {
			view.Certificates = append(view.Certificates, entry.Snapshot.Certificates...)
		}
	}
	return view
}

func (a *App) saveNginxCertStateFull(machineID, fingerprint string, capability define.NginxCertCapability, snapshot *define.NginxCertSnapshot) error {
	capability.MachineID = machineID
	if capability.State == "" {
		capability.State = define.NginxCertCapabilityUnknown
	}
	return a.nginxCertRuntimeState().store.Update(machineID, func(state *define.NginxCertMachineState) error {
		state.ConnectionFingerprint = fingerprint
		state.RenewBeforeDays = defaultNginxCertRenewBeforeDays(state.RenewBeforeDays)
		state.Capability = capability
		state.Snapshot = snapshot
		return nil
	})
}

func (a *App) saveNginxCertAbsent(machineID, fingerprint string, capability define.NginxCertCapability) error {
	capability.State = define.NginxCertCapabilityAbsent
	capability.MachineID = machineID
	capability.Version = ""
	capability.Binary = ""
	capability.Running = false
	capability.HasCertbot = false
	capability.CertbotVersion = ""
	capability.Error = ""
	return a.saveNginxCertStateFull(machineID, fingerprint, capability, nil)
}

// recordNginxCertFailure 保存失败后的 capability（保留旧快照与可用性结论）。
func (a *App) recordNginxCertFailure(machineID, fingerprint string, old define.NginxCertMachineState, oldFound bool, capability *define.NginxCertCapability, err error) {
	if err == nil {
		return
	}
	runtime := a.nginxCertRuntimeState()
	var capValue define.NginxCertCapability
	if capability != nil {
		capValue = *capability
	} else if oldFound {
		capValue = old.Capability
	}
	if capValue.State == "" {
		capValue.State = define.NginxCertCapabilityUnknown
	}
	capValue.MachineID = machineID
	capValue.Error = truncateNginxCertText(err.Error(), nginxCertCapabilityErrorMax)
	_ = runtime.store.Update(machineID, func(state *define.NginxCertMachineState) error {
		if state.ConnectionFingerprint != fingerprint {
			state.Snapshot = nil
		}
		state.ConnectionFingerprint = fingerprint
		state.RenewBeforeDays = defaultNginxCertRenewBeforeDays(state.RenewBeforeDays)
		state.Capability = capValue
		return nil
	})
}

func (a *App) runNginxCertProbeAndScan(machineID string, machineConfig *define.Machine, fingerprint string, old define.NginxCertMachineState, oldFound bool) (*define.NginxCertView, error) {
	prepared, err := a.machineForConnect(machineConfig)
	if err != nil {
		a.recordNginxCertFailure(machineID, fingerprint, old, oldFound, nil, err)
		return nil, err
	}
	ctx := a.nginxCertBaseContext()
	probeCtx, cancelProbe := context.WithTimeout(ctx, nginxCertProbeTimeout)
	runner, closeRunner, err := a.createNginxCertRunnerWithContext(probeCtx, prepared)
	if err != nil {
		cancelProbe()
		a.recordNginxCertFailure(machineID, fingerprint, old, oldFound, nil, err)
		return nil, err
	}
	defer closeRunner()
	probeInfo, err := machine.ProbeNginxCerts(probeCtx, runner)
	cancelProbe()
	if err != nil {
		a.recordNginxCertFailure(machineID, fingerprint, old, oldFound, nil, err)
		return nil, err
	}
	if probeInfo.Capability.State == define.NginxCertCapabilityAbsent {
		if saveErr := a.saveNginxCertAbsent(machineID, fingerprint, probeInfo.Capability); saveErr != nil {
			return nil, saveErr
		}
		return a.loadNginxCertViewFromStore(machineID, fingerprint, define.NginxCertOperationIdle)
	}

	previous := []define.NginxCertItem{}
	if oldFound && old.Snapshot != nil {
		previous = old.Snapshot.Certificates
	}
	thresholdDays := define.NginxCertRenewBeforeDays
	if oldFound {
		thresholdDays = defaultNginxCertRenewBeforeDays(old.RenewBeforeDays)
	}
	scan, err := a.scanNginxCertsWithTimeout(ctx, runner, probeInfo, previous, thresholdDays)
	if err != nil {
		capValue := probeInfo.Capability
		capValue.Error = truncateNginxCertText(err.Error(), nginxCertCapabilityErrorMax)
		a.recordNginxCertFailure(machineID, fingerprint, old, oldFound, &capValue, err)
		return nil, err
	}
	a.enrichNginxCertScanWithACME(machineID, probeInfo, scan)
	capability := probeInfo.Capability
	capability.MachineID = machineID
	capability.ServerTime = scan.ServerTime
	capability.Error = ""
	snapshot := snapshotFromNginxCertScan(scan)
	if err := a.saveNginxCertStateFull(machineID, fingerprint, capability, snapshot); err != nil {
		return nil, err
	}
	return a.loadNginxCertViewFromStore(machineID, fingerprint, define.NginxCertOperationIdle)
}

func snapshotFromNginxCertScan(scan *machine.NginxCertScanResult) *define.NginxCertSnapshot {
	certs := []define.NginxCertItem{}
	if scan != nil && scan.Certificates != nil {
		certs = append(certs, scan.Certificates...)
	}
	serverTime := int64(0)
	truncated := false
	if scan != nil {
		serverTime = scan.ServerTime
		truncated = scan.Truncated
	}
	return &define.NginxCertSnapshot{
		ServerTime:   serverTime,
		ScannedAt:    serverTime,
		SnapshotTime: time.Now().Unix(),
		Certificates: certs,
		Truncated:    truncated,
	}
}

func (a *App) nginxCertBaseContext() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) probeNginxCertsWithTimeout(parent context.Context, runner machine.RemoteRunner) (*machine.NginxCertProbeInfo, error) {
	ctx, cancel := context.WithTimeout(parent, nginxCertProbeTimeout)
	defer cancel()
	return machine.ProbeNginxCerts(ctx, runner)
}

func (a *App) scanNginxCertsWithTimeout(parent context.Context, runner machine.RemoteRunner, probeInfo *machine.NginxCertProbeInfo, previous []define.NginxCertItem, thresholdDays int) (*machine.NginxCertScanResult, error) {
	ctx, cancel := context.WithTimeout(parent, nginxCertScanTimeout)
	defer cancel()
	return machine.ScanNginxCerts(ctx, runner, probeInfo, previous, thresholdDays)
}

type nginxCertRunnerResult struct {
	runner machine.RemoteRunner
	close  func()
	err    error
}

// createNginxCertRunnerWithContext 将 SSH 建连（临时连接）也纳入总超时。
// 建连无法中断时，超时后由后台清理协程在连接返回后立即关闭，避免遗留连接。
func (a *App) createNginxCertRunnerWithContext(ctx context.Context, prepared *define.Machine) (machine.RemoteRunner, func(), error) {
	resultCh := make(chan nginxCertRunnerResult, 1)
	go func() {
		runner, closeFn, err := a.createNginxCertRunner(prepared)
		resultCh <- nginxCertRunnerResult{runner: runner, close: closeFn, err: err}
	}()
	select {
	case result := <-resultCh:
		if result.err != nil {
			if result.close != nil {
				result.close()
			}
			return nil, nil, result.err
		}
		return result.runner, result.close, nil
	case <-ctx.Done():
		go func() {
			result := <-resultCh
			if result.close != nil {
				result.close()
			}
		}()
		return nil, nil, define.NewNginxCertError(define.NginxCertErrSSHConnect, "SSH 连接超时（10 秒）")
	}
}

func (a *App) createNginxCertRunner(prepared *define.Machine) (machine.RemoteRunner, func(), error) {
	runtime := a.nginxCertRuntimeState()
	runtime.mu.Lock()
	factory := runtime.runnerFactory
	runtime.mu.Unlock()
	if factory != nil {
		return factory(prepared)
	}
	return a.defaultNginxCertRunner(prepared)
}

func (a *App) defaultNginxCertRunner(machineConfig *define.Machine) (machine.RemoteRunner, func(), error) {
	if machineConfig == nil {
		return nil, nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器配置为空")
	}
	// 1) 已有辅助连接且可用：复用（不主动补建、不注册新常驻连接）。
	if a.shellAuxPool != nil {
		if aux, err := a.shellAuxPool.Get(machineConfig.Name); err == nil && aux != nil {
			if client := aux.SSHClientRef(); client != nil && client.IsConnected() {
				return machine.NewSSHRemoteRunner(client), func() {}, nil
			}
		}
	}
	// 2) 已有同机 PTY Shell：直接复用其 SSH 传输的临时 session，不创建辅助通道。
	if a.shellPool != nil {
		if client := a.shellPool.SharedClientForConfig(machineConfig.Name); client != nil && client.IsConnected() {
			return machine.NewSSHRemoteRunner(client), func() {}, nil
		}
	}
	// 3) 否则建立一次性 SSH，操作完成立即关闭。
	client := machine.NewSSHClient(machineConfig, a.configManager.GetWorkPathVars())
	if err := client.Connect(machineConfig, false); err != nil {
		return nil, nil, define.NewNginxCertError(define.NginxCertErrSSHConnect, "SSH连接失败: "+err.Error())
	}
	return machine.NewSSHRemoteRunner(client), func() { _ = client.Close() }, nil
}

// ---------------- 续期 ----------------

// RenewNginxCerts 由用户确认后发起：fresh probe/scan → 逐证书 certbot → 条件 reload → rescan。
func (a *App) RenewNginxCerts(machineID string, req define.NginxCertRenewRequest) (*define.NginxCertRenewResult, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器 ID 为空")
	}
	if req.MachineID != "" && strings.TrimSpace(req.MachineID) != machineID {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "请求的机器 ID 与参数不一致")
	}
	machineConfig, fingerprint, err := a.nginxCertMachineAndFingerprint(machineID)
	if err != nil {
		return nil, err
	}
	runtime := a.nginxCertRuntimeState()
	old, found, err := a.nginxCertEffectiveState(machineID, fingerprint)
	if err != nil {
		return nil, err
	}
	// absent 快速路径：本地返回，不建 SSH、不创建协程。
	if found && old.Capability.State == define.NginxCertCapabilityAbsent {
		return nil, define.NewNginxCertError(define.NginxCertErrAbsent, "未检测到 Nginx，功能已隐藏")
	}
	if err := runtime.beginNginxCertOperation(machineID, define.NginxCertOperationRenew); err != nil {
		return nil, err
	}
	defer runtime.endNginxCertOperation(machineID)

	result := &define.NginxCertRenewResult{
		MachineID: machineID,
		Succeeded: []define.NginxCertRenewOutcome{},
		Skipped:   []define.NginxCertRenewOutcome{},
		Failed:    []define.NginxCertRenewOutcome{},
	}

	prepared, err := a.machineForConnect(machineConfig)
	if err != nil {
		a.recordNginxCertFailure(machineID, fingerprint, old, found, nil, err)
		return nil, err
	}
	baseCtx := a.nginxCertBaseContext()
	opCtx, cancelOp := context.WithTimeout(baseCtx, nginxCertOperationBudget)
	defer cancelOp()

	probeCtx, cancelProbe := context.WithTimeout(opCtx, nginxCertProbeTimeout)
	runner, closeRunner, err := a.createNginxCertRunnerWithContext(probeCtx, prepared)
	if err != nil {
		cancelProbe()
		a.recordNginxCertFailure(machineID, fingerprint, old, found, nil, err)
		return nil, err
	}
	defer closeRunner()
	probeInfo, err := machine.ProbeNginxCerts(probeCtx, runner)
	cancelProbe()
	if err != nil {
		a.recordNginxCertFailure(machineID, fingerprint, old, found, nil, err)
		return nil, err
	}
	if probeInfo.Capability.State == define.NginxCertCapabilityAbsent {
		_ = a.saveNginxCertAbsent(machineID, fingerprint, probeInfo.Capability)
		return nil, define.NewNginxCertError(define.NginxCertErrAbsent, "未检测到 Nginx，功能已隐藏")
	}

	previous := []define.NginxCertItem{}
	if found && old.Snapshot != nil {
		previous = old.Snapshot.Certificates
	}
	thresholdDays := define.NginxCertRenewBeforeDays
	if found {
		thresholdDays = defaultNginxCertRenewBeforeDays(old.RenewBeforeDays)
	}
	scan, err := a.scanNginxCertsWithTimeout(opCtx, runner, probeInfo, previous, thresholdDays)
	if err != nil {
		capValue := probeInfo.Capability
		capValue.Error = truncateNginxCertText(err.Error(), nginxCertCapabilityErrorMax)
		a.recordNginxCertFailure(machineID, fingerprint, old, found, &capValue, err)
		return nil, err
	}
	a.enrichNginxCertScanWithACME(machineID, probeInfo, scan)

	freshCapability := probeInfo.Capability
	freshCapability.MachineID = machineID
	freshCapability.ServerTime = scan.ServerTime
	freshCapability.Error = ""

	selection, selectionErr := selectNginxCertRenewTargets(scan.Certificates, req)
	result.Skipped = append(result.Skipped, selection.Skipped...)
	if selectionErr != nil {
		_ = a.saveNginxCertStateFull(machineID, fingerprint, freshCapability, snapshotFromNginxCertScan(scan))
		return nil, selectionErr
	}
	if len(selection.Targets) == 0 {
		if err := a.saveNginxCertStateFull(machineID, fingerprint, freshCapability, snapshotFromNginxCertScan(scan)); err != nil {
			return nil, err
		}
		result.Refreshed = true
		return result, nil
	}

	indexByID := make(map[string]int, len(scan.Certificates))
	for i := range scan.Certificates {
		indexByID[scan.Certificates[i].ID] = i
	}
	serverBase := scan.ServerTime
	localBase := time.Now()
	attemptAt := func() int64 {
		return serverBase + int64(time.Since(localBase)/time.Second)
	}
	a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseStarting,
		fmt.Sprintf("开始续期 %d 张证书", len(selection.Targets)))

	anyUpdated := false
	for targetPos, target := range selection.Targets {
		if opCtx.Err() != nil {
			// 总预算耗尽：剩余目标未执行，不写失败冷却，标记 skipped/operation_timeout。
			for _, rest := range selection.Targets[targetPos:] {
				result.Skipped = append(result.Skipped, nginxCertSkippedOutcome(rest, define.NginxCertErrOperationTimeout, "操作总预算已耗尽，未执行续期；请稍后重试"))
			}
			break
		}
		idx, ok := indexByID[target.ID]
		if !ok {
			result.Skipped = append(result.Skipped, nginxCertSkippedOutcome(target, define.NginxCertErrCertNotFound, "证书不存在，请刷新清单"))
			continue
		}
		item := &scan.Certificates[idx]
		a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseRenewing, nginxCertDomainsLabel(item))

		var outcome define.NginxCertRenewOutcome
		if item.Backend == define.NginxCertBackendACME {
			outcome = a.renewSingleNginxCertACME(opCtx, runner, probeInfo, machineID, *item)
		} else {
			outcome = a.renewSingleNginxCert(opCtx, runner, probeInfo, *item)
		}
		applyNginxCertAttempt(item, attemptAt(), outcome)
		appendNginxCertOutcome(result, outcome)
		switch outcome.Result {
		case define.NginxCertOutcomeUpdated:
			anyUpdated = true
			a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseUpdated, outcome.Message)
		case define.NginxCertOutcomeUnchanged:
			a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseUnchanged, outcome.Message)
		default:
			if outcome.Result == define.NginxCertOutcomeFailed {
				a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseFailed, outcome.Message)
			}
		}
	}

	if anyUpdated {
		if opCtx.Err() != nil {
			result.ReloadError = define.FormatNginxCertError(define.NginxCertErrOperationTimeout, "操作总预算已耗尽，未执行 reload")
		} else {
			a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseReloading, "证书已更新，执行 nginx -t 与 reload")
			reloadCtx, cancelReload := context.WithTimeout(opCtx, nginxCertReloadTimeout)
			reloadResult := machine.ReloadNginxAfterCertRenew(reloadCtx, runner, probeInfo)
			cancelReload()
			if reloadResult.Reloaded {
				result.Reloaded = true
			} else {
				result.ReloadError = formatNginxCertReloadFailure(reloadResult)
			}
		}
	}

	// 最终重新 probe + scan，把新到期日/指纹写回缓存。
	refreshCapability := freshCapability
	if opCtx.Err() != nil {
		msg := define.FormatNginxCertError(define.NginxCertErrOperationTimeout, "操作总预算已耗尽，未重新扫描证书")
		result.RefreshError = msg
		refreshCapability.Error = truncateNginxCertText(msg, nginxCertCapabilityErrorMax)
		_ = a.saveNginxCertStateFull(machineID, fingerprint, refreshCapability, snapshotFromNginxCertScan(scan))
	} else {
		finalProbe, finalProbeErr := a.probeNginxCertsWithTimeout(opCtx, runner)
		if finalProbeErr != nil {
			result.RefreshError = finalProbeErr.Error()
			refreshCapability.Error = truncateNginxCertText(finalProbeErr.Error(), nginxCertCapabilityErrorMax)
			_ = a.saveNginxCertStateFull(machineID, fingerprint, refreshCapability, snapshotFromNginxCertScan(scan))
		} else if finalProbe.Capability.State == define.NginxCertCapabilityAbsent {
			_ = a.saveNginxCertAbsent(machineID, fingerprint, finalProbe.Capability)
			result.Refreshed = true
		} else {
			finalScan, finalScanErr := a.scanNginxCertsWithTimeout(opCtx, runner, finalProbe, scan.Certificates, thresholdDays)
			if finalScanErr != nil {
				result.RefreshError = finalScanErr.Error()
				capValue := finalProbe.Capability
				capValue.Error = truncateNginxCertText(finalScanErr.Error(), nginxCertCapabilityErrorMax)
				_ = a.saveNginxCertStateFull(machineID, fingerprint, capValue, snapshotFromNginxCertScan(scan))
			} else {
				a.enrichNginxCertScanWithACME(machineID, finalProbe, finalScan)
				finalCapability := finalProbe.Capability
				finalCapability.MachineID = machineID
				finalCapability.ServerTime = finalScan.ServerTime
				finalCapability.Error = ""
				if err := a.saveNginxCertStateFull(machineID, fingerprint, finalCapability, snapshotFromNginxCertScan(finalScan)); err != nil {
					result.RefreshError = err.Error()
				} else {
					result.Refreshed = true
				}
			}
		}
	}

	summary := fmt.Sprintf("续期完成：成功 %d，跳过 %d，失败 %d", len(result.Succeeded), len(result.Skipped), len(result.Failed))
	if result.Reloaded {
		summary += "，Nginx 已 reload"
	}
	a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseDone, summary)
	return result, nil
}

func (a *App) renewSingleNginxCert(ctx context.Context, runner machine.RemoteRunner, probeInfo *machine.NginxCertProbeInfo, item define.NginxCertItem) define.NginxCertRenewOutcome {
	lineage := strings.TrimSpace(item.Lineage)
	base := machine.NginxCertOutcomeFromRun(item, lineage, define.NginxCertOutcomeFailed, "", "", 0, "")

	if probeInfo == nil {
		base.Code = define.NginxCertErrProbe
		base.Message = "缺少探测结果，无法续期"
		return base
	}
	if probeInfo.Capability.Privilege == "user" {
		base.Code = define.NginxCertErrNotPrivileged
		base.Message = "续期需要 root 或免密 sudo 权限"
		return base
	}
	if !item.Renewable {
		base.Result = define.NginxCertOutcomeSkipped
		base.Code = define.NginxCertErrLineageNotFound
		base.Message = item.Reason
		if base.Message == "" {
			base.Message = "该证书不可续期"
		}
		return base
	}
	if !machine.IsValidNginxCertLineageName(lineage) {
		base.Code = define.NginxCertErrLineageNotFound
		base.Message = "certbot lineage 名称无效"
		return base
	}
	if !machine.IsValidNginxCertBinaryPath(probeInfo.CertbotPath) {
		base.Code = define.NginxCertErrCertbotMissing
		base.Message = "主机上未找到可用的 certbot"
		return base
	}
	script, err := machine.BuildCertbotRenewScript(probeInfo.CertbotPath, lineage, probeInfo.Capability.Privilege)
	if err != nil {
		base.Code = define.NginxCertErrInvalidRequest
		base.Message = err.Error()
		return base
	}

	attemptCtx, cancel := context.WithTimeout(ctx, nginxCertCertbotTimeout)
	out, exitCode, _, runErr := runner.Run(attemptCtx, script, nginxCertCertbotOutputLimit)
	timedOut := runErr != nil && (errors.Is(runErr, context.DeadlineExceeded) || errors.Is(attemptCtx.Err(), context.DeadlineExceeded))
	canceled := runErr != nil && (errors.Is(runErr, context.Canceled) || errors.Is(attemptCtx.Err(), context.Canceled))
	cancel()
	outputText := string(out)
	outputTail := truncateNginxCertTextTail(outputText, nginxCertOutcomeOutputLimit)

	if runErr != nil {
		base.ExitCode = exitCode
		base.Output = outputTail
		switch {
		case timedOut:
			code, hint := machine.ClassifyCertbotFailure(exitCode, outputText, true)
			base.Code = code
			base.Message = hint
		case canceled:
			base.Code = define.NginxCertErrCancelled
			base.Message = "续期已取消或应用正在退出；证书可能未变或仅部分更新"
		default:
			base.Code = define.NginxCertErrSSHConnect
			base.Message = "SSH 会话中断: " + runErr.Error()
		}
		return base
	}

	if exitCode != 0 {
		code, hint := machine.ClassifyCertbotFailure(exitCode, outputText, false)
		base.Code = code
		base.Message = hint
		base.ExitCode = exitCode
		base.Output = outputTail
		return base
	}

	verifyCtx, cancelVerify := context.WithTimeout(ctx, nginxCertVerifyTimeout)
	postFingerprint, verifyErr := machine.ReadNginxCertLeafFingerprint(verifyCtx, runner, item.CertPath, probeInfo.Capability.Privilege)
	cancelVerify()
	if verifyErr != nil {
		base.Code = define.NginxCertErrVerifyFailed
		base.Message = "certbot 执行成功，但无法校验续期后证书: " + verifyErr.Error()
		base.Output = outputTail
		return base
	}
	if postFingerprint == item.Fingerprint {
		base.Result = define.NginxCertOutcomeUnchanged
		base.Message = "certbot 执行成功，但证书指纹未变化，未执行 reload；请查看 certbot 输出"
		base.Output = outputTail
		return base
	}
	base.Result = define.NginxCertOutcomeUpdated
	base.Message = "证书已更新"
	return base
}

func applyNginxCertAttempt(item *define.NginxCertItem, at int64, outcome define.NginxCertRenewOutcome) {
	if item == nil || outcome.Result == define.NginxCertOutcomeSkipped {
		return
	}
	item.LastAttemptAt = at
	if outcome.Result == define.NginxCertOutcomeFailed {
		text := strings.TrimSpace(outcome.Code + ": " + outcome.Message)
		if text == "" {
			text = "certbot_failed"
		}
		item.LastAttemptError = truncateNginxCertText(text, nginxCertLastAttemptErrorMax)
		item.CoolingDown = true
		return
	}
	item.LastAttemptError = ""
	item.CoolingDown = false
}

func appendNginxCertOutcome(result *define.NginxCertRenewResult, outcome define.NginxCertRenewOutcome) {
	switch outcome.Result {
	case define.NginxCertOutcomeSkipped:
		result.Skipped = append(result.Skipped, outcome)
	case define.NginxCertOutcomeFailed:
		result.Failed = append(result.Failed, outcome)
	default:
		result.Succeeded = append(result.Succeeded, outcome)
	}
}

func nginxCertSkippedOutcome(item define.NginxCertItem, code, message string) define.NginxCertRenewOutcome {
	return machine.NginxCertOutcomeFromRun(item, item.Lineage, define.NginxCertOutcomeSkipped, code, message, 0, "")
}

// selectNginxCertRenewTargets 实现批量/行内续期筛选与数量上限。
func selectNginxCertRenewTargets(items []define.NginxCertItem, req define.NginxCertRenewRequest) (struct {
	Targets []define.NginxCertItem
	Skipped []define.NginxCertRenewOutcome
}, error) {
	selection := struct {
		Targets []define.NginxCertItem
		Skipped []define.NginxCertRenewOutcome
	}{
		Targets: []define.NginxCertItem{},
		Skipped: []define.NginxCertRenewOutcome{},
	}
	byID := make(map[string]define.NginxCertItem, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	maxTargets := define.NginxCertMaxRenewTargets

	if len(req.CertIDs) == 0 {
		if req.Force {
			return selection, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "批量续期不支持强制续期；强制续期只能指定单张证书")
		}
		candidates := make([]define.NginxCertItem, 0)
		for _, item := range items {
			if !item.Renewable || item.CoolingDown {
				continue
			}
			if item.State != define.NginxCertStateExpiring && item.State != define.NginxCertStateExpired {
				continue
			}
			candidates = append(candidates, item)
		}
		if len(candidates) == 0 {
			return selection, define.NewNginxCertError(define.NginxCertErrNoDueCertificates, "没有到期的可续期证书")
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			if candidates[i].NotAfter != candidates[j].NotAfter {
				return candidates[i].NotAfter < candidates[j].NotAfter
			}
			return candidates[i].CertPath < candidates[j].CertPath
		})
		if len(candidates) > maxTargets {
			for _, item := range candidates[maxTargets:] {
				selection.Skipped = append(selection.Skipped, nginxCertSkippedOutcome(
					item,
					define.NginxCertErrMaxTargetsExceeded,
					fmt.Sprintf("单次最多续期 %d 张，本次处理前 %d 张，请再次操作剩余证书", maxTargets, maxTargets),
				))
			}
			candidates = candidates[:maxTargets]
		}
		selection.Targets = append(selection.Targets, candidates...)
		return selection, nil
	}

	seen := make(map[string]struct{})
	for _, rawID := range req.CertIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		item, ok := byID[id]
		if !ok {
			selection.Skipped = append(selection.Skipped, define.NginxCertRenewOutcome{
				CertificateID: id,
				Result:        define.NginxCertOutcomeSkipped,
				Code:          define.NginxCertErrCertNotFound,
				Message:       "证书不存在，请刷新清单",
			})
			continue
		}
		if !item.Renewable {
			msg := item.Reason
			if msg == "" {
				msg = "该证书不可续期"
			}
			selection.Skipped = append(selection.Skipped, nginxCertSkippedOutcome(item, define.NginxCertErrLineageNotFound, msg))
			continue
		}
		due := item.State == define.NginxCertStateExpiring || item.State == define.NginxCertStateExpired
		if !due && !req.Force {
			selection.Skipped = append(selection.Skipped, nginxCertSkippedOutcome(item, define.NginxCertErrForceRequired, "证书尚未到建议续期时间；强制续期需要确认"))
			continue
		}
		if len(selection.Targets) >= maxTargets {
			selection.Skipped = append(selection.Skipped, nginxCertSkippedOutcome(item, define.NginxCertErrMaxTargetsExceeded, fmt.Sprintf("单次最多续期 %d 张，请分批操作", maxTargets)))
			continue
		}
		selection.Targets = append(selection.Targets, item)
	}
	return selection, nil
}

func nginxCertDomainsLabel(item *define.NginxCertItem) string {
	if item == nil {
		return ""
	}
	if len(item.Domains) > 0 {
		return item.Domains[0]
	}
	if len(item.ServerNames) > 0 {
		return item.ServerNames[0]
	}
	return item.CertPath
}

func formatNginxCertReloadFailure(result machine.NginxCertReloadResult) string {
	message := result.Message
	if result.ErrorCode != "" {
		message = define.FormatNginxCertError(result.ErrorCode, result.Message)
	}
	if result.Output != "" {
		message += "\n" + result.Output
	}
	return truncateNginxCertText(message, 16*1024)
}

func (a *App) emitNginxCertProgress(machineID, certID, phase, message string) {
	if a.ctx == nil {
		return
	}
	wailsRuntime.EventsEmit(a.ctx, "nginx-cert:progress", define.NginxCertProgress{
		MachineID: machineID,
		CertID:    certID,
		Phase:     phase,
		Message:   message,
		At:        time.Now().Unix(),
	})
}

func truncateNginxCertText(text string, limit int) string {
	if limit <= 0 || len(text) <= limit {
		return text
	}
	if limit <= 1 {
		return ""
	}
	return strings.ToValidUTF8(text[:limit-1], "") + "…"
}

func truncateNginxCertTextTail(text string, limit int) string {
	text = strings.TrimSpace(text)
	if limit <= 0 || len(text) <= limit {
		return text
	}
	if limit <= 1 {
		return ""
	}
	return "…" + strings.ToValidUTF8(text[len(text)-(limit-1):], "")
}
