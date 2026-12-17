package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"FlashDock/acmeclient"
	"FlashDock/crypto"
	"FlashDock/data"
	"FlashDock/define"
	"FlashDock/machine"
)

const (
	nginxCertACMEIssueTimeout  = 6 * time.Minute
	nginxCertACMEDeployTimeout = 30 * time.Second
)

// GetNginxCertACMESettings 返回本地 ACME 账户与 DNS 服务商公开配置（不含密钥）。
func (a *App) GetNginxCertACMESettings() (*define.NginxCertACMEAccountSettings, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	state, err := a.nginxCertRuntimeState().acmeStore.Get()
	if err != nil {
		return nil, err
	}
	return buildNginxCertACMESettings(state), nil
}

// SaveNginxCertACMESettings 保存本地 ACME 账户设置（邮箱与 CA Directory URL）。
func (a *App) SaveNginxCertACMESettings(input define.NginxCertACMEAccountSettingsInput) (*define.NginxCertACMEAccountSettings, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	caDir, err := validateNginxCertACMECADir(input.CADir)
	if err != nil {
		return nil, err
	}
	email, err := validateNginxCertACMEEmail(input.Email)
	if err != nil {
		return nil, err
	}
	var snapshot *data.NginxCertACMEState
	err = a.nginxCertRuntimeState().acmeStore.Update(func(state *data.NginxCertACMEState) error {
		state.Email = email
		state.CADir = caDir
		copied := *state
		snapshot = &copied
		return nil
	})
	if err != nil {
		return nil, err
	}
	return buildNginxCertACMESettings(snapshot), nil
}

// AddNginxCertACMEDNSProvider 新增本地 ACME DNS-01 服务商配置。
// 凭据字段统一由 vault DEK 加密后再写入 ~/.flashshell/nginx_cert_acme_state.json。
func (a *App) AddNginxCertACMEDNSProvider(input define.NginxCertACMEDNSProviderInput) (*define.NginxCertACMEDNSProvider, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEProviderBad, "请填写 DNS 服务商名称")
	}
	if len([]rune(name)) > 80 {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEProviderBad, "DNS 服务商名称不能超过 80 个字符")
	}
	providerType := strings.ToLower(strings.TrimSpace(input.Type))
	cleanConfig := sanitizeACMEProviderConfig(input.Config)
	if err := acmeclient.ValidateProviderConfig(providerType, cleanConfig); err != nil {
		return nil, err
	}
	rawJSON, err := json.Marshal(cleanConfig)
	if err != nil {
		return nil, fmt.Errorf("序列化 DNS 服务商配置失败: %w", err)
	}
	encryptedConfig, err := crypto.EncryptText(string(rawJSON))
	if err != nil {
		return nil, fmt.Errorf("加密 DNS 服务商凭据失败: %w", err)
	}
	id, err := newACMEProviderID()
	if err != nil {
		return nil, fmt.Errorf("生成 DNS 服务商 ID 失败: %w", err)
	}
	now := time.Now().Unix()
	record := data.NginxCertACMEDNSProvider{
		ID:              id,
		Name:            name,
		Type:            providerType,
		EncryptedConfig: encryptedConfig,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	err = a.nginxCertRuntimeState().acmeStore.Update(func(state *data.NginxCertACMEState) error {
		state.Providers = append(state.Providers, record)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &define.NginxCertACMEDNSProvider{
		ID:        record.ID,
		Name:      record.Name,
		Type:      record.Type,
		CreatedAt: record.CreatedAt,
		UpdatedAt: record.UpdatedAt,
	}, nil
}

// DeleteNginxCertACMEDNSProvider 删除未被引用的本地 DNS 服务商配置。
func (a *App) DeleteNginxCertACMEDNSProvider(providerID string) error {
	if err := a.requireUnlocked(); err != nil {
		return err
	}
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return define.NewNginxCertError(define.NginxCertErrInvalidRequest, "DNS 服务商 ID 为空")
	}
	return a.nginxCertRuntimeState().acmeStore.Update(func(state *data.NginxCertACMEState) error {
		for _, cert := range state.Certificates {
			if cert.ProviderID == providerID {
				return define.NewNginxCertError(define.NginxCertErrACMEProviderInUse, "该 DNS 服务商正在被已托管证书使用，无法删除")
			}
		}
		next := make([]data.NginxCertACMEDNSProvider, 0, len(state.Providers))
		removed := false
		for _, item := range state.Providers {
			if item.ID == providerID {
				removed = true
				continue
			}
			next = append(next, item)
		}
		if !removed {
			return define.NewNginxCertError(define.NginxCertErrACMEProvider, "未找到指定的 DNS 服务商")
		}
		state.Providers = next
		return nil
	})
}

// IssueNginxCertACME 使用 FlashShell 本机最小 ACME 客户端（HTTP-01 或 DNS-01）签发证书，
// 并将证书链和私钥安全部署到远端 Nginx 现有路径（远端无需安装 certbot/acme.sh/lego）。
func (a *App) IssueNginxCertACME(machineID string, req define.NginxCertACMEIssueRequest) (*define.NginxCertIssueResult, error) {
	if err := a.requireUnlocked(); err != nil {
		return nil, err
	}
	machineID = strings.TrimSpace(machineID)
	certID := strings.TrimSpace(req.CertID)
	providerID := strings.TrimSpace(req.ProviderID)
	challenge := strings.ToLower(strings.TrimSpace(req.Challenge))
	if challenge == "" {
		if providerID != "" {
			challenge = define.NginxCertACMEChallengeDNS01
		} else {
			challenge = define.NginxCertACMEChallengeHTTP01
		}
	}
	if machineID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "机器 ID 为空")
	}
	if certID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "证书 ID 为空")
	}
	if challenge != define.NginxCertACMEChallengeDNS01 && challenge != define.NginxCertACMEChallengeHTTP01 {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "不支持的 ACME 验证方式: "+challenge)
	}
	if challenge == define.NginxCertACMEChallengeDNS01 && providerID == "" {
		return nil, define.NewNginxCertError(define.NginxCertErrACMEProvider, "请选择 DNS 服务商")
	}
	if req.MachineID != "" && strings.TrimSpace(req.MachineID) != machineID {
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "请求的机器 ID 与参数不一致")
	}

	runtime := a.nginxCertRuntimeState()
	acmeState, err := runtime.acmeStore.Get()
	if err != nil {
		return nil, err
	}
	var providerMeta data.NginxCertACMEDNSProvider
	var dnsProvider acmeclient.DNSProvider
	providerDisplay := "HTTP-01"
	if challenge == define.NginxCertACMEChallengeDNS01 {
		providerMeta, dnsProvider, err = a.loadACMEDNSProvider(acmeState, providerID)
		if err != nil {
			return nil, err
		}
		providerDisplay = providerMeta.Name
	}

	machineConfig, fingerprint, err := a.nginxCertMachineAndFingerprint(machineID)
	if err != nil {
		return nil, err
	}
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
		Backend:       define.NginxCertBackendACME,
		Provider:      providerDisplay,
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
		return nil, define.NewNginxCertError(define.NginxCertErrInvalidRequest, "该证书已由续期后端管理，请直接续期")
	}
	var domains []string
	var reason string
	if challenge == define.NginxCertACMEChallengeHTTP01 {
		if !item.CanIssueACMEHTTP {
			saveFreshFailureState()
			msg := strings.TrimSpace(item.IssueACMEHTTPReason)
			if msg == "" {
				msg = "当前证书无法使用本地 ACME HTTP-01 签发并接管"
			}
			return nil, define.NewNginxCertError(define.NginxCertErrIssueUnsupported, msg)
		}
		domains, reason = machine.NginxCertACMEHTTPDomains(item)
	} else {
		if !item.CanIssueACME {
			saveFreshFailureState()
			msg := strings.TrimSpace(item.IssueACMEReason)
			if msg == "" {
				msg = "当前证书无法使用本地 ACME 签发并接管"
			}
			return nil, define.NewNginxCertError(define.NginxCertErrIssueUnsupported, msg)
		}
		domains, reason = machine.NginxCertACMEDomains(item)
	}
	if reason != "" {
		saveFreshFailureState()
		return nil, define.NewNginxCertError(define.NginxCertErrIssueUnsupported, reason)
	}

	caDir := strings.TrimSpace(acmeState.CADir)
	if caDir == "" {
		caDir = define.NginxCertACMEProdDirectory
	}
	accountKeyPEM, accountURI, err := a.ensureACMEAccountKey(caDir, acmeState.Email)
	if err != nil {
		return nil, err
	}

	var httpResponder acmeclient.HTTP01Responder
	if challenge == define.NginxCertACMEChallengeHTTP01 {
		httpResponder = machine.NewNginxHTTP01Responder(runner, probeInfo)
		a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseStarting,
			fmt.Sprintf("正在通过本地 ACME + HTTP-01 为 %s 签发证书…", strings.Join(domains, ", ")))
	} else {
		a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseStarting,
			fmt.Sprintf("正在通过本地 ACME + DNS-01（%s）为 %s 签发证书…", providerMeta.Name, strings.Join(domains, ", ")))
	}
	issueCtx, cancelIssue := context.WithTimeout(opCtx, nginxCertACMEIssueTimeout)
	obtained, err := runtime.obtainCertificate(issueCtx, acmeclient.ObtainInput{
		CADir:         caDir,
		Email:         acmeState.Email,
		AccountKeyPEM: accountKeyPEM,
		AccountURI:    accountURI,
		Domains:       domains,
		ChallengeType: challenge,
		Provider:      dnsProvider,
		HTTPResponder: httpResponder,
		Progress: func(msg string) {
			a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseRenewing, msg)
		},
	})
	cancelIssue()
	if err != nil {
		a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseFailed, err.Error())
		return nil, err
	}
	if obtained.AccountURI != "" && obtained.AccountURI != accountURI {
		_ = a.saveACMEAccountURI(caDir, acmeState.Email, obtained.AccountURI)
	}

	stamp := machine.ACMEDeployTimestamp()
	backupCertPath, backupKeyPath := machine.NginxCertACMEDeployPaths(item.CertPath, item.KeyPath, stamp)
	result.CertPath = item.CertPath
	result.KeyPath = item.KeyPath
	result.BackupCertPath = backupCertPath
	result.BackupKeyPath = backupKeyPath

	deployScript, err := machine.BuildNginxCertACMECertDeployScript(
		item.CertPath, item.KeyPath, backupCertPath, backupKeyPath,
		obtained.CertificatePEM, obtained.PrivateKeyPEM, probeInfo.Capability.Privilege)
	if err != nil {
		return nil, err
	}
	a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseReloading, "证书已签发，正在部署到远端 Nginx 路径…")
	deployCtx, cancelDeploy := context.WithTimeout(opCtx, nginxCertACMEDeployTimeout)
	deployOut, deployExit, _, deployErr := runner.Run(deployCtx, deployScript, 64*1024)
	cancelDeploy()
	if deployErr != nil {
		return nil, nginxCertIssueError(define.NginxCertErrIssueFailed, "部署证书文件失败: "+deployErr.Error(), strings.TrimSpace(string(deployOut)))
	}
	if deployExit != 0 {
		return nil, nginxCertIssueError(define.NginxCertErrIssueFailed, "部署证书文件失败", strings.TrimSpace(string(deployOut)))
	}

	a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseReloading, "正在验证 Nginx 配置并 reload…")
	reloadCtx, cancelReload := context.WithTimeout(opCtx, nginxCertReloadTimeout)
	reloadResult := machine.ReloadNginxAfterCertRenew(reloadCtx, runner, probeInfo)
	cancelReload()
	if reloadResult.Reloaded {
		result.Reloaded = true
	} else if reloadResult.ErrorCode == define.NginxCertErrTestFailed || (reloadResult.ErrorCode != "" && reloadResult.ErrorCode != define.NginxCertErrReloadFailed) {
		rollbackErr := a.rollbackNginxCertACMEDeploy(runner, probeInfo.Capability.Privilege,
			item.CertPath, item.KeyPath, backupCertPath, backupKeyPath)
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
	if len(obtained.Warnings) > 0 {
		result.Output = strings.Join(obtained.Warnings, "\n")
	}

	now := time.Now().Unix()
	_ = runtime.acmeStore.Update(func(state *data.NginxCertACMEState) error {
		key := data.NginxCertACMECertificateKey(machineID, item.ID)
		state.Certificates[key] = data.NginxCertACMECertificate{
			MachineID:     machineID,
			CertificateID: item.ID,
			CertPath:      item.CertPath,
			KeyPath:       item.KeyPath,
			Domains:       append([]string(nil), domains...),
			Challenge:     challenge,
			ProviderID:    providerMeta.ID,
			ProviderName:  providerDisplay,
			CADir:         caDir,
			Fingerprint:   obtained.Fingerprint,
			IssuedAt:      now,
			UpdatedAt:     now,
		}
		return nil
	})

	scan.Certificates[idx].Backend = define.NginxCertBackendACME
	scan.Certificates[idx].ACMEChallenge = challenge
	scan.Certificates[idx].ACMEProviderName = providerDisplay
	scan.Certificates[idx].Renewable = true
	scan.Certificates[idx].CanIssue = false
	scan.Certificates[idx].IssueReason = ""
	scan.Certificates[idx].CanIssueACME = false
	scan.Certificates[idx].IssueACMEReason = ""
	scan.Certificates[idx].CanIssueACMEHTTP = false
	scan.Certificates[idx].IssueACMEHTTPReason = ""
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

	result.Message = fmt.Sprintf("已通过本地 ACME（%s）签发并接管当前证书路径", providerDisplay)
	if result.ReloadError != "" {
		result.Message += "；但 Nginx reload 未完成"
	}
	if result.RefreshError != "" {
		result.Message += "；清单刷新未完成"
	}
	doneMessage := "本地 ACME 签发接管完成"
	if result.ReloadError != "" {
		doneMessage += "（Nginx reload 未完成）"
	}
	a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseDone, doneMessage)
	return result, nil
}

// renewSingleNginxCertACME 使用本地 ACME + DNS-01 续期已接管的 Nginx 证书。
func (a *App) renewSingleNginxCertACME(ctx context.Context, runner machine.RemoteRunner, probeInfo *machine.NginxCertProbeInfo, machineID string, item define.NginxCertItem) define.NginxCertRenewOutcome {
	base := machine.NginxCertOutcomeFromRun(item, item.ACMEProviderName, define.NginxCertOutcomeFailed, "", "", 0, "")
	if probeInfo == nil {
		base.Code = define.NginxCertErrProbe
		base.Message = "缺少探测结果，无法续期"
		return base
	}
	if probeInfo.Capability.Privilege != "root" && probeInfo.Capability.Privilege != "sudo" {
		base.Code = define.NginxCertErrNotPrivileged
		base.Message = "部署续期后的证书需要 root 或免密 sudo 权限"
		return base
	}
	runtime := a.nginxCertRuntimeState()
	acmeState, err := runtime.acmeStore.Get()
	if err != nil {
		base.Code = define.NginxCertErrStateCorrupt
		base.Message = "读取本地 ACME 状态失败: " + err.Error()
		return base
	}
	key := data.NginxCertACMECertificateKey(machineID, item.ID)
	rec, ok := acmeState.Certificates[key]
	if !ok {
		base.Code = define.NginxCertErrLineageNotFound
		base.Message = "未找到该证书的本地 ACME 托管记录"
		return base
	}
	challenge := strings.ToLower(strings.TrimSpace(rec.Challenge))
	if challenge == "" {
		challenge = define.NginxCertACMEChallengeDNS01
	}
	var providerMeta data.NginxCertACMEDNSProvider
	var dnsProvider acmeclient.DNSProvider
	var httpResponder acmeclient.HTTP01Responder
	providerDisplay := "HTTP-01"
	if challenge == define.NginxCertACMEChallengeHTTP01 {
		httpResponder = machine.NewNginxHTTP01Responder(runner, probeInfo)
	} else {
		providerMeta, dnsProvider, err = a.loadACMEDNSProvider(acmeState, rec.ProviderID)
		if err != nil {
			base.Code = define.NginxCertCodeFromError(err)
			if base.Code == "" {
				base.Code = define.NginxCertErrACMEProvider
			}
			base.Message = err.Error()
			return base
		}
		providerDisplay = providerMeta.Name
	}
	base.Lineage = providerDisplay

	var domains []string
	var reason string
	if challenge == define.NginxCertACMEChallengeHTTP01 {
		domains, reason = machine.NginxCertACMEHTTPDomains(item)
	} else {
		domains, reason = machine.NginxCertACMEDomains(item)
	}
	if reason != "" {
		if len(rec.Domains) > 0 {
			domains = append([]string(nil), rec.Domains...)
		} else {
			base.Code = define.NginxCertErrACMEDNS
			base.Message = reason
			return base
		}
	}
	caDir := strings.TrimSpace(rec.CADir)
	if caDir == "" {
		caDir = strings.TrimSpace(acmeState.CADir)
	}
	if caDir == "" {
		caDir = define.NginxCertACMEProdDirectory
	}
	accountKeyPEM, accountURI, err := a.ensureACMEAccountKey(caDir, acmeState.Email)
	if err != nil {
		base.Code = define.NginxCertCodeFromError(err)
		if base.Code == "" {
			base.Code = define.NginxCertErrACMEAccount
		}
		base.Message = err.Error()
		return base
	}

	attemptCtx, cancel := context.WithTimeout(ctx, nginxCertACMEIssueTimeout)
	obtained, err := runtime.obtainCertificate(attemptCtx, acmeclient.ObtainInput{
		CADir:         caDir,
		Email:         acmeState.Email,
		AccountKeyPEM: accountKeyPEM,
		AccountURI:    accountURI,
		Domains:       domains,
		ChallengeType: challenge,
		Provider:      dnsProvider,
		HTTPResponder: httpResponder,
		Progress: func(msg string) {
			a.emitNginxCertProgress(machineID, item.ID, define.NginxCertPhaseRenewing, msg)
		},
	})
	timedOut := err != nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(attemptCtx.Err(), context.DeadlineExceeded))
	canceled := err != nil && (errors.Is(err, context.Canceled) || errors.Is(attemptCtx.Err(), context.Canceled))
	cancel()
	if err != nil {
		switch {
		case timedOut:
			base.Code = define.NginxCertErrOperationTimeout
			base.Message = "本地 ACME 续期超时: " + err.Error()
		case canceled:
			base.Code = define.NginxCertErrCancelled
			base.Message = "续期已取消或应用正在退出"
		default:
			base.Code = define.NginxCertCodeFromError(err)
			if base.Code == "" {
				base.Code = define.NginxCertErrACMEOrder
			}
			base.Message = err.Error()
		}
		return base
	}
	if obtained.AccountURI != "" && obtained.AccountURI != accountURI {
		_ = a.saveACMEAccountURI(caDir, acmeState.Email, obtained.AccountURI)
	}
	if len(obtained.Warnings) > 0 {
		base.Output = truncateNginxCertTextTail(strings.Join(obtained.Warnings, "\n"), nginxCertOutcomeOutputLimit)
	}

	stamp := machine.ACMEDeployTimestamp()
	backupCertPath, backupKeyPath := machine.NginxCertACMEDeployPaths(item.CertPath, item.KeyPath, stamp)
	deployScript, err := machine.BuildNginxCertACMECertDeployScript(
		item.CertPath, item.KeyPath, backupCertPath, backupKeyPath,
		obtained.CertificatePEM, obtained.PrivateKeyPEM, probeInfo.Capability.Privilege)
	if err != nil {
		base.Code = define.NginxCertCodeFromError(err)
		if base.Code == "" {
			base.Code = define.NginxCertErrIssueFailed
		}
		base.Message = err.Error()
		return base
	}
	deployCtx, cancelDeploy := context.WithTimeout(ctx, nginxCertACMEDeployTimeout)
	deployOut, deployExit, _, deployErr := runner.Run(deployCtx, deployScript, 64*1024)
	cancelDeploy()
	if deployErr != nil || deployExit != 0 {
		base.Code = define.NginxCertErrIssueFailed
		if deployErr != nil {
			base.Message = "部署新证书失败: " + deployErr.Error()
		} else {
			base.Message = "部署新证书失败: " + strings.TrimSpace(string(deployOut))
		}
		return base
	}

	verifyCtx, cancelVerify := context.WithTimeout(ctx, nginxCertVerifyTimeout)
	postFingerprint, verifyErr := machine.ReadNginxCertLeafFingerprint(verifyCtx, runner, item.CertPath, probeInfo.Capability.Privilege)
	cancelVerify()
	if verifyErr != nil {
		base.Code = define.NginxCertErrVerifyFailed
		base.Message = "本地 ACME 证书已部署，但无法校验新证书指纹: " + verifyErr.Error()
		return base
	}
	if postFingerprint == item.Fingerprint {
		base.Result = define.NginxCertOutcomeUnchanged
		base.Message = "证书指纹未变化，未执行 reload"
		return base
	}

	_ = runtime.acmeStore.Update(func(state *data.NginxCertACMEState) error {
		cur := state.Certificates[key]
		cur.MachineID = machineID
		cur.CertificateID = item.ID
		cur.CertPath = item.CertPath
		cur.KeyPath = item.KeyPath
		cur.Domains = append([]string(nil), domains...)
		cur.Challenge = challenge
		cur.ProviderID = providerMeta.ID
		cur.ProviderName = providerDisplay
		cur.CADir = caDir
		cur.Fingerprint = postFingerprint
		cur.UpdatedAt = time.Now().Unix()
		state.Certificates[key] = cur
		return nil
	})

	base.Result = define.NginxCertOutcomeUpdated
	base.Message = fmt.Sprintf("已通过本地 ACME（%s）更新证书", providerDisplay)
	return base
}

// enrichNginxCertScanWithACME 将本机 ACME 托管记录与 DNS 服务商配置叠加到扫描结果上。
func (a *App) enrichNginxCertScanWithACME(machineID string, probeInfo *machine.NginxCertProbeInfo, scan *machine.NginxCertScanResult) {
	if scan == nil || len(scan.Certificates) == 0 {
		return
	}
	acmeState, err := a.nginxCertRuntimeState().acmeStore.Get()
	if err != nil || acmeState == nil {
		return
	}
	applyACMEEnrichmentToItems(machineID, probeInfo, scan.Certificates, acmeState)
}

// enrichNginxCertViewWithACME 在只读加载缓存视图时叠加最新的本地 ACME 状态（不发起 SSH）。
func (a *App) enrichNginxCertViewWithACME(machineID string, view *define.NginxCertView) {
	if view == nil || len(view.Certificates) == 0 {
		return
	}
	acmeState, err := a.nginxCertRuntimeState().acmeStore.Get()
	if err != nil || acmeState == nil {
		return
	}
	probeInfo := &machine.NginxCertProbeInfo{Capability: view.Capability}
	applyACMEEnrichmentToItems(machineID, probeInfo, view.Certificates, acmeState)
}

func applyACMEEnrichmentToItems(machineID string, probeInfo *machine.NginxCertProbeInfo, items []define.NginxCertItem, acmeState *data.NginxCertACMEState) {
	providersByID := make(map[string]data.NginxCertACMEDNSProvider, len(acmeState.Providers))
	for _, p := range acmeState.Providers {
		providersByID[p.ID] = p
	}
	hasProvider := len(acmeState.Providers) > 0
	keyPathUsage := make(map[string]int)
	for _, item := range items {
		if item.KeyPath != "" {
			keyPathUsage[path.Clean(item.KeyPath)]++
		}
	}
	for i := range items {
		item := &items[i]
		// 已由 certbot 管理时，保留 certbot 后端，不覆盖。
		if item.Backend == define.NginxCertBackendCertbot {
			item.CanIssueACME = false
			item.IssueACMEReason = ""
			item.CanIssueACMEHTTP = false
			item.IssueACMEHTTPReason = ""
			continue
		}
		recKey := data.NginxCertACMECertificateKey(machineID, item.ID)
		if rec, ok := acmeState.Certificates[recKey]; ok &&
			path.Clean(rec.CertPath) == path.Clean(item.CertPath) &&
			path.Clean(rec.KeyPath) == path.Clean(item.KeyPath) &&
			(item.State == define.NginxCertStateValid || item.State == define.NginxCertStateExpiring || item.State == define.NginxCertStateExpired || item.State == define.NginxCertStateUnknown) {
			item.Backend = define.NginxCertBackendACME
			item.CanIssue = false
			item.IssueReason = ""
			item.CanIssueACME = false
			item.IssueACMEReason = ""
			item.CanIssueACMEHTTP = false
			item.IssueACMEHTTPReason = ""
			recChallenge := strings.ToLower(strings.TrimSpace(rec.Challenge))
			if recChallenge == "" {
				recChallenge = define.NginxCertACMEChallengeDNS01
			}
			item.ACMEChallenge = recChallenge
			if recChallenge == define.NginxCertACMEChallengeHTTP01 {
				item.ACMEProviderName = "HTTP-01"
				item.Renewable = true
				item.Reason = ""
			} else if provider, exists := providersByID[rec.ProviderID]; exists {
				item.ACMEProviderName = provider.Name
				item.Renewable = true
				item.Reason = ""
			} else {
				item.ACMEProviderName = rec.ProviderName
				item.Renewable = false
				item.Reason = "本地 ACME 绑定的 DNS 服务商已不存在，请重新配置并签发"
			}
			continue
		}
		// 若之前在缓存里标为 acme 但本地记录已被删，清除旧标记。
		if item.Backend == define.NginxCertBackendACME {
			item.Backend = ""
			item.ACMEProviderName = ""
			item.ACMEChallenge = ""
			item.Renewable = false
		}
		if item.Renewable {
			item.CanIssueACME = false
			item.IssueACMEReason = ""
			item.CanIssueACMEHTTP = false
			item.IssueACMEHTTPReason = ""
			continue
		}
		canACME, acmeReason := machine.CanIssueNginxCertACME(*item, probeInfo, keyPathUsage, hasProvider)
		canHTTP, httpReason := machine.CanIssueNginxCertACMEHTTP(*item, probeInfo, keyPathUsage)
		item.CanIssueACME = canACME
		item.IssueACMEReason = acmeReason
		item.CanIssueACMEHTTP = canHTTP
		item.IssueACMEHTTPReason = httpReason
		if (canHTTP || canACME) && !item.CanIssue && item.State != define.NginxCertStateUnreadable {
			if canHTTP && !canACME {
				item.Reason = "可通过本地 ACME (HTTP-01) 直接签发并接管（无需安装 certbot 或配置 DNS 服务商）"
			} else {
				item.Reason = "可通过本地 ACME（HTTP-01 / DNS-01）签发并接管（无需主机安装 certbot）"
			}
		}
	}
}

func (a *App) loadACMEDNSProvider(state *data.NginxCertACMEState, providerID string) (data.NginxCertACMEDNSProvider, acmeclient.DNSProvider, error) {
	if state == nil {
		return data.NginxCertACMEDNSProvider{}, nil, define.NewNginxCertError(define.NginxCertErrACMEProvider, "未配置 DNS 服务商")
	}
	var found *data.NginxCertACMEDNSProvider
	for i := range state.Providers {
		if state.Providers[i].ID == providerID {
			found = &state.Providers[i]
			break
		}
	}
	if found == nil {
		return data.NginxCertACMEDNSProvider{}, nil, define.NewNginxCertError(define.NginxCertErrACMEProvider, "未找到指定的 DNS 服务商")
	}
	plain, err := crypto.DecryptText(found.EncryptedConfig)
	if err != nil {
		return data.NginxCertACMEDNSProvider{}, nil, define.NewNginxCertError(define.NginxCertErrACMEProviderBad, "解密 DNS 服务商凭据失败，请重新配置该服务商")
	}
	var cfg map[string]string
	if err := json.Unmarshal([]byte(plain), &cfg); err != nil {
		return data.NginxCertACMEDNSProvider{}, nil, define.NewNginxCertError(define.NginxCertErrACMEProviderBad, "解析 DNS 服务商凭据失败")
	}
	provider, err := a.nginxCertRuntimeState().createDNSProvider(found.Type, cfg)
	if err != nil {
		return data.NginxCertACMEDNSProvider{}, nil, err
	}
	return *found, provider, nil
}

func (a *App) ensureACMEAccountKey(caDir, email string) ([]byte, string, error) {
	caDir = strings.TrimSpace(caDir)
	if caDir == "" {
		caDir = define.NginxCertACMEProdDirectory
	}
	runtime := a.nginxCertRuntimeState()
	var keyPEM []byte
	var accountURI string
	err := runtime.acmeStore.Update(func(state *data.NginxCertACMEState) error {
		acct, ok := state.Accounts[caDir]
		if ok && acct.EncryptedKey != "" {
			plain, decErr := crypto.DecryptText(acct.EncryptedKey)
			if decErr == nil && strings.TrimSpace(plain) != "" {
				keyPEM = []byte(plain)
				accountURI = strings.TrimSpace(acct.URI)
				return nil
			}
		}
		generated, genErr := acmeclient.GenerateAccountKeyPEM()
		if genErr != nil {
			return define.NewNginxCertError(define.NginxCertErrACMEAccount, "生成 ACME 账户私钥失败: "+genErr.Error())
		}
		enc, encErr := crypto.EncryptText(string(generated))
		if encErr != nil {
			return define.NewNginxCertError(define.NginxCertErrACMEAccount, "加密 ACME 账户私钥失败: "+encErr.Error())
		}
		state.Accounts[caDir] = data.NginxCertACMEAccount{
			CADir:        caDir,
			Email:        strings.TrimSpace(email),
			EncryptedKey: enc,
		}
		keyPEM = generated
		accountURI = ""
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return keyPEM, accountURI, nil
}

func (a *App) saveACMEAccountURI(caDir, email, accountURI string) error {
	caDir = strings.TrimSpace(caDir)
	accountURI = strings.TrimSpace(accountURI)
	if caDir == "" || accountURI == "" {
		return nil
	}
	return a.nginxCertRuntimeState().acmeStore.Update(func(state *data.NginxCertACMEState) error {
		acct := state.Accounts[caDir]
		acct.CADir = caDir
		if strings.TrimSpace(email) != "" {
			acct.Email = strings.TrimSpace(email)
		}
		acct.URI = accountURI
		if acct.RegisteredAt == 0 {
			acct.RegisteredAt = time.Now().Unix()
		}
		state.Accounts[caDir] = acct
		return nil
	})
}

func (a *App) rollbackNginxCertACMEDeploy(runner machine.RemoteRunner, privilege, certPath, keyPath, backupCertPath, backupKeyPath string) error {
	script, err := machine.BuildNginxCertACMERollbackScript(certPath, keyPath, backupCertPath, backupKeyPath, privilege)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.nginxCertBaseContext(), nginxCertACMEDeployTimeout)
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

func (a *App) forgetNginxCertACMEForMachine(machineID string) error {
	machineID = strings.TrimSpace(machineID)
	if machineID == "" {
		return nil
	}
	prefix := machineID + "|"
	return a.nginxCertRuntimeState().acmeStore.Update(func(state *data.NginxCertACMEState) error {
		for key, rec := range state.Certificates {
			if rec.MachineID == machineID || strings.HasPrefix(key, prefix) {
				delete(state.Certificates, key)
			}
		}
		return nil
	})
}

func (a *App) reencryptNginxCertACMESecrets(oldDecrypt, newEncrypt func(string) (string, error)) error {
	re := func(enc *string) error {
		if enc == nil || *enc == "" {
			return nil
		}
		plain, err := oldDecrypt(*enc)
		if err != nil {
			return nil
		}
		out, err := newEncrypt(plain)
		if err != nil {
			return err
		}
		*enc = out
		return nil
	}
	return a.nginxCertRuntimeState().acmeStore.Update(func(state *data.NginxCertACMEState) error {
		for caDir, acct := range state.Accounts {
			if err := re(&acct.EncryptedKey); err != nil {
				return err
			}
			state.Accounts[caDir] = acct
		}
		for i := range state.Providers {
			if err := re(&state.Providers[i].EncryptedConfig); err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *App) wipeNginxCertACMESecrets() error {
	return a.nginxCertRuntimeState().acmeStore.Update(func(state *data.NginxCertACMEState) error {
		for caDir, acct := range state.Accounts {
			acct.EncryptedKey = ""
			acct.URI = ""
			acct.RegisteredAt = 0
			state.Accounts[caDir] = acct
		}
		for i := range state.Providers {
			state.Providers[i].EncryptedConfig = ""
		}
		return nil
	})
}

func buildNginxCertACMESettings(state *data.NginxCertACMEState) *define.NginxCertACMEAccountSettings {
	out := &define.NginxCertACMEAccountSettings{
		CADir:     define.NginxCertACMEProdDirectory,
		Providers: []define.NginxCertACMEDNSProvider{},
	}
	if state == nil {
		return out
	}
	out.Email = strings.TrimSpace(state.Email)
	if strings.TrimSpace(state.CADir) != "" {
		out.CADir = strings.TrimSpace(state.CADir)
	}
	if acct, ok := state.Accounts[out.CADir]; ok && acct.EncryptedKey != "" && strings.TrimSpace(acct.URI) != "" {
		out.AccountRegistered = true
	}
	for _, p := range state.Providers {
		out.Providers = append(out.Providers, define.NginxCertACMEDNSProvider{
			ID:        p.ID,
			Name:      p.Name,
			Type:      p.Type,
			CreatedAt: p.CreatedAt,
			UpdatedAt: p.UpdatedAt,
		})
	}
	return out
}

func validateNginxCertACMECADir(raw string) (string, error) {
	caDir := strings.TrimSpace(raw)
	if caDir == "" {
		return define.NginxCertACMEProdDirectory, nil
	}
	u, err := url.Parse(caDir)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || strings.TrimSpace(u.Host) == "" {
		return "", define.NewNginxCertError(define.NginxCertErrACMECADir, "ACME CA 目录地址必须是有效的 HTTPS URL")
	}
	return caDir, nil
}

func validateNginxCertACMEEmail(raw string) (string, error) {
	email := strings.TrimSpace(raw)
	if email == "" {
		return "", nil
	}
	if strings.ContainsAny(email, " \t\r\n") || !strings.Contains(email, "@") || len(email) > 254 {
		return "", define.NewNginxCertError(define.NginxCertErrInvalidRequest, "ACME 联系邮箱格式无效")
	}
	return email, nil
}

func sanitizeACMEProviderConfig(raw map[string]string) map[string]string {
	out := make(map[string]string, len(raw))
	for key, value := range raw {
		k := strings.TrimSpace(key)
		v := strings.TrimSpace(value)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}

func newACMEProviderID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "dns_" + hex.EncodeToString(b[:]), nil
}
