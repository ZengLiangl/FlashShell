package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"FlashDock/define"
	"FlashDock/machine"
)

const (
	nginxCertIssueTimeout     = 300 * time.Second
	nginxCertIssueFileTimeout = 20 * time.Second
	nginxCertIssueOutputLimit = 512 * 1024
)

// IssueNginxCert 用主机 certbot 重新签发当前证书覆盖的 DNS 域名，并接管 Nginx
// 当前引用的证书/私钥路径。
//
// 这是对原 v1 “只续期 certbot lineage” 的扩展，行为参考 Nginx UI 的证书管理器：
// Nginx UI 会为它自己签发的 ACME 证书自动续期，但手动导入的第三方证书不会被接管；
// 需要先重新签发。FlashShell 复用主机 certbot 完成签发，不内置 ACME 客户端：
//  1. certbot certonly --nginx 申请新证书，写入 /etc/letsencrypt/live/<flashshell-hash>；
//  2. 备份 Nginx 当前使用的证书和私钥，在原路径建立指向 certbot live 文件的符号链接；
//  3. nginx -t 通过后 reload；测试失败时恢复原证书文件；
//  4. 重新扫描，使该证书进入后续的手动续期流程。
//
// 该操作会改变证书颁发机构（通常切换到 Let's Encrypt），首次使用会通过主机 certbot
// 注册 ACME 账号（不提供邮箱）；这些事实会在前端确认框中明确提示。
func (a *App) IssueNginxCert(machineID string, req define.NginxCertIssueRequest) (*define.NginxCertIssueResult, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	machineID = strings.TrimSpace(machineID)
	certID := strings.TrimSpace(req.CertID)
	if machineID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器 ID 为空")
	}
	if certID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "证书 ID 为空")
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
	if found && old.Capability.State == define.NginxCertCapabilityAbsent {
		return nil, define.NewNginxCertError(define.NginxCertErrAbsent, "未检测到 Nginx，功能已隐藏")
	}
	if err := runtime.beginNginxCertOperation(machineID, define.NginxCertOperationIssue); err != nil {
		return nil, err
	}
	defer runtime.endNginxCertOperation(machineID)

	result := &define.NginxCertIssueResult{
		MachineID:     machineID,
		CertificateID: certID,
		Backend:       define.NginxCertBackendCertbot,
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

	saveFreshFailureState := func() {
		_ = a.saveNginxCertStateFull(machineID, fingerprint, freshCapability, snapshotFromNginxCertScan(scan))
	}
	idx := -1
	for i := range scan.Certificates {
		if scan.Certificates[i].ID == certID {
			idx = i
			break
		}
	}
	if idx < 0 {
		saveFreshFailureState()
		return nil, define.NewNginxCertError(define.NginxCertErrCertNotFound, "证书不存在，请刷新清单")
	}
	item := scan.Certificates[idx]
	if item.Renewable {
		saveFreshFailureState()
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "该证书已由 certbot 管理，请直接续期")
	}
	if !item.CanIssue {
		saveFreshFailureState()
		msg := strings.TrimSpace(item.IssueReason)
		if msg == "" {
			msg = strings.TrimSpace(item.Reason)
		}
		if msg == "" {
			msg = "当前证书无法自动签发并接管"
		}
		return nil, define.NewNginxCertError(define.NginxCertErrIssueUnsupported, msg)
	}
	domains, reason := machine.NginxCertIssueDomains(item)
	if reason != "" {
		return nil, define.NewNginxCertError(define.NginxCertErrIssueUnsupported, reason)
	}
	if !probeInfo.Capability.HasCertbot || !machine.IsValidNginxCertBinaryPath(probeInfo.CertbotPath) {
		return nil, define.NewNginxCertError(define.NginxCertErrCertbotMissing, "未找到可用的 certbot")
	}
	if probeInfo.Capability.Privilege != "root" && probeInfo.Capability.Privilege != "sudo" {
		return nil, define.NewNginxCertError(define.NginxCertErrNotPrivileged, "签发并接管证书需要 root 或免密 sudo")
	}
	if !probeInfo.Capability.Running {
		return nil, define.NewNginxCertError(define.NginxCertErrNginxNotRunning, "Nginx 未运行，无法使用 nginx 插件完成 HTTP-01 验证")
	}

	lineage := machine.NginxCertIssueLineageName(item.CertPath)
	newCertPath, newKeyPath, err := machine.NginxCertIssueLivePaths(lineage)
	if err != nil {
		return nil, err
	}
	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	backupCertPath := item.CertPath + ".flashshell-backup-" + stamp
	backupKeyPath := item.KeyPath + ".flashshell-backup-" + stamp
	result.Lineage = lineage
	result.CertPath = item.CertPath
	result.KeyPath = item.KeyPath
	result.BackupCertPath = backupCertPath
	result.BackupKeyPath = backupKeyPath

	issueScript, err := machine.BuildCertbotIssueScript(probeInfo.CertbotPath, lineage, domains, probeInfo.Capability.Privilege)
	if err != nil {
		return nil, err
	}
	a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseStarting,
		fmt.Sprintf("正在用 certbot 为 %s 签发新证书…", strings.Join(domains, ", ")))
	issueCtx, cancelIssue := context.WithTimeout(opCtx, nginxCertIssueTimeout)
	out, exitCode, _, runErr := runner.Run(issueCtx, issueScript, nginxCertIssueOutputLimit)
	timedOut := runErr != nil && (errors.Is(runErr, context.DeadlineExceeded) || errors.Is(issueCtx.Err(), context.DeadlineExceeded))
	canceled := runErr != nil && (errors.Is(runErr, context.Canceled) || errors.Is(issueCtx.Err(), context.Canceled))
	cancelIssue()
	outputText := string(out)
	outputTail := truncateNginxCertTextTail(outputText, nginxCertOutcomeOutputLimit)
	result.Output = outputTail
	if runErr != nil {
		code, hint := "", ""
		switch {
		case timedOut:
			code, hint = machine.ClassifyCertbotFailure(exitCode, outputText, true)
		case canceled:
			code, hint = define.NginxCertErrCancelled, "签发已取消或应用正在退出"
		default:
			code, hint = define.NginxCertErrSSHConnect, "SSH 会话中断: "+runErr.Error()
		}
		a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseFailed, hint)
		return nil, nginxCertIssueError(code, hint, outputTail)
	}
	if exitCode != 0 {
		code, hint := machine.ClassifyCertbotFailure(exitCode, outputText, false)
		a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseFailed, hint)
		return nil, nginxCertIssueError(code, hint, outputTail)
	}

	takeoverScript, err := machine.BuildNginxCertTakeoverScript(
		item.CertPath, item.KeyPath, backupCertPath, backupKeyPath, newCertPath, newKeyPath, probeInfo.Capability.Privilege)
	if err != nil {
		return nil, err
	}
	a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseReloading,
		"证书已签发，正在替换 Nginx 引用的证书文件…")
	takeoverCtx, cancelTakeover := context.WithTimeout(opCtx, nginxCertIssueFileTimeout)
	takeoverOut, takeoverExit, _, takeoverErr := runner.Run(takeoverCtx, takeoverScript, 64*1024)
	cancelTakeover()
	if takeoverErr != nil {
		return nil, nginxCertIssueError(define.NginxCertErrIssueFailed, "替换证书文件失败: "+takeoverErr.Error(), strings.TrimSpace(string(takeoverOut)))
	}
	if takeoverExit != 0 {
		return nil, nginxCertIssueError(define.NginxCertErrIssueFailed, "替换证书文件失败", strings.TrimSpace(string(takeoverOut)))
	}

	a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseReloading, "正在验证 Nginx 配置并 reload…")
	reloadCtx, cancelReload := context.WithTimeout(opCtx, nginxCertReloadTimeout)
	reloadResult := machine.ReloadNginxAfterCertRenew(reloadCtx, runner, probeInfo)
	cancelReload()
	if reloadResult.Reloaded {
		result.Reloaded = true
	} else if reloadResult.ErrorCode == define.NginxCertErrTestFailed || (reloadResult.ErrorCode != "" && reloadResult.ErrorCode != define.NginxCertErrReloadFailed) {
		rollbackErr := a.rollbackNginxCertTakeover(runner, probeInfo.Capability.Privilege,
			item.CertPath, item.KeyPath, backupCertPath, backupKeyPath, newCertPath, newKeyPath)
		if rollbackErr != nil {
			return nil, define.NewNginxCertError(define.NginxCertErrIssueRollback,
				"Nginx 配置测试失败，且恢复原证书文件失败: "+rollbackErr.Error()+"；原 Nginx 配置测试结果: "+reloadResult.Message)
		}
		msg := reloadResult.Message
		if reloadResult.Output != "" {
			msg += "\n" + reloadResult.Output
		}
		msg += "\n已恢复原证书和私钥文件，未执行 reload。"
		a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseFailed, "Nginx 配置测试失败，已恢复原证书")
		return nil, define.NewNginxCertError(define.NginxCertErrTestFailed, msg)
	} else {
		result.ReloadError = formatNginxCertReloadFailure(reloadResult)
	}
	result.Issued = true

	// 若随后刷新扫描失败，仍把本地快照标记为 certbot 管理，避免重复弹出发起签发。
	scan.Certificates[idx].Backend = define.NginxCertBackendCertbot
	scan.Certificates[idx].Lineage = lineage
	scan.Certificates[idx].Renewable = true
	scan.Certificates[idx].CanIssue = false
	scan.Certificates[idx].IssueReason = ""
	scan.Certificates[idx].Reason = ""
	fallbackSnapshot := snapshotFromNginxCertScan(scan)

	if opCtx.Err() != nil {
		msg := define.FormatNginxCertError(define.NginxCertErrOperationTimeout, "操作总预算已耗尽，未重新扫描证书")
		result.RefreshError = msg
		capValue := freshCapability
		capValue.Error = truncateNginxCertText(msg, nginxCertCapabilityErrorMax)
		_ = a.saveNginxCertStateFull(machineID, fingerprint, capValue, fallbackSnapshot)
	} else {
		finalProbe, finalProbeErr := a.probeNginxCertsWithTimeout(opCtx, runner)
		if finalProbeErr != nil {
			result.RefreshError = finalProbeErr.Error()
			capValue := freshCapability
			capValue.Error = truncateNginxCertText(finalProbeErr.Error(), nginxCertCapabilityErrorMax)
			_ = a.saveNginxCertStateFull(machineID, fingerprint, capValue, fallbackSnapshot)
		} else if finalProbe.Capability.State == define.NginxCertCapabilityAbsent {
			_ = a.saveNginxCertAbsent(machineID, fingerprint, finalProbe.Capability)
			result.Refreshed = true
		} else {
			finalScan, finalScanErr := a.scanNginxCertsWithTimeout(opCtx, runner, finalProbe, scan.Certificates, thresholdDays)
			if finalScanErr != nil {
				result.RefreshError = finalScanErr.Error()
				capValue := finalProbe.Capability
				capValue.MachineID = machineID
				capValue.ServerTime = scan.ServerTime
				capValue.Error = truncateNginxCertText(finalScanErr.Error(), nginxCertCapabilityErrorMax)
				_ = a.saveNginxCertStateFull(machineID, fingerprint, capValue, fallbackSnapshot)
			} else {
				a.enrichNginxCertScanWithACME(machineID, finalProbe, finalScan)
				finalCapability := finalProbe.Capability
				finalCapability.MachineID = machineID
				finalCapability.ServerTime = finalScan.ServerTime
				finalCapability.Error = ""
				if saveErr := a.saveNginxCertStateFull(machineID, fingerprint, finalCapability, snapshotFromNginxCertScan(finalScan)); saveErr != nil {
					result.RefreshError = saveErr.Error()
				} else {
					result.Refreshed = true
				}
			}
		}
	}

	result.Message = "已用 certbot 签发新证书并接管当前证书路径"
	if result.ReloadError != "" {
		result.Message += "；但 Nginx reload 未完成"
	}
	if result.RefreshError != "" {
		result.Message += "；清单刷新未完成"
	}
	doneMessage := "证书签发接管完成"
	if result.ReloadError != "" {
		doneMessage += "（Nginx reload 未完成）"
	}
	a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseDone, doneMessage)
	return result, nil
}

func nginxCertIssueError(code, message, output string) error {
	msg := strings.TrimSpace(message)
	output = strings.TrimSpace(output)
	if output != "" {
		if msg != "" {
			msg += "\n"
		}
		msg += output
	}
	if msg == "" {
		msg = "证书签发失败"
	}
	return define.NewNginxCertError(code, msg)
}

func (a *App) rollbackNginxCertTakeover(runner machine.RemoteRunner, privilege, certPath, keyPath, backupCertPath, backupKeyPath, newCertPath, newKeyPath string) error {
	script, err := machine.BuildNginxCertTakeoverRollbackScript(
		certPath, keyPath, backupCertPath, backupKeyPath, newCertPath, newKeyPath, privilege)
	if err != nil {
		return err
	}
	// 回滚不受操作总预算约束；留下半切换的证书比超过预算更危险。
	ctx, cancel := context.WithTimeout(a.nginxCertBaseContext(), nginxCertIssueFileTimeout)
	defer cancel()
	out, exitCode, _, runErr := runner.Run(ctx, script, 64*1024)
	if runErr != nil {
		return fmt.Errorf("回滚脚本执行失败: %w", runErr)
	}
	if exitCode != 0 {
		return fmt.Errorf("回滚脚本失败: %s", strings.TrimSpace(string(out)))
	}
	return nil
}
