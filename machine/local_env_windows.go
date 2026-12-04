//go:build windows

package machine

import (
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	winMachineEnvRegPath = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
	winUserEnvRegPath    = `Environment`
)

// buildLocalCommandEnv 构建 Windows 本地命令执行环境变量：
// 从注册表读取最新的系统环境变量（HKLM）与用户环境变量（HKCU），合并到当前进程环境中，
// 避免在修改系统/用户环境变量后必须重启应用才能生效。
func buildLocalCommandEnv() []string {
	envMap, origKey := envSliceToCaseInsensitiveMap(os.Environ())

	machineEnv := readWindowsRegistryEnv(registry.LOCAL_MACHINE, winMachineEnvRegPath)
	userEnv := readWindowsRegistryEnv(registry.CURRENT_USER, winUserEnvRegPath)

	var machinePath, userPath string
	for k, v := range machineEnv {
		upper := strings.ToUpper(k)
		if upper == "PATH" {
			machinePath = v
			continue
		}
		envMap[upper] = v
		origKey[upper] = k
	}
	for k, v := range userEnv {
		upper := strings.ToUpper(k)
		if upper == "PATH" {
			userPath = v
			continue
		}
		envMap[upper] = v
		origKey[upper] = k
	}

	if mergedPath := joinWindowsPaths(machinePath, userPath); mergedPath != "" {
		envMap["PATH"] = mergedPath
		if _, ok := origKey["PATH"]; !ok {
			origKey["PATH"] = "Path"
		}
	}

	// 先按最新合并后的变量表展开 %VAR%（例如 Path 中引用了刚更新的 %JAVA_HOME%\bin），
	// 剩余未命中的系统占位符再交由 Windows ExpandString 兜底。
	for upper, val := range envMap {
		if strings.Contains(val, "%") {
			expanded := expandWindowsEnvVars(val, envMap)
			if strings.Contains(expanded, "%") {
				if sysExpanded, err := registry.ExpandString(expanded); err == nil {
					expanded = sysExpanded
				}
			}
			envMap[upper] = expanded
		}
	}

	setEnvCI(envMap, origKey, "TERM", "xterm-256color")
	setEnvCI(envMap, origKey, "COLORTERM", "truecolor")
	setEnvCI(envMap, origKey, "FORCE_COLOR", "1")
	setEnvCI(envMap, origKey, "CLICOLOR", "1")
	setEnvCI(envMap, origKey, "CLICOLOR_FORCE", "1")

	out := make([]string, 0, len(envMap))
	for upper, val := range envMap {
		name := origKey[upper]
		if name == "" {
			name = upper
		}
		out = append(out, name+"="+val)
	}
	return out
}

func envSliceToCaseInsensitiveMap(pairs []string) (map[string]string, map[string]string) {
	vals := make(map[string]string, len(pairs))
	orig := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		idx := strings.IndexByte(pair, '=')
		if idx <= 0 {
			continue
		}
		key := pair[:idx]
		upper := strings.ToUpper(key)
		vals[upper] = pair[idx+1:]
		orig[upper] = key
	}
	return vals, orig
}

func setEnvCI(vals, orig map[string]string, key, val string) {
	upper := strings.ToUpper(key)
	vals[upper] = val
	if _, ok := orig[upper]; !ok {
		orig[upper] = key
	}
}

func readWindowsRegistryEnv(root registry.Key, subPath string) map[string]string {
	key, err := registry.OpenKey(root, subPath, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()

	names, err := key.ReadValueNames(0)
	if err != nil {
		return nil
	}

	res := make(map[string]string, len(names))
	for _, name := range names {
		val, _, err := key.GetStringValue(name)
		if err != nil {
			continue
		}
		res[name] = val
	}
	return res
}

func joinWindowsPaths(machinePath, userPath string) string {
	seen := make(map[string]struct{})
	parts := make([]string, 0)
	add := func(raw string) {
		for _, item := range strings.Split(raw, ";") {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			key := strings.ToLower(trimmed)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			parts = append(parts, trimmed)
		}
	}
	add(machinePath)
	add(userPath)
	return strings.Join(parts, ";")
}

func expandWindowsEnvVars(input string, envMap map[string]string) string {
	var b strings.Builder
	b.Grow(len(input))
	for i := 0; i < len(input); {
		if input[i] != '%' {
			b.WriteByte(input[i])
			i++
			continue
		}
		end := strings.IndexByte(input[i+1:], '%')
		if end <= 0 {
			b.WriteByte(input[i])
			i++
			continue
		}
		varName := input[i+1 : i+1+end]
		if val, ok := envMap[strings.ToUpper(varName)]; ok {
			b.WriteString(val)
		} else {
			b.WriteString(input[i : i+1+end+1])
		}
		i += end + 2
	}
	return b.String()
}
