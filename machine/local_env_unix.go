//go:build !windows

package machine

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	localEnvSentinelBegin = "__FLASHSHELL_ENV_BEGIN__"
	localEnvSentinelEnd   = "__FLASHSHELL_ENV_END__"
	localEnvCacheTTL      = 30 * time.Second
)

var (
	unixShellEnvMu      sync.Mutex
	unixShellEnvCache   map[string]string
	unixShellEnvExpires time.Time
)

var ignoredShellEnvKeys = map[string]struct{}{
	"_":      {},
	"PWD":    {},
	"OLDPWD": {},
	"SHLVL":  {},
}

// buildLocalCommandEnv 构建本地命令执行环境变量：
// 合并当前进程环境与用户系统/登录 Shell 环境（覆盖 /etc/profile、~/.zprofile、~/.zshrc、~/.bash_profile、~/.bashrc 等）。
func buildLocalCommandEnv() []string {
	merged := localEnvSliceToMap(os.Environ())
	for k, v := range loadUnixUserShellEnv() {
		if _, skip := ignoredShellEnvKeys[k]; skip {
			continue
		}
		merged[k] = v
	}

	for _, key := range []string{"LANG", "LC_ALL", "LC_CTYPE"} {
		if !isUTF8Locale(merged[key]) {
			merged[key] = "en_US.UTF-8"
		}
	}
	merged["TERM"] = "xterm-256color"
	merged["COLORTERM"] = "truecolor"
	merged["FORCE_COLOR"] = "1"
	merged["CLICOLOR"] = "1"
	merged["CLICOLOR_FORCE"] = "1"

	out := make([]string, 0, len(merged))
	for k, v := range merged {
		out = append(out, k+"="+v)
	}
	return out
}

func localEnvSliceToMap(pairs []string) map[string]string {
	res := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		idx := strings.IndexByte(pair, '=')
		if idx <= 0 {
			continue
		}
		res[pair[:idx]] = pair[idx+1:]
	}
	return res
}

func loadUnixUserShellEnv() map[string]string {
	unixShellEnvMu.Lock()
	defer unixShellEnvMu.Unlock()

	if unixShellEnvCache != nil && time.Now().Before(unixShellEnvExpires) {
		return unixShellEnvCache
	}

	shell, _ := defaultUnixShell()
	// 先尝试 login + interactive，覆盖 ~/.zprofile、~/.zshrc、~/.bash_profile、~/.bashrc 等；
	// 若超时或失败（如用户 rc 阻塞），降级为纯 login shell。
	envMap := probeUnixShellEnv(shell, []string{"-l", "-i"}, 3*time.Second)
	if len(envMap) == 0 {
		envMap = probeUnixShellEnv(shell, []string{"-l"}, 2*time.Second)
	}

	if len(envMap) > 0 {
		unixShellEnvCache = envMap
		unixShellEnvExpires = time.Now().Add(localEnvCacheTTL)
		return envMap
	}
	return unixShellEnvCache
}

func probeUnixShellEnv(shell string, flags []string, timeout time.Duration) map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	script := "printf '" + localEnvSentinelBegin + "\\0'; env -0; printf '" + localEnvSentinelEnd + "\\0'"
	args := make([]string, 0, len(flags)+2)
	args = append(args, flags...)
	args = append(args, "-c", script)

	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return nil
	}
	return parseNullSeparatedEnv(out)
}

func parseNullSeparatedEnv(raw []byte) map[string]string {
	beginMarker := []byte(localEnvSentinelBegin + "\x00")
	endMarker := []byte(localEnvSentinelEnd + "\x00")

	start := bytes.Index(raw, beginMarker)
	if start < 0 {
		return nil
	}
	body := raw[start+len(beginMarker):]
	end := bytes.Index(body, endMarker)
	if end >= 0 {
		body = body[:end]
	}

	entries := bytes.Split(body, []byte{0})
	res := make(map[string]string, len(entries))
	for _, entry := range entries {
		if len(entry) == 0 {
			continue
		}
		idx := bytes.IndexByte(entry, '=')
		if idx <= 0 {
			continue
		}
		key := string(entry[:idx])
		val := string(entry[idx+1:])
		res[key] = val
	}
	return res
}
