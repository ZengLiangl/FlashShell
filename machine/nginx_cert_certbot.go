package machine

import (
	"strings"
)

// NginxCertCertbotLineage certbot renewal 配置中的一个 lineage（cert-name）。
type NginxCertCertbotLineage struct {
	Name               string
	SourcePath         string
	Cert               string
	Fullchain          string
	Privkey            string
	CanonicalCert      string
	CanonicalFullchain string
}

// ParseCertbotRenewalConfig 解析 /etc/letsencrypt/renewal/<name>.conf。
// 兼容 cert 路径在 [renewalparams] 之上（certbot 默认布局）或之内的写法。
func ParseCertbotRenewalConfig(lineageName string, content []byte) (NginxCertCertbotLineage, bool) {
	lineageName = strings.TrimSpace(lineageName)
	if !IsValidNginxCertLineageName(lineageName) {
		return NginxCertCertbotLineage{}, false
	}
	raw := strings.ReplaceAll(string(content), "\r\n", "\n")
	if strings.TrimSpace(raw) == "" {
		return NginxCertCertbotLineage{}, false
	}
	values := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:idx]))
		value := strings.TrimSpace(line[idx+1:])
		// 去掉行尾注释（仅在非引号值场景；certbot 路径几乎不会包含 #）。
		if hash := strings.Index(value, " #"); hash >= 0 {
			value = strings.TrimSpace(value[:hash])
		}
		value = strings.Trim(value, `"'`)
		switch key {
		case "cert", "fullchain", "privkey":
			if values[key] == "" && value != "" {
				values[key] = value
			}
		}
	}
	if values["cert"] == "" && values["fullchain"] == "" && values["privkey"] == "" {
		// 只要存在 renewal 配置（典型为 [renewalparams]）就允许按标准 live 布局兜底；
		// 完全没有 certbot 结构内容的文件不当作 lineage。
		if !strings.Contains(raw, "[renewalparams]") {
			return NginxCertCertbotLineage{}, false
		}
	}
	normalizeRemote := func(value string) string {
		value = strings.TrimSpace(value)
		if value == "" {
			return ""
		}
		if strings.HasPrefix(value, "/") {
			return normalizeNginxCertPath(value)
		}
		// renewal 配置里出现相对路径时，按默认配置目录解析，避免把相对路径当作绝对路径比较。
		return normalizeNginxCertPath("/etc/letsencrypt/" + value)
	}
	lineage := NginxCertCertbotLineage{
		Name:       lineageName,
		Cert:       normalizeRemote(values["cert"]),
		Fullchain:  normalizeRemote(values["fullchain"]),
		Privkey:    normalizeRemote(values["privkey"]),
		SourcePath: "/etc/letsencrypt/renewal/" + lineageName + ".conf",
	}
	// 兜底识别标准 /etc/letsencrypt/live/<name>/ 布局；仅在缺失字段时补齐。
	if lineage.Fullchain == "" {
		lineage.Fullchain = normalizeNginxCertPath("/etc/letsencrypt/live/" + lineageName + "/fullchain.pem")
	}
	if lineage.Cert == "" {
		lineage.Cert = normalizeNginxCertPath("/etc/letsencrypt/live/" + lineageName + "/cert.pem")
	}
	return lineage, true
}

func nginxCertPathSet(paths ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "/") {
			p = normalizeNginxCertPath(p)
		} else {
			p = normalizeNginxCertPath(p)
		}
		if p == "" || p == "." {
			continue
		}
		set[p] = struct{}{}
	}
	return set
}

func nginxCertLineageMatches(lineage *NginxCertCertbotLineage, cands map[string]struct{}) bool {
	if lineage == nil || len(cands) == 0 {
		return false
	}
	for _, p := range []string{lineage.Fullchain, lineage.CanonicalFullchain} {
		if p == "" {
			continue
		}
		if _, ok := cands[normalizeNginxCertPath(p)]; ok {
			return true
		}
	}
	return false
}

// MatchCertbotLineage 按路径精确匹配 lineage：优先 fullchain，再试 cert。
// candidates 是 Nginx 逻辑证书路径及 readlink -f 后的 canonical 路径。
// 绝不按域名猜测，避免同名域名的其它证书被误续期。
func MatchCertbotLineage(candidates []string, lineages []NginxCertCertbotLineage) (*NginxCertCertbotLineage, bool) {
	if len(candidates) == 0 || len(lineages) == 0 {
		return nil, false
	}
	cands := nginxCertPathSet(candidates...)
	for i := range lineages {
		if nginxCertLineageMatches(&lineages[i], cands) {
			return &lineages[i], true
		}
	}
	// 第二遍只在 cert 字段上匹配。
	for i := range lineages {
		lineage := &lineages[i]
		for _, p := range []string{lineage.Cert, lineage.CanonicalCert} {
			if p == "" {
				continue
			}
			if _, ok := cands[normalizeNginxCertPath(p)]; ok {
				return lineage, true
			}
		}
	}
	return nil, false
}

// ClassifyCertbotFailure 将 certbot 的失败输出归类为稳定错误码和可操作提示。
// 原始输出由调用方截取尾部展示；这里只返回简短 hint，避免把长输出写入缓存。
func ClassifyCertbotFailure(exitCode int, output string, timedOut bool) (code, hint string) {
	if timedOut {
		return "certbot_timeout", "certbot 执行超时，证书可能未更新或仅部分更新；请刷新清单以实际文件为准"
	}
	lower := strings.ToLower(output)
	switch {
	case strings.Contains(lower, "another instance of certbot is already running"),
		strings.Contains(lower, "certbot is already running"),
		strings.Contains(lower, "could not acquire lock"),
		strings.Contains(lower, "unable to lock"):
		return "certbot_locked", "主机上已有 certbot 进程在运行，请稍后重试"
	case strings.Contains(lower, "sudo: a password is required"),
		strings.Contains(lower, "password is required"),
		strings.Contains(lower, "permission denied"),
		strings.Contains(lower, "operation not permitted"),
		strings.Contains(lower, "not allowed to execute"):
		return "not_privileged", "续期需要 root 或免密 sudo 权限"
	case strings.Contains(lower, "too many certificates"),
		strings.Contains(lower, "ratelimited"),
		strings.Contains(lower, "rate limit"),
		strings.Contains(lower, "too many failed authorizations"),
		strings.Contains(lower, "duplicate certificate"):
		return "certbot_failed", "CA 返回频率限制或重复证书错误；请稍后重试，并避免频繁强制续期"
	case strings.Contains(lower, "some challenges have failed"),
		strings.Contains(lower, "challenge failed"),
		strings.Contains(lower, "invalid response"),
		strings.Contains(lower, "timeout during connect"):
		return "certbot_failed", "challenge 校验失败；请检查域名解析、80/443 可达性与 webroot/authenticator 配置"
	default:
		if exitCode != 0 {
			return "certbot_failed", "certbot 续期失败；请查看原始输出"
		}
		return "certbot_failed", "certbot 未返回成功状态"
	}
}
