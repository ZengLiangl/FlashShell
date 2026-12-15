package machine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"FlashDock/define"
)

// dockerContainerIDPattern 容器 ID 只能是十六进制（完整或截断）；名称/镜像等一律不进命令拼接。
var dockerContainerIDPattern = regexp.MustCompile(`^[a-fA-F0-9]{12,64}$`)

// dockerActionArgs 动作白名单：前端只能传这些动作名，后端映射为固定子命令。
var dockerActionArgs = map[string]string{
	"start":   "start",
	"stop":    "stop",
	"restart": "restart",
	"pause":   "pause",
	"unpause": "unpause",
	"remove":  "rm",
}

// DockerActionTimeout 变更动作的硬超时。
const DockerActionTimeout = 30 * time.Second

// DockerExecCommand 构造进入容器的命令（容器 ID 已校验，无注入风险）。
func DockerExecCommand(containerID string) string {
	return "docker exec -it " + containerID + " sh -c 'if command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi'"
}

// IsDockerContainerID 校验容器 ID 形态。
func IsDockerContainerID(id string) bool {
	return dockerContainerIDPattern.MatchString(strings.TrimSpace(id))
}

const dockerProbeScript = `set +e
if ! command -v docker >/dev/null 2>&1; then
  echo __STATE__
  echo NO_DOCKER
  echo __TIME__
  date +%s
  exit 0
fi
echo __VER__
docker version --format '{{.Server.Version}}' 2>&1
rc=$?
echo __RC__
echo $rc
if [ $rc -ne 0 ]; then
  echo __STATE__
  echo DAEMON_ERR
else
  echo __STATE__
  echo OK
  echo __IDS__
  docker ps -a --no-trunc --format '{{.ID}}' 2>&1
fi
echo __TIME__
date +%s
`

const dockerStatsFmt = "{{.ID}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}"

const dockerImagesFmt = "{{.ID}}\t{{.Repository}}\t{{.Tag}}\t{{.Size}}\t{{.CreatedAt}}"

const dockerSystemDFFmt = "{{.Type}}\t{{.TotalCount}}\t{{.Active}}\t{{.Size}}\t{{.Reclaimable}}"

// dockerProbeResult 探测结果。
type dockerProbeResult struct {
	state      string // OK / DAEMON_ERR / NO_DOCKER
	version    string
	versionRaw string
	ids        []string
	remoteTime int64
	errorText  string
}

// ExecWithTimeout 在辅助连接上执行命令并施加硬超时。
func (a *ShellAuxManager) ExecWithTimeout(command string, timeout time.Duration) (string, error) {
	a.mu.Lock()
	client := a.client
	a.mu.Unlock()
	if client == nil || !client.IsConnected() {
		return "", fmt.Errorf("辅助连接未建立")
	}
	session, err := client.remoteMachine.NewSession()
	if err != nil {
		return "", err
	}
	type result struct {
		out []byte
		err error
	}
	ch := make(chan result, 1)
	go func() {
		out, runErr := session.CombinedOutput(command)
		ch <- result{out: out, err: runErr}
	}()
	select {
	case r := <-ch:
		session.Close()
		return string(r.out), r.err
	case <-time.After(timeout):
		session.Close()
		return "", fmt.Errorf("命令执行超时（%s）", timeout)
	}
}

// FetchDockerContainers 采集容器列表（inspect 与 stats 并行）。
func (a *ShellAuxManager) FetchDockerContainers() *define.ShellDockerContainers {
	out := &define.ShellDockerContainers{
		MachineName: a.machineName,
		Containers:  []define.ShellDockerContainer{},
		UpdatedAt:   time.Now().Unix(),
	}
	if !a.IsConnected() {
		out.Error = "辅助连接未建立"
		return out
	}

	probe := a.runDockerProbe()
	if probe.errorText != "" {
		out.Error = probe.errorText
		return out
	}
	out.Available = probe.state == "OK"
	out.AvailableVer = probe.version
	if probe.state != "OK" {
		out.Error = probe.errorText
		return out
	}

	out.TotalCount = len(probe.ids)
	if len(probe.ids) == 0 {
		return out
	}

	inspectCmd := "docker inspect " + strings.Join(probe.ids, " ")
	statsCmd := "docker stats --no-stream --no-trunc --format '" + dockerStatsFmt + "'"

	var (
		inspectRaw string
		statsRaw   string
		wg         sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		inspectRaw, _ = a.Exec(inspectCmd)
	}()
	go func() {
		defer wg.Done()
		statsRaw, _ = a.Exec(statsCmd)
	}()
	wg.Wait()

	containers := parseDockerInspectOutput(inspectRaw, probe.remoteTime)
	stats := parseDockerStatsOutput(statsRaw)

	for i := range containers {
		c := &containers[i]
		if c.State == "running" {
			out.RunningCount++
			if st, ok := stats[strings.ToLower(c.ID)]; ok {
				c.CPUPercent = st.cpu
				c.MemUsage = st.memUsage
				c.MemBytes = st.memBytes
				c.MemPercent = st.memPercent
			} else {
				// stats 缺行：保留容器，指标显示「—」（CPUPercent=0、MemPercent=-1 由前端区分）
				c.MemPercent = -1
			}
		} else {
			c.UptimeSec = 0
			c.CPUPercent = 0
			c.MemPercent = 0
			c.MemUsage = ""
			c.MemBytes = 0
		}
	}

	if strings.TrimSpace(inspectRaw) == "" && len(probe.ids) > 0 {
		out.Warning = "docker inspect 未返回数据"
	}
	out.Containers = containers
	return out
}

// FetchDockerImages 采集本地镜像列表。
func (a *ShellAuxManager) FetchDockerImages() *define.ShellDockerImages {
	out := &define.ShellDockerImages{
		MachineName: a.machineName,
		Images:      []define.ShellDockerImage{},
		UpdatedAt:   time.Now().Unix(),
	}
	if !a.IsConnected() {
		out.Error = "辅助连接未建立"
		return out
	}
	probe := a.runDockerProbe()
	if probe.state != "OK" {
		out.Available = false
		out.Error = probe.errorText
		return out
	}
	out.Available = true
	raw, err := a.Exec("docker images --no-trunc --format '" + dockerImagesFmt + "'")
	if err != nil && strings.TrimSpace(raw) == "" {
		out.Error = err.Error()
		return out
	}
	images := parseDockerImagesOutput(raw)
	out.TotalCount = len(images)
	out.Images = images
	return out
}

// FetchDockerDiskUsage 采集磁盘占用（docker system df）。
func (a *ShellAuxManager) FetchDockerDiskUsage() *define.ShellDockerDiskUsage {
	out := &define.ShellDockerDiskUsage{
		MachineName: a.machineName,
		Rows:        []define.ShellDockerDiskRow{},
		UpdatedAt:   time.Now().Unix(),
	}
	if !a.IsConnected() {
		out.Error = "辅助连接未建立"
		return out
	}
	probe := a.runDockerProbe()
	if probe.state != "OK" {
		out.Available = false
		out.Error = probe.errorText
		return out
	}
	out.Available = true
	raw, err := a.Exec("docker system df --format '" + dockerSystemDFFmt + "'")
	if err != nil && strings.TrimSpace(raw) == "" {
		out.Error = err.Error()
		return out
	}
	out.Rows = parseDockerSystemDFOutput(raw)
	return out
}

// RunDockerAction 执行白名单内的容器变更动作。
func (a *ShellAuxManager) RunDockerAction(action, containerID string) error {
	verb, ok := dockerActionArgs[action]
	if !ok {
		return fmt.Errorf("不支持的 Docker 动作: %s", action)
	}
	id := strings.TrimSpace(containerID)
	if !dockerContainerIDPattern.MatchString(id) {
		return fmt.Errorf("容器 ID 非法")
	}
	if !a.IsConnected() {
		return fmt.Errorf("辅助连接未建立")
	}
	cmd := "docker " + verb + " " + id
	out, err := a.ExecWithTimeout(cmd, DockerActionTimeout)
	if err != nil {
		// docker start/stop/restart 成功时会向 stdout 回显容器 ID；失败信息在 stderr 且退出码非 0。
		if strings.TrimSpace(out) != "" {
			return fmt.Errorf("%s", strings.TrimSpace(out))
		}
		return err
	}
	return nil
}

// dockerLogSink 把流式字节按行切分后回调。
type dockerLogSink struct {
	mu      sync.Mutex
	pending []byte
	sink    func(string)
}

func (s *dockerLogSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, p...)
	for {
		i := bytes.IndexByte(s.pending, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimRight(string(s.pending[:i]), "\r")
		s.pending = s.pending[i+1:]
		s.sink(line)
	}
	return len(p), nil
}

func (s *dockerLogSink) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) > 0 {
		s.sink(strings.TrimRight(string(s.pending), "\r\n"))
		s.pending = nil
	}
}

// StreamDockerLogs 流式读取容器日志。sink 按行回调；返回 stop 用于关闭会话并结束远端进程；onEnd 在流自然结束时回调。
func (a *ShellAuxManager) StreamDockerLogs(containerID string, opts define.ShellDockerLogOptions, sink func(string), onEnd func(error)) (stop func(), err error) {
	id := strings.TrimSpace(containerID)
	if !dockerContainerIDPattern.MatchString(id) {
		return nil, fmt.Errorf("容器 ID 非法")
	}
	a.mu.Lock()
	client := a.client
	a.mu.Unlock()
	if client == nil || !client.IsConnected() {
		return nil, fmt.Errorf("辅助连接未建立")
	}
	session, err := client.remoteMachine.NewSession()
	if err != nil {
		return nil, err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		session.Close()
		return nil, err
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		session.Close()
		return nil, err
	}

	tail := opts.Tail
	if tail < 0 {
		tail = 200
	}
	args := []string{"logs"}
	if opts.Timestamps {
		args = append(args, "--timestamps")
	}
	args = append(args, "--tail", strconv.Itoa(tail))
	if opts.Follow {
		args = append(args, "--follow")
	}
	args = append(args, id)

	// 关键：远端 sh 的 stdin 连接到本 HTTP/SSH 会话，关闭 stdin 即触发 EOF。
	// 用 stdin EOF 当"客户端还活着"的信号，Stop 时关闭 stdin 让 watchdog 杀掉 docker logs，
	// 不依赖 session.Close 能否给远端进程组发信号（实测仅 Close 会留下 docker logs -f 常驻进程）。
	script := fmt.Sprintf(`
exec 3<&0
trap 'kill "$LOGPID" "$WATCHER" 2>/dev/null' EXIT INT TERM HUP
docker %s &
LOGPID=$!
( while IFS= read -r _ <&3; do :; done; kill "$LOGPID" 2>/dev/null ) &
WATCHER=$!
wait "$LOGPID"
kill "$WATCHER" 2>/dev/null
`, strings.Join(args, " "))

	stdinR, stdinW := io.Pipe()
	session.Stdin = stdinR
	if err := session.Start("sh -c " + shellQuotePath(script)); err != nil {
		_ = stdinW.Close()
		_ = stdinR.Close()
		session.Close()
		return nil, err
	}

	w := &dockerLogSink{sink: sink}
	var copyWG sync.WaitGroup
	copyWG.Add(2)
	go func() { defer copyWG.Done(); _, _ = io.Copy(w, stdout) }()
	go func() { defer copyWG.Done(); _, _ = io.Copy(w, stderr) }()
	done := make(chan struct{})
	var stopOnce sync.Once
	go func() {
		waitErr := session.Wait()
		_ = stdinW.Close()
		// 保证 stdout/stderr 已读完再发结束事件，避免最后几行被 UI 丢掉。
		drained := make(chan struct{})
		go func() { copyWG.Wait(); close(drained) }()
		select {
		case <-drained:
		case <-time.After(time.Second):
		}
		w.Flush()
		_ = session.Close()
		close(done)
		if onEnd != nil {
			onEnd(waitErr)
		}
	}()

	stop = func() {
		stopOnce.Do(func() {
			// 先关 stdin 让远端 watchdog 杀掉 docker logs；若 1.5s 内未退出再强制关 session 兜底。
			_ = stdinW.Close()
			go func() {
				select {
				case <-done:
				case <-time.After(1500 * time.Millisecond):
					_ = session.Close()
				}
			}()
		})
	}
	return stop, nil
}

func (a *ShellAuxManager) runDockerProbe() dockerProbeResult {
	pr := dockerProbeResult{}
	raw, err := a.execBashPath("/bin/bash", dockerProbeScript)
	if err != nil && strings.TrimSpace(raw) == "" {
		raw, err = a.execBashPath("bash", dockerProbeScript)
	}
	if err != nil && strings.TrimSpace(raw) == "" {
		pr.errorText = err.Error()
		return pr
	}
	sections := parseTaggedSections(raw, []string{"__STATE__", "__VER__", "__RC__", "__IDS__", "__TIME__"})
	pr.state = strings.TrimSpace(sections["__STATE__"])
	pr.versionRaw = strings.TrimSpace(sections["__VER__"])
	if v := strings.TrimSpace(sections["__TIME__"]); v != "" {
		pr.remoteTime, _ = strconv.ParseInt(v, 10, 64)
	}
	if pr.state == "OK" {
		pr.version = firstLine(pr.versionRaw)
		for _, line := range strings.Split(sections["__IDS__"], "\n") {
			id := strings.TrimSpace(line)
			if id != "" && dockerContainerIDPattern.MatchString(id) {
				pr.ids = append(pr.ids, id)
			}
		}
		return pr
	}
	// 非 OK：分类错误文案
	lower := strings.ToLower(pr.versionRaw)
	switch pr.state {
	case "NO_DOCKER":
		pr.errorText = "目标机器未安装 Docker"
	case "DAEMON_ERR":
		switch {
		case strings.Contains(lower, "permission denied"):
			pr.errorText = "当前用户无 Docker socket 权限，请将用户加入 docker 组后重新登录"
		case strings.Contains(lower, "cannot connect to the docker daemon"):
			pr.errorText = "Docker daemon 未运行，请在目标机器上启动 Docker"
		default:
			pr.errorText = "Docker 不可用：" + firstLine(pr.versionRaw)
		}
	default:
		pr.errorText = "Docker 不可用：" + firstLine(pr.versionRaw)
	}
	return pr
}

// parseDockerInspectOutput 解析 `docker inspect --format` 的 tab 分隔输出；remoteTime 用于计算运行时长。
// dockerInspectEntry 只取 docker inspect 全量 JSON 中需要的字段（其余忽略，避免把 Env 等大字段拖进内存）。
type dockerInspectEntry struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Image  string `json:"Image"` // 完整镜像 ID（sha256:...）
	Config struct {
		Image  string            `json:"Image"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	State struct {
		Status    string `json:"Status"`
		StartedAt string `json:"StartedAt"`
		Health    *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	NetworkSettings struct {
		Ports map[string][]dockerPortBinding `json:"Ports"`
	} `json:"NetworkSettings"`
}

// parseDockerInspectOutput 解析 `docker inspect <ids>` 的全量 JSON；remoteTime 用于计算运行时长。
// 用 JSON 而非 --format 模板，规避旧版/无健康检查容器上 `.State.Health` 的「map has no entry」模板错误。
func parseDockerInspectOutput(raw string, remoteTime int64) []define.ShellDockerContainer {
	out := []define.ShellDockerContainer{}
	var entries []dockerInspectEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return out
	}
	for _, e := range entries {
		if !dockerContainerIDPattern.MatchString(e.ID) {
			continue
		}
		c := define.ShellDockerContainer{
			ID:      e.ID,
			Name:    strings.TrimPrefix(e.Name, "/"),
			Image:   e.Config.Image,
			ImageID: e.Image,
			State:   e.State.Status,
			Ports:   []define.ShellDockerPort{},
		}
		if e.State.Health != nil {
			c.Health = e.State.Health.Status
		}
		if c.State == "running" {
			if t, err := time.Parse(time.RFC3339Nano, e.State.StartedAt); err == nil {
				c.UptimeSec = clampInt64(remoteTime - t.Unix())
			}
		}
		if e.Config.Labels != nil {
			c.Project = e.Config.Labels["com.docker.compose.project"]
			c.WorkDir = e.Config.Labels["com.docker.compose.project.working_dir"]
		}
		c.Ports = dockerPortsFromMap(e.NetworkSettings.Ports)
		out = append(out, c)
	}
	return out
}

// parseDockerStatsOutput 解析 `docker stats` 输出为 ID -> 指标。
func parseDockerStatsOutput(raw string) map[string]dockerStatsLine {
	out := map[string]dockerStatsLine{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 4 {
			continue
		}
		id := strings.ToLower(strings.TrimSpace(fields[0]))
		if !dockerContainerIDPattern.MatchString(id) {
			continue
		}
		st := dockerStatsLine{}
		st.cpu, _ = parseDockerPercent(fields[1])
		st.memUsage, st.memBytes = parseDockerMemUsage(fields[2])
		st.memPercent, _ = parseDockerPercent(fields[3])
		out[id] = st
	}
	return out
}

type dockerStatsLine struct {
	cpu        float64
	memUsage   string
	memBytes   uint64
	memPercent float64
}

func parseDockerPercent(s string) (float64, bool) {
	s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseDockerMemUsage(s string) (string, uint64) {
	used := strings.TrimSpace(strings.Split(s, "/")[0])
	if used == "" {
		return "", 0
	}
	return used, parseDockerBytes(used)
}

// parseDockerBytes 解析带单位的人读字节数（仅排序用，不反推展示）。
func parseDockerBytes(s string) uint64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return 0
	}
	re := regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*([a-zA-Z]*)$`)
	m := re.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	unit := strings.ToLower(m[2])
	mult := map[string]float64{
		"":    1,
		"b":   1,
		"k":   1024,
		"m":   1024 * 1024,
		"g":   1024 * 1024 * 1024,
		"t":   1024 * 1024 * 1024 * 1024,
		"kb":  1000,
		"mb":  1000 * 1000,
		"gb":  1000 * 1000 * 1000,
		"tb":  1000 * 1000 * 1000 * 1000,
		"kib": 1024,
		"mib": 1024 * 1024,
		"gib": 1024 * 1024 * 1024,
		"tib": 1024 * 1024 * 1024 * 1024,
	}[unit]
	if mult == 0 {
		return 0
	}
	return uint64(v * mult)
}

type dockerPortBinding struct {
	HostIP   string `json:"HostIp"`
	HostPort string `json:"HostPort"`
}

// dockerPortsFromMap 把 docker inspect 的 NetworkSettings.Ports 映射转为结构化端口列表。
func dockerPortsFromMap(m map[string][]dockerPortBinding) []define.ShellDockerPort {
	out := []define.ShellDockerPort{}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		containerPort := 0
		protocol := ""
		if i := strings.LastIndex(k, "/"); i >= 0 {
			containerPort, _ = strconv.Atoi(k[:i])
			protocol = k[i+1:]
		} else {
			containerPort, _ = strconv.Atoi(k)
		}
		for _, b := range m[k] {
			hp, _ := strconv.Atoi(b.HostPort)
			out = append(out, define.ShellDockerPort{
				HostIP:        b.HostIP,
				HostPort:      hp,
				ContainerPort: containerPort,
				Protocol:      protocol,
			})
		}
	}
	return out
}

// parseDockerImagesOutput 解析镜像列表；<none> 原样保留。
func parseDockerImagesOutput(raw string) []define.ShellDockerImage {
	out := []define.ShellDockerImage{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 5 {
			continue
		}
		out = append(out, define.ShellDockerImage{
			ID:          strings.TrimSpace(fields[0]),
			Repository:  strings.TrimSpace(fields[1]),
			Tag:         strings.TrimSpace(fields[2]),
			Size:        strings.TrimSpace(fields[3]),
			SizeBytes:   parseDockerBytes(fields[3]),
			CreatedText: strings.TrimSpace(fields[4]),
		})
	}
	return out
}

var dockerDFTypeLabels = map[string]string{
	"Images":        "镜像",
	"Containers":    "容器",
	"Local Volumes": "卷",
	"Build Cache":   "构建缓存",
}

// parseDockerSystemDFOutput 解析 docker system df。
func parseDockerSystemDFOutput(raw string) []define.ShellDockerDiskRow {
	out := []define.ShellDockerDiskRow{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 5 {
			continue
		}
		typ := strings.TrimSpace(fields[0])
		total, _ := strconv.Atoi(strings.TrimSpace(fields[1]))
		active, _ := strconv.Atoi(strings.TrimSpace(fields[2]))
		label := dockerDFTypeLabels[typ]
		if label == "" {
			label = typ
		}
		out = append(out, define.ShellDockerDiskRow{
			Type:         strings.ToLower(strings.ReplaceAll(typ, " ", "")),
			TypeLabel:    label,
			TotalCount:   total,
			ActiveCount:  active,
			Size:         strings.TrimSpace(fields[3]),
			SizeBytes:    parseDockerBytes(fields[3]),
			Reclaimable:  strings.TrimSpace(fields[4]),
			ReclaimBytes: parseDockerBytes(fields[4]),
		})
	}
	return out
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

func clampInt64(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}
