package machine

import (
	"context"
	"errors"
	"strings"

	"FlashDock/define"
)

// NginxCertReloadResult nginx -t / reload 的结果。
type NginxCertReloadResult struct {
	Reloaded  bool
	Skipped   bool
	ErrorCode string
	Message   string
	Output    string
}

// ReadNginxCertLeafFingerprint 续期后读取 Nginx 配置引用的证书路径并计算叶子指纹。
// 读取的是逻辑路径（通常是 /etc/letsencrypt/live/... 符号链接），而不是旧 archive 路径，
// 否则 certbot 切换符号链接后无法观测到真正变化。
func ReadNginxCertLeafFingerprint(ctx context.Context, runner RemoteRunner, certPath, privilege string) (string, error) {
	certPath = strings.TrimSpace(certPath)
	if runner == nil {
		return "", define.NewNginxCertError(define.NginxCertErrProbe, "远端命令通道不可用")
	}
	if certPath == "" || !strings.HasPrefix(certPath, "/") || strings.ContainsAny(certPath, "\r\n\x00") {
		return "", define.NewNginxCertError(define.NginxCertErrCertUnreadable, "证书路径无效")
	}
	if !IsValidNginxCertPrivilege(privilege) {
		return "", define.NewNginxCertError(define.NginxCertErrNotPrivileged, "无法确认远端权限")
	}
	script := buildNginxCertScanReadScript([]string{certPath}, nil, privilege == "sudo")
	out, _, truncated, err := runner.Run(ctx, script, nginxCertCertReadLimit+64*1024)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", define.NewNginxCertError(define.NginxCertErrCertUnreadable, "读取续期后证书超时")
		}
		return "", define.NewNginxCertError(define.NginxCertErrSSHConnect, "读取续期后证书失败: "+err.Error())
	}
	if truncated {
		return "", define.NewNginxCertError(define.NginxCertErrCertUnreadable, "读取续期后证书输出被截断")
	}
	records, _, _, _, parseErr := parseNginxCertFileProtocol(out, "__FS_NGINX_READ_BEGIN__", "__FS_NGINX_READ_END__")
	if parseErr != nil {
		return "", define.NewNginxCertError(define.NginxCertErrCertUnreadable, parseErr.Error())
	}
	var rec *nginxCertFileRecord
	for i := range records {
		if records[i].Kind == "cert" && records[i].Index == 0 {
			rec = &records[i]
			break
		}
	}
	if rec == nil {
		return "", define.NewNginxCertError(define.NginxCertErrCertUnreadable, "未读取到续期后的证书文件")
	}
	if rec.Error != "" {
		return "", define.NewNginxCertError(define.NginxCertErrCertUnreadable, "续期后证书文件不可读")
	}
	if rec.Truncated {
		return "", define.NewNginxCertError(define.NginxCertErrCertUnreadable, "续期后证书文件超过 1 MiB 上限")
	}
	fingerprint, err := ParseNginxCertLeafFingerprint(rec.Data)
	if err != nil {
		return "", define.NewNginxCertError(define.NginxCertErrCertUnreadable, "续期后证书无法解析: "+err.Error())
	}
	return fingerprint, nil
}

func buildNginxCertCommandScript(command string) string {
	return "set +e\nLC_ALL=C " + command + " 2>&1\nexit $?\n"
}

func nginxCertConfiguredCommand(privilege string, args ...string) string {
	prefix := NginxCertPrivilegePrefix(privilege)
	if privilege == "user" {
		prefix = ""
	}
	var b strings.Builder
	b.WriteString(prefix)
	for i, arg := range args {
		if i > 0 {
			b.WriteByte(' ')
		}
		if strings.HasPrefix(arg, "--") || arg == "-t" || arg == "-s" || arg == "reload" || arg == "is-active" {
			b.WriteString(arg)
		} else {
			b.WriteString(ShellQuotePath(arg))
		}
	}
	return b.String()
}

// ReloadNginxAfterCertRenew 仅在至少一张证书更新后调用：
// 先执行 nginx -t；失败则不 reload；通过后执行 nginx -s reload，
// 失败且 systemd nginx 处于 active 时回退 systemctl reload nginx。
func ReloadNginxAfterCertRenew(ctx context.Context, runner RemoteRunner, probe *NginxCertProbeInfo) NginxCertReloadResult {
	if runner == nil || probe == nil {
		return NginxCertReloadResult{ErrorCode: define.NginxCertErrReloadFailed, Message: "无法执行 Nginx reload"}
	}
	if !probe.Capability.Running {
		return NginxCertReloadResult{Skipped: true, Message: "证书已更新，但 Nginx 未运行，未 reload"}
	}
	if !IsValidNginxCertBinaryPath(probe.Capability.Binary) {
		return NginxCertReloadResult{ErrorCode: define.NginxCertErrReloadFailed, Message: "未找到可用的 Nginx 可执行文件，无法执行 nginx -t/reload"}
	}
	privilege := probe.Capability.Privilege
	if !IsValidNginxCertPrivilege(privilege) {
		return NginxCertReloadResult{ErrorCode: define.NginxCertErrReloadFailed, Message: "无法确认远端执行权限"}
	}

	testCmd := nginxCertConfiguredCommand(privilege, probe.Capability.Binary, "-t")
	testOut, testExit, _, testErr := runner.Run(ctx, buildNginxCertCommandScript(testCmd), 64*1024)
	testText := strings.TrimSpace(string(testOut))
	if testErr != nil {
		if errors.Is(testErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return NginxCertReloadResult{ErrorCode: define.NginxCertErrTestFailed, Message: "nginx -t 超时，未 reload", Output: truncateNginxCertTail(testText, 8*1024)}
		}
		return NginxCertReloadResult{ErrorCode: define.NginxCertErrTestFailed, Message: "nginx -t 执行失败，未 reload: " + testErr.Error(), Output: truncateNginxCertTail(testText, 8*1024)}
	}
	if testExit != 0 {
		return NginxCertReloadResult{ErrorCode: define.NginxCertErrTestFailed, Message: "nginx -t 配置测试失败，未 reload", Output: truncateNginxCertTail(testText, 8*1024)}
	}

	reloadCmd := nginxCertConfiguredCommand(privilege, probe.Capability.Binary, "-s", "reload")
	reloadOut, reloadExit, _, reloadErr := runner.Run(ctx, buildNginxCertCommandScript(reloadCmd), 64*1024)
	reloadText := strings.TrimSpace(string(reloadOut))
	if reloadErr == nil && reloadExit == 0 {
		return NginxCertReloadResult{Reloaded: true, Output: truncateNginxCertTail(reloadText, 8*1024)}
	}

	// 回退 systemctl reload nginx：仅当服务 active 且当前权限允许时。
	if privilege == "user" {
		msg := "nginx -s reload 失败（需要 root 或免密 sudo）"
		if reloadErr != nil {
			msg += ": " + reloadErr.Error()
		}
		return NginxCertReloadResult{ErrorCode: define.NginxCertErrReloadFailed, Message: msg, Output: truncateNginxCertTail(reloadText, 8*1024)}
	}
	fallbackCmd := "systemctl is-active --quiet nginx && systemctl reload nginx"
	if privilege == "sudo" {
		fallbackCmd = "sudo -n systemctl is-active --quiet nginx && sudo -n systemctl reload nginx"
	}
	fallbackOut, fallbackExit, _, fallbackErr := runner.Run(ctx, buildNginxCertCommandScript(fallbackCmd), 64*1024)
	fallbackText := strings.TrimSpace(string(fallbackOut))
	if fallbackErr == nil && fallbackExit == 0 {
		return NginxCertReloadResult{Reloaded: true, Output: truncateNginxCertTail(fallbackText, 8*1024)}
	}
	message := "nginx -s reload 失败"
	if reloadErr != nil {
		message += ": " + reloadErr.Error()
	}
	if fallbackErr != nil {
		message += "；systemctl 回退失败: " + fallbackErr.Error()
	} else if fallbackExit != 0 {
		message += "；systemd nginx 未处于 active 或 systemctl reload 失败"
	}
	return NginxCertReloadResult{
		ErrorCode: define.NginxCertErrReloadFailed,
		Message:   message,
		Output:    truncateNginxCertTail(strings.TrimSpace(reloadText+"\n"+fallbackText), 8*1024),
	}
}

// NginxCertOutcomeFromRun 组装单证书续期 outcome 的公共字段。
func NginxCertOutcomeFromRun(item define.NginxCertItem, lineage string, result, code, message string, exitCode int, output string) define.NginxCertRenewOutcome {
	return define.NginxCertRenewOutcome{
		CertificateID: item.ID,
		CertPath:      item.CertPath,
		Domains:       append([]string{}, item.Domains...),
		Lineage:       lineage,
		Result:        result,
		Code:          code,
		Message:       message,
		Output:        output,
		ExitCode:      exitCode,
	}
}
