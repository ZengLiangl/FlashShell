package machine

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"

	"FlashDock/define"
)

const (
	nginxCertConfigReadLimit   = 3 * 1024 * 1024
	nginxCertCertReadLimit     = 1024 * 1024
	nginxCertRenewalReadLimit  = 64 * 1024
	nginxCertMaxRenewalConfigs = 500
	nginxCertReadOutputLimit   = 4 * 1024 * 1024
	nginxCertConfigOutputLimit = 4 * 1024 * 1024
)

// NginxCertScanResult 一次成功扫描的结果（公开证书元数据）。
type NginxCertScanResult struct {
	Certificates []define.NginxCertItem
	ServerTime   int64
	Truncated    bool
}

// nginxCertConfigRef 解析 nginx -T 后的一张证书引用（可能对应多个 server/配置文件）。
type nginxCertConfigRef struct {
	RawPath     string
	LogicalPath string
	Dynamic     bool
	Unresolved  bool
	KeyPath     string
	ConfigFiles []string
	ServerNames []string
}

// nginxCertFileRecord 扫描脚本输出的单个文件记录。
type nginxCertFileRecord struct {
	Kind      string
	Index     int
	Meta      map[string]string
	Path      string
	Canonical string
	Error     string
	Truncated bool
	Data      []byte
}

type nginxCertServerBlock struct {
	certs       []nginxCertServerCert
	keys        []string
	serverNames []string
}

type nginxCertServerCert struct {
	args       []string
	configFile string
}

// nginxCertConfigParser 轻量 Nginx 配置词法/结构扫描器。
// 只关心 server 块直接层级的 server_name / ssl_certificate / ssl_certificate_key，
// 不解析 location 级证书，也不执行配置中的任何文本。
type nginxCertConfigParser struct {
	prefix   string
	confPath string

	stack         []string
	words         []string
	word          []rune
	inWord        bool
	inSingle      bool
	inDouble      bool
	escaped       bool
	inComment     bool
	currentFile   string
	currentServer *nginxCertServerBlock
	serverDepth   int
	refs          []*nginxCertConfigRef
	refIndex      map[string]*nginxCertConfigRef
	truncated     bool
}

func newNginxCertConfigParser(prefix, confPath string) *nginxCertConfigParser {
	return &nginxCertConfigParser{
		prefix:   prefix,
		confPath: confPath,
		refIndex: make(map[string]*nginxCertConfigRef),
	}
}

func (p *nginxCertConfigParser) feed(text string) {
	for _, r := range text {
		if p.inComment {
			if r == '\n' {
				p.inComment = false
				p.flushWord()
			}
			continue
		}
		if p.escaped {
			p.word = append(p.word, r)
			p.inWord = true
			p.escaped = false
			continue
		}
		if p.inSingle {
			if r == '\\' {
				p.escaped = true
			} else if r == '\'' {
				p.inSingle = false
			} else {
				p.word = append(p.word, r)
			}
			p.inWord = true
			continue
		}
		if p.inDouble {
			if r == '\\' {
				p.escaped = true
			} else if r == '"' {
				p.inDouble = false
			} else {
				p.word = append(p.word, r)
			}
			p.inWord = true
			continue
		}
		switch r {
		case '#':
			p.inComment = true
		case '\'', '"':
			p.inWord = true
			if r == '\'' {
				p.inSingle = true
			} else {
				p.inDouble = true
			}
		case '\\':
			p.escaped = true
			p.inWord = true
		case ' ', '\t', '\r', '\n':
			p.flushWord()
		case ';':
			p.flushWord()
			p.handleDirective()
			p.words = nil
		case '{':
			p.flushWord()
			p.handleBlockStart()
			p.words = nil
		case '}':
			p.flushWord()
			p.words = nil
			p.handleBlockEnd()
		default:
			p.word = append(p.word, r)
			p.inWord = true
		}
	}
}

func (p *nginxCertConfigParser) flushWord() {
	if !p.inWord {
		return
	}
	p.words = append(p.words, string(p.word))
	p.word = p.word[:0]
	p.inWord = false
}

func (p *nginxCertConfigParser) handleBlockStart() {
	if len(p.words) == 0 {
		p.stack = append(p.stack, "")
		return
	}
	blockName := p.words[0]
	p.stack = append(p.stack, blockName)
	if p.currentServer == nil && blockName == "server" {
		p.currentServer = &nginxCertServerBlock{}
		p.serverDepth = len(p.stack)
	}
}

func (p *nginxCertConfigParser) handleBlockEnd() {
	if p.currentServer != nil && len(p.stack) == p.serverDepth {
		p.finishServer()
		p.currentServer = nil
		p.serverDepth = 0
	}
	if len(p.stack) > 0 {
		p.stack = p.stack[:len(p.stack)-1]
	}
}

func (p *nginxCertConfigParser) handleDirective() {
	if len(p.words) == 0 || p.currentServer == nil || len(p.stack) != p.serverDepth {
		return
	}
	name := p.words[0]
	args := p.words[1:]
	switch name {
	case "server_name":
		for _, arg := range args {
			arg = strings.TrimSpace(arg)
			if arg != "" {
				p.currentServer.serverNames = append(p.currentServer.serverNames, arg)
			}
		}
	case "ssl_certificate":
		for _, arg := range args {
			arg = strings.TrimSpace(arg)
			if arg == "" {
				continue
			}
			p.currentServer.certs = append(p.currentServer.certs, nginxCertServerCert{
				args:       []string{arg},
				configFile: p.currentFile,
			})
		}
	case "ssl_certificate_key":
		for _, arg := range args {
			arg = strings.TrimSpace(arg)
			if arg != "" {
				p.currentServer.keys = append(p.currentServer.keys, arg)
			}
		}
	}
}

func (p *nginxCertConfigParser) finishServer() {
	if p.currentServer == nil {
		return
	}
	serverNames := dedupeNginxCertStrings(p.currentServer.serverNames)
	keyIndex := 0
	for _, cert := range p.currentServer.certs {
		for _, arg := range cert.args {
			keyRaw := ""
			if keyIndex < len(p.currentServer.keys) {
				keyRaw = p.currentServer.keys[keyIndex]
			}
			keyIndex++
			ref := p.makeRef(arg, cert.configFile, serverNames)
			ref.KeyPath = p.resolveKeyPath(keyRaw)
			p.addRef(ref)
		}
	}
}

func (p *nginxCertConfigParser) makeRef(raw, configFile string, serverNames []string) *nginxCertConfigRef {
	ref := &nginxCertConfigRef{
		RawPath: raw,
	}
	if strings.Contains(raw, "$") {
		ref.Dynamic = true
		ref.LogicalPath = raw
	} else if strings.ContainsAny(raw, "\r\n\x00") {
		ref.Unresolved = true
		ref.LogicalPath = raw
	} else if strings.HasPrefix(raw, "/") {
		ref.LogicalPath = path.Clean(raw)
	} else {
		base := ""
		if p.prefix != "" && strings.HasPrefix(p.prefix, "/") {
			base = p.prefix
		} else if p.confPath != "" && strings.HasPrefix(p.confPath, "/") {
			base = path.Dir(p.confPath)
		}
		if base == "" {
			ref.Unresolved = true
			ref.LogicalPath = raw
		} else {
			ref.LogicalPath = path.Join(base, raw)
		}
	}
	if ref.LogicalPath == "" {
		ref.LogicalPath = raw
	}
	if configFile != "" {
		ref.ConfigFiles = []string{configFile}
	}
	if len(serverNames) > 0 {
		ref.ServerNames = append(ref.ServerNames, serverNames...)
	}
	return ref
}

func (p *nginxCertConfigParser) resolveKeyPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "$") || strings.ContainsAny(raw, "\r\n\x00") {
		return raw
	}
	if strings.HasPrefix(raw, "/") {
		return path.Clean(raw)
	}
	if p.prefix != "" && strings.HasPrefix(p.prefix, "/") {
		return path.Join(p.prefix, raw)
	}
	if p.confPath != "" && strings.HasPrefix(p.confPath, "/") {
		return path.Join(path.Dir(p.confPath), raw)
	}
	return raw
}

func (p *nginxCertConfigParser) addRef(ref *nginxCertConfigRef) {
	if ref == nil {
		return
	}
	key := "abs:" + ref.LogicalPath
	if ref.Dynamic {
		key = "dyn:" + ref.RawPath
	} else if ref.Unresolved {
		key = "unres:" + ref.RawPath
	}
	if existing, ok := p.refIndex[key]; ok {
		existing.ConfigFiles = dedupeNginxCertStrings(append(existing.ConfigFiles, ref.ConfigFiles...))
		existing.ServerNames = dedupeNginxCertStrings(append(existing.ServerNames, ref.ServerNames...))
		if existing.KeyPath == "" {
			existing.KeyPath = ref.KeyPath
		}
		return
	}
	if len(p.refs) >= define.NginxCertMaxCertificates {
		p.truncated = true
		return
	}
	p.refs = append(p.refs, ref)
	p.refIndex[key] = ref
}

func dedupeNginxCertStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func matchNginxCertConfigFileMarker(line string) (string, bool) {
	const prefix = "# configuration file "
	if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, ":") {
		return "", false
	}
	p := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, prefix), ":"))
	return p, p != ""
}

// ParseNginxCertConfig 解析 nginx -T 的合并输出。
// 返回证书引用（按首次出现顺序）、是否因超过 500 条截断。
func ParseNginxCertConfig(configText, prefix, confPath string) ([]*nginxCertConfigRef, bool) {
	parser := newNginxCertConfigParser(prefix, confPath)
	normalized := strings.ReplaceAll(configText, "\r\n", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if file, ok := matchNginxCertConfigFileMarker(trimmed); ok {
			parser.currentFile = file
			// Nginx 的配置文件分界注释不是配置正文；不喂给词法器。
			continue
		}
		// nginx -T 会把 [warn] / syntax is ok 等诊断信息混入 stdout/stderr；它们不是配置指令。
		if strings.HasPrefix(trimmed, "nginx: ") {
			continue
		}
		parser.feed(line + "\n")
	}
	parser.flushWord()
	return parser.refs, parser.truncated
}

// ScanNginxCerts 读取 Nginx 生效配置、证书与 certbot lineage，并生成证书快照条目。
// 调用方负责整体超时 context；本函数不创建后台任务。
func ScanNginxCerts(ctx context.Context, runner RemoteRunner, probe *NginxCertProbeInfo, previous []define.NginxCertItem, renewBeforeDays int) (*NginxCertScanResult, error) {
	if runner == nil || probe == nil {
		return nil, define.NewNginxCertError(define.NginxCertErrProbe, "扫描参数无效")
	}
	if probe.Capability.State != define.NginxCertCapabilityPresent {
		return nil, define.NewNginxCertError(define.NginxCertErrAbsent, "未检测到 Nginx")
	}
	if !IsValidNginxCertBinaryPath(probe.Capability.Binary) {
		return nil, define.NewNginxCertError(define.NginxCertErrProbe, "未找到可用的 Nginx 可执行文件，无法读取配置")
	}
	if renewBeforeDays <= 0 {
		renewBeforeDays = define.NginxCertRenewBeforeDays
	}
	if !IsValidNginxCertPrivilege(probe.Capability.Privilege) {
		return nil, define.NewNginxCertError(define.NginxCertErrProbe, "无法确认远端执行权限")
	}

	configScript := buildNginxCertScanConfigScript(probe.Capability.Binary, probe.Capability.Privilege)
	configOut, _, configOutTruncated, err := runner.Run(ctx, configScript, nginxCertConfigOutputLimit)
	if err != nil {
		return nil, wrapNginxCertRemoteError(err, "读取 Nginx 配置失败")
	}
	configRecords, configScalars, configProtocolTruncated, _, parseErr := parseNginxCertFileProtocol(
		configOut,
		"__FS_NGINX_SCAN_BEGIN__",
		"__FS_NGINX_SCAN_END__",
	)
	if parseErr != nil {
		return nil, define.NewNginxCertError(define.NginxCertErrProbe, parseErr.Error())
	}
	configRC, _ := strconv.Atoi(strings.TrimSpace(configScalars["config_rc"]))
	var configRecord *nginxCertFileRecord
	for i := range configRecords {
		if configRecords[i].Kind == "config" {
			configRecord = &configRecords[i]
			break
		}
	}
	if configRecord == nil {
		if configProtocolTruncated || configOutTruncated {
			return nil, define.NewNginxCertError(define.NginxCertErrConfigTooLarge, "Nginx 配置输出过大，扫描已中止")
		}
		return nil, define.NewNginxCertError(define.NginxCertErrProbe, "读取 Nginx 配置失败")
	}
	if configRecord.Error != "" {
		return nil, define.NewNginxCertError(define.NginxCertErrDumpDenied, "无法读取 Nginx 生效配置，请确认 Nginx 可执行且当前用户有读取权限")
	}
	configText := string(configRecord.Data)
	if configRC != 0 {
		if isNginxCertPermissionFailure(configText) {
			return nil, define.NewNginxCertError(define.NginxCertErrDumpDenied, "无法读取 Nginx 配置或证书，请使用 root 或配置免密 sudo")
		}
		return nil, define.NewNginxCertError(define.NginxCertErrConfigInvalid, "nginx -T 配置测试失败: "+truncateNginxCertTail(configText, 1024))
	}
	if configRecord.Truncated || configRecord.Meta["truncated"] == "1" {
		return nil, define.NewNginxCertError(define.NginxCertErrConfigTooLarge, "Nginx 配置超过 3 MiB 上限，扫描已中止")
	}

	serverTime := parseInt64NginxCert(configScalars["server_time"])
	if serverTime <= 0 {
		serverTime = probe.Capability.ServerTime
	}

	refs, refsTruncated := ParseNginxCertConfig(configText, probe.Prefix, probe.ConfPath)
	scanTruncated := refsTruncated

	// 解析 renewal 配置（只读）；无 certbot 时完全跳过。
	lineageCandidates := make([]NginxCertCertbotLineage, 0)
	lineagePaths := make([]string, 0)
	lineageCleaned := make([]NginxCertCertbotLineage, 0)
	if probe.Capability.HasCertbot && IsValidNginxCertBinaryPath(probe.CertbotPath) {
		seenRenewal := make(map[string]struct{})
		for _, rec := range configRecords {
			if rec.Kind != "renewal" || rec.Error != "" || rec.Truncated {
				continue
			}
			lineageName := strings.TrimSuffix(path.Base(rec.Path), ".conf")
			if !IsValidNginxCertLineageName(lineageName) {
				continue
			}
			if _, ok := seenRenewal[lineageName]; ok {
				continue
			}
			seenRenewal[lineageName] = struct{}{}
			lineage, ok := ParseCertbotRenewalConfig(lineageName, rec.Data)
			if !ok {
				continue
			}
			lineageCandidates = append(lineageCandidates, lineage)
			for _, p := range []string{lineage.Fullchain, lineage.Cert} {
				if p == "" || strings.ContainsAny(p, "\r\n\x00") {
					continue
				}
				lineagePaths = append(lineagePaths, p)
			}
		}
		sort.Slice(lineageCandidates, func(i, j int) bool { return lineageCandidates[i].Name < lineageCandidates[j].Name })
	}

	// 准备批量读取：literal 证书路径 + renewal 路径（仅用于 canonical 解析）。
	literalRefs := make([]*nginxCertConfigRef, 0, len(refs))
	certReadPaths := make([]string, 0, len(refs))
	refPathSeen := make(map[string]struct{})
	for _, ref := range refs {
		if ref.Dynamic || ref.Unresolved {
			continue
		}
		if strings.ContainsAny(ref.LogicalPath, "\r\n\x00") {
			ref.Unresolved = true
			continue
		}
		literalRefs = append(literalRefs, ref)
		certReadPaths = append(certReadPaths, ref.LogicalPath)
	}
	refPaths := make([]string, 0, len(lineagePaths))
	for _, p := range lineagePaths {
		if _, ok := refPathSeen[p]; ok {
			continue
		}
		refPathSeen[p] = struct{}{}
		refPaths = append(refPaths, p)
	}

	readScript := buildNginxCertScanReadScript(certReadPaths, refPaths, probe.Capability.Privilege == "sudo")
	readOut, _, readOutTruncated, err := runner.Run(ctx, readScript, nginxCertReadOutputLimit)
	if err != nil {
		return nil, wrapNginxCertRemoteError(err, "读取 Nginx 证书失败")
	}
	readRecords, _, readProtocolTruncated, _, parseErr := parseNginxCertFileProtocol(
		readOut,
		"__FS_NGINX_READ_BEGIN__",
		"__FS_NGINX_READ_END__",
	)
	if parseErr != nil {
		return nil, define.NewNginxCertError(define.NginxCertErrProbe, parseErr.Error())
	}
	if readOutTruncated || readProtocolTruncated {
		scanTruncated = true
	}

	certRecords := make(map[int]*nginxCertFileRecord)
	refCanonical := make(map[string]string)
	for i := range readRecords {
		rec := &readRecords[i]
		switch rec.Kind {
		case "cert":
			certRecords[rec.Index] = rec
		case "ref":
			if rec.Index >= 0 && rec.Index < len(refPaths) {
				refCanonical[refPaths[rec.Index]] = normalizeNginxCertPath(rec.Canonical)
			}
		}
	}
	for i := range lineageCandidates {
		lineageCandidates[i].CanonicalFullchain = refCanonical[lineageCandidates[i].Fullchain]
		lineageCandidates[i].CanonicalCert = refCanonical[lineageCandidates[i].Cert]
	}
	lineageCleaned = lineageCandidates

	// 建立去重条目：动态/未解析路径各自一项；literal 路径按 canonical 合并。
	type certGroup struct {
		refs      []*nginxCertConfigRef
		readIndex int
	}
	groupByCanonical := make(map[string]*certGroup)
	type orderedItem struct {
		group *certGroup
		ref   *nginxCertConfigRef
	}
	ordered := make([]orderedItem, 0, len(refs))
	refToReadIndex := make(map[*nginxCertConfigRef]int, len(literalRefs))
	for i, ref := range literalRefs {
		refToReadIndex[ref] = i
	}
	for _, ref := range refs {
		if ref.Dynamic || ref.Unresolved {
			ordered = append(ordered, orderedItem{ref: ref})
			continue
		}
		readIdx, ok := refToReadIndex[ref]
		if !ok {
			ordered = append(ordered, orderedItem{ref: ref})
			continue
		}
		canonical := ""
		if rec := certRecords[readIdx]; rec != nil {
			canonical = normalizeNginxCertPath(rec.Canonical)
			if canonical == "" {
				canonical = normalizeNginxCertPath(ref.LogicalPath)
			}
		} else {
			canonical = normalizeNginxCertPath(ref.LogicalPath)
		}
		if existing, ok := groupByCanonical[canonical]; ok {
			existing.refs = append(existing.refs, ref)
			continue
		}
		group := &certGroup{refs: []*nginxCertConfigRef{ref}, readIndex: readIdx}
		groupByCanonical[canonical] = group
		ordered = append(ordered, orderedItem{group: group})
	}

	previousByID := make(map[string]define.NginxCertItem, len(previous))
	for _, item := range previous {
		if item.ID != "" {
			previousByID[item.ID] = item
		}
	}

	items := make([]define.NginxCertItem, 0, len(ordered))
	for _, entry := range ordered {
		var item define.NginxCertItem
		var matchCandidates []string
		if entry.ref != nil {
			ref := entry.ref
			item = define.NginxCertItem{
				ID:          NginxCertID(ref.LogicalPath),
				CertPath:    ref.LogicalPath,
				KeyPath:     ref.KeyPath,
				Domains:     []string{},
				ServerNames: dedupeNginxCertStrings(ref.ServerNames),
				ConfigFiles: dedupeNginxCertStrings(ref.ConfigFiles),
			}
			switch {
			case ref.Dynamic:
				item.State = define.NginxCertStateDynamicPath
				item.Reason = "证书路径包含变量，无法静态解析"
			case ref.Unresolved:
				item.State = define.NginxCertStateUnresolved
				item.Reason = "证书路径无法解析为绝对路径"
			}
		} else if entry.group != nil {
			group := entry.group
			primary := group.refs[0]
			item = define.NginxCertItem{
				ID:          NginxCertID(primary.LogicalPath),
				CertPath:    primary.LogicalPath,
				KeyPath:     primary.KeyPath,
				Domains:     []string{},
				ServerNames: []string{},
				ConfigFiles: []string{},
			}
			for _, ref := range group.refs {
				if item.KeyPath == "" {
					item.KeyPath = ref.KeyPath
				}
				item.ServerNames = dedupeNginxCertStrings(append(item.ServerNames, ref.ServerNames...))
				item.ConfigFiles = dedupeNginxCertStrings(append(item.ConfigFiles, ref.ConfigFiles...))
				matchCandidates = append(matchCandidates, ref.LogicalPath)
			}
			rec := certRecords[group.readIndex]
			canonical := ""
			if rec != nil {
				canonical = normalizeNginxCertPath(rec.Canonical)
			}
			if canonical == "" {
				canonical = normalizeNginxCertPath(primary.LogicalPath)
			}
			if canonical != "" {
				matchCandidates = append(matchCandidates, canonical)
			}
			readable := false
			if rec == nil {
				item.State = define.NginxCertStateUnreadable
				item.Reason = "扫描输出已截断，未能读取证书"
			} else if rec.Error != "" {
				item.State = define.NginxCertStateUnreadable
				item.Reason = "证书文件不可读或不存在"
			} else if rec.Truncated {
				item.State = define.NginxCertStateUnreadable
				item.Reason = "证书文件超过 1 MiB 上限"
			} else if len(rec.Data) == 0 {
				item.State = define.NginxCertStateUnreadable
				item.Reason = "证书文件为空"
			} else if parsed, err := ParseNginxCertLeafPEM(rec.Data); err != nil {
				item.State = define.NginxCertStateUnreadable
				item.Reason = "证书无法解析: " + err.Error()
			} else {
				readable = true
				item.Domains = parsed.Domains
				item.Issuer = parsed.Issuer
				item.Serial = parsed.Serial
				item.Fingerprint = parsed.Fingerprint
				item.NotBefore = parsed.NotBefore
				item.NotAfter = parsed.NotAfter
				item.State = define.NginxCertStateValid
				ApplyNginxCertLifetime(&item, serverTime, renewBeforeDays)
			}
			if readable {
				if matched, ok := MatchCertbotLineage(matchCandidates, lineageCleaned); ok {
					item.Backend = define.NginxCertBackendCertbot
					item.Lineage = matched.Name
					if IsValidNginxCertLineageName(matched.Name) {
						item.Renewable = true
						item.Reason = ""
					}
				}
			}
			if item.Backend == "" {
				switch {
				case !probe.Capability.HasCertbot:
					if item.Reason == "" {
						item.Reason = "未安装 certbot，仅支持查看"
					}
				case len(lineageCleaned) == 0:
					if item.Reason == "" {
						item.Reason = "未发现 certbot renewal 配置，仅支持查看"
					}
				default:
					if item.Reason == "" {
						item.Reason = "未识别为 certbot 管理的证书"
					}
				}
			} else if !item.Renewable && item.Reason == "" {
				item.Reason = "证书不可读取，无法安全续期"
			}
		}
		if item.ID == "" {
			continue
		}
		if prev, ok := previousByID[item.ID]; ok {
			item.LastAttemptAt = prev.LastAttemptAt
			item.LastAttemptError = prev.LastAttemptError
		}
		item.CoolingDown = NginxCertCoolingDown(item.LastAttemptAt, item.LastAttemptError, serverTime)
		items = append(items, item)
	}

	// 对非 certbot 管理的证书，计算能否通过 certbot 重新签发并接管。
	keyPathUsage := make(map[string]int)
	for _, item := range items {
		if item.KeyPath != "" {
			keyPathUsage[path.Clean(item.KeyPath)]++
		}
	}
	for i := range items {
		item := &items[i]
		if item.Renewable {
			item.CanIssue = false
			item.IssueReason = ""
			continue
		}
		if item.Backend != "" {
			item.CanIssue = false
			item.IssueReason = "证书已由 certbot 管理，但当前无法安全续期"
			continue
		}
		if !isReadableNginxCertItemState(item.State) {
			item.CanIssue = false
			item.IssueReason = item.Reason
			continue
		}
		canIssue, reason := CanIssueNginxCert(*item, probe, keyPathUsage)
		item.CanIssue = canIssue
		item.IssueReason = reason
		if canIssue {
			item.Reason = "当前证书不是 certbot 管理的；可重新签发并接管"
		} else if probe.Capability.HasCertbot && reason != "" {
			item.Reason = "当前证书不是 certbot 管理的；" + reason
		}
	}

	return &NginxCertScanResult{
		Certificates: items,
		ServerTime:   serverTime,
		Truncated:    scanTruncated,
	}, nil
}

func parseInt64NginxCert(raw string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// IsValidNginxCertPrivilege 校验探测到的权限类别。
func IsValidNginxCertPrivilege(privilege string) bool {
	switch privilege {
	case "root", "sudo", "user":
		return true
	default:
		return false
	}
}

func wrapNginxCertRemoteError(err error, prefix string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return define.NewNginxCertError(define.NginxCertErrProbe, prefix+"（操作超时或已取消）")
	}
	return define.NewNginxCertError(define.NginxCertErrSSHConnect, prefix+": "+err.Error())
}

func isNginxCertPermissionFailure(output string) bool {
	lower := strings.ToLower(output)
	needles := []string{
		"permission denied",
		"operation not permitted",
		"sudo: a password is required",
		"password is required",
		"not allowed to execute",
		"no tty present",
		"could not open",
		"failed to open",
	}
	for _, needle := range needles {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func truncateNginxCertTail(text string, limit int) string {
	if limit <= 0 || len(text) <= limit {
		return strings.TrimSpace(text)
	}
	return "…" + strings.ToValidUTF8(text[len(text)-limit:], "")
}

// ---------------- 扫描脚本 ----------------

const nginxCertShellFileHelpers = `
canon_of() {
  p=$1
  canonical=$p
  c=""
  if command -v readlink >/dev/null 2>&1; then
    c=$(readlink -f -- "$p" 2>/dev/null)
  fi
  if [ -z "$c" ] && [ "$can_sudo" = "1" ]; then
    c=$(sudo -n readlink -f -- "$p" 2>/dev/null)
  fi
  [ -n "$c" ] && canonical=$c
}
emit_file() {
  kind=$1
  idx=$2
  p=$3
  limit=$4
  canon_of "$p"
  mode=""
  size=""
  if [ -r "$p" ]; then
    mode=cat
    size=$(wc -c < "$p" 2>/dev/null | tr -d ' ')
  elif [ "$can_sudo" = "1" ] && sudo -n test -r "$p" >/dev/null 2>&1; then
    mode=sudo
    size=$(sudo -n wc -c -- "$p" 2>/dev/null | awk '{print $1}')
  fi
  printf '__FS_NGINX_FILE__ %s %s\n' "$kind" "$idx"
  printf 'path=%s\n' "$p"
  printf 'canonical=%s\n' "$canonical"
  if [ -z "$mode" ] || [ -z "$size" ]; then
    printf 'size=0\n'
    printf 'data_size=0\n'
    printf 'truncated=0\n'
    printf 'error=unreadable\n'
    printf '__FS_NGINX_DATA__\n'
    printf '\n__FS_NGINX_FILE_END__\n'
    return
  fi
  case "$size" in ''|*[!0-9]*) size=0 ;; esac
  data_size=$size
  truncated=0
  if [ "$data_size" -gt "$limit" ]; then
    data_size=$limit
    truncated=1
  fi
  printf 'size=%s\n' "$size"
  printf 'data_size=%s\n' "$data_size"
  printf 'truncated=%s\n' "$truncated"
  printf 'error=\n'
  printf '__FS_NGINX_DATA__\n'
  if [ "$data_size" -gt 0 ]; then
    if [ "$mode" = "sudo" ]; then
      sudo -n head -c "$data_size" -- "$p" 2>/dev/null
    else
      head -c "$data_size" -- "$p" 2>/dev/null
    fi
  fi
  printf '\n__FS_NGINX_FILE_END__\n'
}
emit_ref() {
  kind=$1
  idx=$2
  p=$3
  canon_of "$p"
  printf '__FS_NGINX_FILE__ %s %s\n' "$kind" "$idx"
  printf 'path=%s\n' "$p"
  printf 'canonical=%s\n' "$canonical"
  printf 'size=0\n'
  printf 'data_size=0\n'
  printf 'truncated=0\n'
  printf 'error=\n'
  printf '__FS_NGINX_DATA__\n'
  printf '\n__FS_NGINX_FILE_END__\n'
}
`

func buildNginxCertScanConfigScript(binPath, privilege string) string {
	canSudo := "0"
	if privilege == "sudo" {
		canSudo = "1"
	}
	var b strings.Builder
	b.WriteString("set +e\n")
	b.WriteString("can_sudo=" + canSudo + "\n")
	b.WriteString("nginx_bin=" + ShellQuotePath(binPath) + "\n")
	b.WriteString(nginxCertShellFileHelpers)
	b.WriteString("tmp=$(mktemp 2>/dev/null)\n")
	b.WriteString("if [ -z \"$tmp\" ]; then\n")
	b.WriteString("  tmp=\"/tmp/.fs-nginx-cert.$$\"\n")
	b.WriteString("  umask 077\n")
	b.WriteString("  : > \"$tmp\" 2>/dev/null || tmp=\"\"\n")
	b.WriteString("fi\n")
	b.WriteString("echo __FS_NGINX_SCAN_BEGIN__\n")
	b.WriteString("server_time=$(date +%s 2>/dev/null)\n")
	b.WriteString("case \"$server_time\" in ''|*[!0-9]*) server_time=0 ;; esac\n")
	b.WriteString("printf 'server_time=%s\\n' \"$server_time\"\n")
	b.WriteString("cfg_rc=127\n")
	b.WriteString("if [ -n \"$tmp\" ]; then\n")
	if privilege == "root" {
		b.WriteString("  \"$nginx_bin\" -T > \"$tmp\" 2>&1\n")
		b.WriteString("  cfg_rc=$?\n")
	} else {
		b.WriteString("  \"$nginx_bin\" -T > \"$tmp\" 2>&1\n")
		b.WriteString("  cfg_rc=$?\n")
		if canSudo == "1" {
			b.WriteString("  if [ \"$cfg_rc\" -ne 0 ] && grep -Eqi 'permission denied|operation not permitted|cannot open|failed to open|not readable' \"$tmp\" 2>/dev/null; then\n")
			b.WriteString("    sudo -n \"$nginx_bin\" -T > \"$tmp\" 2>&1\n")
			b.WriteString("    cfg_rc=$?\n")
			b.WriteString("  fi\n")
		}
	}
	b.WriteString("  printf 'config_rc=%s\\n' \"$cfg_rc\"\n")
	b.WriteString("  emit_file config 0 \"$tmp\" " + strconv.Itoa(nginxCertConfigReadLimit) + "\n")
	b.WriteString("  rm -f \"$tmp\"\n")
	b.WriteString("fi\n")
	b.WriteString("idx=0\n")
	b.WriteString("if [ -d /etc/letsencrypt/renewal ]; then\n")
	b.WriteString("  for f in /etc/letsencrypt/renewal/*.conf; do\n")
	b.WriteString("    [ -f \"$f\" ] || continue\n")
	b.WriteString("    emit_file renewal \"$idx\" \"$f\" " + strconv.Itoa(nginxCertRenewalReadLimit) + "\n")
	b.WriteString("    idx=$((idx+1))\n")
	b.WriteString("    [ \"$idx\" -ge " + strconv.Itoa(nginxCertMaxRenewalConfigs) + " ] && break\n")
	b.WriteString("  done\n")
	b.WriteString("fi\n")
	b.WriteString("echo __FS_NGINX_SCAN_END__\n")
	return b.String()
}

func buildNginxCertScanReadScript(certPaths, refPaths []string, canSudo bool) string {
	can := "0"
	if canSudo {
		can = "1"
	}
	var b strings.Builder
	b.WriteString("set +e\n")
	b.WriteString("can_sudo=" + can + "\n")
	b.WriteString(nginxCertShellFileHelpers)
	b.WriteString("echo __FS_NGINX_READ_BEGIN__\n")
	for i, p := range certPaths {
		b.WriteString("emit_file cert ")
		b.WriteString(strconv.Itoa(i))
		b.WriteString(" ")
		b.WriteString(ShellQuotePath(p))
		b.WriteString(" ")
		b.WriteString(strconv.Itoa(nginxCertCertReadLimit))
		b.WriteString("\n")
	}
	for i, p := range refPaths {
		b.WriteString("emit_ref ref ")
		b.WriteString(strconv.Itoa(i))
		b.WriteString(" ")
		b.WriteString(ShellQuotePath(p))
		b.WriteString("\n")
	}
	b.WriteString("echo __FS_NGINX_READ_END__\n")
	return b.String()
}

// parseNginxCertFileProtocol 解析扫描脚本的 "__FS_NGINX_FILE__" 记录协议。
// 支持输出在任意位置被总字节上限截断：此时返回已完整解析的记录、truncated=true。
func parseNginxCertFileProtocol(data []byte, startMarker, endMarker string) (records []nginxCertFileRecord, scalars map[string]string, protocolTruncated bool, outputTruncated bool, err error) {
	reader := bufio.NewReaderSize(bytes.NewReader(data), 64*1024)
	scalars = make(map[string]string)
	sawStart := false
	finished := false
	truncated := false
	for {
		line, readErr := reader.ReadString('\n')
		if len(line) == 0 && readErr != nil {
			break
		}
		line = strings.TrimRight(line, "\r\n")
		if !sawStart {
			if line == startMarker {
				sawStart = true
			}
			if readErr != nil {
				break
			}
			continue
		}
		if line == endMarker {
			finished = true
			break
		}
		if strings.HasPrefix(line, "__FS_NGINX_FILE__ ") {
			fields := strings.Fields(line)
			if len(fields) != 3 {
				truncated = true
				break
			}
			idx, convErr := strconv.Atoi(fields[2])
			if convErr != nil {
				truncated = true
				break
			}
			rec := nginxCertFileRecord{
				Kind:  fields[1],
				Index: idx,
				Meta:  make(map[string]string),
			}
			metaOK := true
			for {
				metaLine, metaErr := reader.ReadString('\n')
				if len(metaLine) == 0 && metaErr != nil {
					metaOK = false
					break
				}
				metaLine = strings.TrimRight(metaLine, "\r\n")
				if metaLine == "__FS_NGINX_DATA__" {
					break
				}
				if k, v, ok := strings.Cut(metaLine, "="); ok {
					rec.Meta[strings.TrimSpace(k)] = v
				}
				if metaErr != nil {
					metaOK = false
					break
				}
			}
			if !metaOK {
				truncated = true
				break
			}
			dataSize, _ := strconv.Atoi(strings.TrimSpace(rec.Meta["data_size"]))
			if dataSize < 0 {
				dataSize = 0
			}
			// 防止异常元数据导致超大分配；总输出本身受 runner 上限约束。
			if dataSize > len(data) {
				truncated = true
				break
			}
			buf := make([]byte, dataSize)
			if _, rerr := io.ReadFull(reader, buf); rerr != nil {
				truncated = true
				break
			}
			// 记录数据后脚本固定输出一个换行再输出 END 标记。
			if _, rerr := reader.ReadString('\n'); rerr != nil {
				truncated = true
				break
			}
			endLine, rerr := reader.ReadString('\n')
			endLine = strings.TrimRight(endLine, "\r\n")
			if rerr != nil || endLine != "__FS_NGINX_FILE_END__" {
				truncated = true
				break
			}
			rec.Path = rec.Meta["path"]
			rec.Canonical = rec.Meta["canonical"]
			rec.Error = rec.Meta["error"]
			rec.Truncated = rec.Meta["truncated"] == "1"
			rec.Data = buf
			records = append(records, rec)
			if readErr != nil {
				// ReadString 在最后一行无换行时也可能带 EOF；继续尝试下一条即可。
			}
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			scalars[strings.TrimSpace(k)] = v
		}
		if readErr != nil {
			break
		}
	}
	if !sawStart {
		return nil, nil, false, false, fmt.Errorf("扫描输出缺少开始标记")
	}
	protocolTruncated = !finished || truncated
	// 本解析器的 outputTruncated 与 protocolTruncated 语义一致；保留两个返回值便于调用方区分
	// “记录协议不完整”和未来可能的“调用方做了额外截断”。
	return records, scalars, protocolTruncated, protocolTruncated, nil
}
