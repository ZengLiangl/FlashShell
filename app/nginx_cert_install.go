package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"FlashDock/define"
	"FlashDock/machine"
)

const (
	nginxCertInstallTimeout     = 10 * time.Minute
	nginxCertInstallOutputLimit = 512 * 1024
)

// InstallNginxCertbot 在用户明确点击“安装 certbot”后，通过主机包管理器自动安装 certbot。
// 只支持非交互安装：需要 root 或免密 sudo；不会在探测/扫描时自动执行。
func (a *App) InstallNginxCertbot(machineID string) (*define.NginxCertInstallResult, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器 ID 为空")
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
		return nil, define.NewNginxCertError(define.NginxCertErrAbsent, "未检测到 Nginx，无法安装 certbot")
	}
	if err := runtime.beginNginxCertOperation(machineID, define.NginxCertOperationInstall); err != nil {
		return nil, err
	}
	defer runtime.endNginxCertOperation(machineID)

	result := &define.NginxCertInstallResult{MachineID: machineID}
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
		return nil, define.NewNginxCertError(define.NginxCertErrAbsent, "未检测到 Nginx，无法安装 certbot")
	}

	if probeInfo.Capability.HasCertbot {
		result.AlreadyInstalled = true
		result.CertbotVersion = probeInfo.Capability.CertbotVersion
		result.Message = "主机已安装 certbot"
	} else {
		if probeInfo.Capability.Privilege != "root" && probeInfo.Capability.Privilege != "sudo" {
			return nil, define.NewNginxCertError(define.NginxCertErrNotPrivileged, "自动安装 certbot 需要 root 或免密 sudo 权限")
		}
		script, err := machine.BuildCertbotInstallScript(probeInfo.Capability.Privilege)
		if err != nil {
			return nil, err
		}
		a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseStarting, "正在主机上安装 certbot…")
		installCtx, cancelInstall := context.WithTimeout(opCtx, nginxCertInstallTimeout)
		out, exitCode, _, runErr := runner.Run(installCtx, script, nginxCertInstallOutputLimit)
		timedOut := runErr != nil && (errors.Is(runErr, context.DeadlineExceeded) || errors.Is(installCtx.Err(), context.DeadlineExceeded))
		canceled := runErr != nil && (errors.Is(runErr, context.Canceled) || errors.Is(installCtx.Err(), context.Canceled))
		cancelInstall()
		method, pluginMissing, cleaned := machine.ParseCertbotInstallOutput(out)
		result.Method = method
		result.NginxPluginMissing = pluginMissing
		result.Output = truncateNginxCertTextTail(cleaned, nginxCertOutcomeOutputLimit)
		if runErr != nil {
			switch {
			case timedOut:
				hint := "安装 certbot 超时（10 分钟）"
				a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseFailed, hint)
				return nil, nginxCertIssueError(define.NginxCertErrCertbotInstall, hint, result.Output)
			case canceled:
				hint := "安装 certbot 已取消或应用正在退出"
				a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseFailed, hint)
				return nil, nginxCertIssueError(define.NginxCertErrCancelled, hint, result.Output)
			default:
				hint := "安装 certbot 时 SSH 会话中断: " + runErr.Error()
				a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseFailed, hint)
				return nil, nginxCertIssueError(define.NginxCertErrSSHConnect, hint, result.Output)
			}
		}
		if exitCode != 0 {
			hint := "自动安装 certbot 失败"
			if result.NginxPluginMissing {
				hint = "certbot 已安装，但 Nginx 插件未安装"
			}
			a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseFailed, hint)
			return nil, nginxCertIssueError(define.NginxCertErrCertbotInstall, hint, result.Output)
		}

		// 安装后重新探测，确认 certbot 真的可用并取得路径/版本。
		probeCtx2, cancelProbe2 := context.WithTimeout(opCtx, nginxCertProbeTimeout)
		probeInfo, err = machine.ProbeNginxCerts(probeCtx2, runner)
		cancelProbe2()
		if err != nil {
			a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseFailed, "certbot 安装命令已执行，但重新检测失败")
			return nil, define.NewNginxCertError(define.NginxCertErrCertbotInstall, "安装命令已执行，但重新检测主机失败: "+err.Error())
		}
		if probeInfo.Capability.State == define.NginxCertCapabilityAbsent {
			_ = a.saveNginxCertAbsent(machineID, fingerprint, probeInfo.Capability)
			return nil, define.NewNginxCertError(define.NginxCertErrAbsent, "安装后未检测到 Nginx，功能已隐藏")
		}
		if !probeInfo.Capability.HasCertbot {
			a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseFailed, "安装命令执行成功，但未检测到 certbot")
			return nil, define.NewNginxCertError(define.NginxCertErrCertbotInstall,
				"安装命令已执行，但未在 PATH 或标准路径上找到 certbot；请查看主机包管理输出后重试")
		}
		result.Installed = true
		result.CertbotVersion = probeInfo.Capability.CertbotVersion
		result.Message = "certbot 已安装"
	}

	// 安装完成（或本来就已安装）后，用新的探测结果扫描一次，让 UI 立刻拿到最新清单。
	previous := []define.NginxCertItem{}
	if found && old.Snapshot != nil {
		previous = old.Snapshot.Certificates
	}
	thresholdDays := define.NginxCertRenewBeforeDays
	if found {
		thresholdDays = defaultNginxCertRenewBeforeDays(old.RenewBeforeDays)
	}
	scan, scanErr := a.scanNginxCertsWithTimeout(opCtx, runner, probeInfo, previous, thresholdDays)
	if scanErr != nil {
		capValue := probeInfo.Capability
		capValue.MachineID = machineID
		capValue.Error = truncateNginxCertText(scanErr.Error(), nginxCertCapabilityErrorMax)
		a.recordNginxCertFailure(machineID, fingerprint, old, found, &capValue, scanErr)
		result.Refreshed = false
		result.RefreshError = scanErr.Error()
		if result.Message == "" {
			result.Message = "已安装 certbot"
		}
		result.Message += "；但证书清单扫描失败，请稍后刷新"
		a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseDone, "certbot 已就绪，但证书清单扫描失败")
		return result, nil
	}
	a.enrichNginxCertScanWithACME(machineID, probeInfo, scan)
	capability := probeInfo.Capability
	capability.MachineID = machineID
	capability.ServerTime = scan.ServerTime
	capability.Error = ""
	if err := a.saveNginxCertStateFull(machineID, fingerprint, capability, snapshotFromNginxCertScan(scan)); err != nil {
		return nil, err
	}
	result.Refreshed = true
	if result.Installed && result.NginxPluginMissing {
		result.Message = "certbot 已安装，但 Nginx 插件未安装；签发新证书可能失败，请手动安装 python3-certbot-nginx"
	}
	if result.AlreadyInstalled {
		result.Message = "主机已安装 certbot，已刷新证书清单"
	}
	if result.Message == "" {
		result.Message = "certbot 已就绪"
	}
	a.emitNginxCertProgress(machineID, "", define.NginxCertPhaseDone, result.Message)
	return result, nil
}
