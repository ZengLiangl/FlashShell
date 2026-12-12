package data

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

const (
	// AppLogDirName 运行日志子目录（位于 ConfigHomeDir 下）
	AppLogDirName = "logs"
	// AppLogFilePrefix 按天日志文件名前缀
	AppLogFilePrefix = "flashshell-"
	// AppLogFileSuffix 按天日志文件名后缀
	AppLogFileSuffix = ".log"
	// AppCrashLogFileName 独立闪退/崩溃日志文件名（位于 logs/ 下，不混入 heartbeat）
	AppCrashLogFileName = "crash.log"
	// AppCrashLogRotatedPrefix 跨天轮转后的崩溃日志前缀：crash-YYYY-MM-DD.log
	AppCrashLogRotatedPrefix = "crash-"
	// AppCrashLogRetentionDays 轮转后的崩溃日志保留天数（比心跳日志长，便于回溯闪退）
	AppCrashLogRetentionDays = 30
	// AppLogRetentionDays 自动清理保留天数
	AppLogRetentionDays  = 5
	appLogHeartbeatEvery = 30 * time.Second
	maxCrashMessageBytes = 2048
	maxCrashStackBytes   = 8192
)

var (
	appLogMu          sync.Mutex
	appLogFile        *os.File
	appLogDir         string
	appLogPath        string
	appLogWriter      io.Writer
	appCrashLogFile   *os.File
	appCrashLogPath   string
	appCrashLogDay    string
	appCrashLogWriter io.Writer
	origStdout        *os.File
	origStderr        *os.File
	logPipeW          *os.File
	logPipeDone       chan struct{}
	heartbeatStop     chan struct{}
	heartbeatDone     chan struct{}
)

// bestEffortWriter 写入失败时忽略错误，避免控制台句柄无效拖垮 MultiWriter。
type bestEffortWriter struct {
	w io.Writer
}

func (b bestEffortWriter) Write(p []byte) (int, error) {
	if b.w == nil {
		return len(p), nil
	}
	_, _ = b.w.Write(p)
	return len(p), nil
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// DefaultAppLogDir 返回全局配置目录下的 logs 目录。
func DefaultAppLogDir() (string, error) {
	configHome, err := ConfigHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configHome, AppLogDirName), nil
}

// AppLogPathForDay 返回指定日期的日志文件路径。
func AppLogPathForDay(day time.Time) (string, error) {
	dir, err := DefaultAppLogDir()
	if err != nil {
		return "", err
	}
	name := AppLogFilePrefix + day.Format("2006-01-02") + AppLogFileSuffix
	return filepath.Join(dir, name), nil
}

// CurrentAppLogPath 返回当前已打开的日志路径；未初始化时为空。
func CurrentAppLogPath() string {
	appLogMu.Lock()
	defer appLogMu.Unlock()
	return appLogPath
}

// CurrentCrashLogPath 返回当前已打开的独立崩溃日志路径；未初始化时为空。
func CurrentCrashLogPath() string {
	appLogMu.Lock()
	defer appLogMu.Unlock()
	return appCrashLogPath
}

// openCrashLogLocked 打开当天的独立崩溃日志；跨天时先把旧的 crash.log 归档为 crash-YYYY-MM-DD.log。
// 越界日期（进程启动时遗留的旧文件）按文件修改日期推断归属日。调用方必须持有 appLogMu。
func openCrashLogLocked(dir string, now time.Time) (*os.File, error) {
	today := now.Format("2006-01-02")
	if appCrashLogFile != nil {
		if appCrashLogDay == today {
			return appCrashLogFile, nil
		}
		// 跨天：先摘掉运行时崩溃写入端，再关闭并归档旧文件
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		_ = appCrashLogFile.Close()
		appCrashLogFile = nil
		appCrashLogWriter = nil
		appCrashLogPath = ""
		rotateCrashLogLocked(dir, appCrashLogDay, today)
		appCrashLogDay = ""
	} else if appCrashLogDay == "" {
		rotateCrashLogLocked(dir, "", today)
	}

	path := filepath.Join(dir, AppCrashLogFileName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	appCrashLogFile = f
	appCrashLogPath = path
	appCrashLogWriter = &lockedWriter{w: f}
	appCrashLogDay = today
	// 每次打开都留一条分隔行；版本和运行模式帮助区分生产错误与 wails dev 热更新中间态
	_, _ = fmt.Fprintf(f, "======== crash log %s pid=%d %s ========\n", now.Format("2006-01-02 15:04:05"), os.Getpid(), AppBuildDescription())
	_ = f.Sync()
	// 运行时 fatal / 未捕获 goroutine panic 写入独立 crash.log（不混入 heartbeat）
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	return f, nil
}

// rotateCrashLogLocked 把 crash.log 归档为 crash-YYYY-MM-DD.log；day 为空时用文件修改日期推断。
// today 相同的文件不归档。调用方必须持有 appLogMu 且已关闭 appCrashLogFile。
func rotateCrashLogLocked(dir, day, today string) {
	path := filepath.Join(dir, AppCrashLogFileName)
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		// 没有文件或空文件：直接复用，无需归档
		return
	}
	if day == "" {
		day = info.ModTime().Format("2006-01-02")
	}
	if day == today {
		return
	}
	target := filepath.Join(dir, AppCrashLogRotatedPrefix+day+AppLogFileSuffix)
	if err := os.Rename(path, target); err == nil {
		return
	}
	// 归档目标已存在（同一天归档过多次）：追加合并，避免丢日志
	src, err := os.Open(path)
	if err != nil {
		return
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer dst.Close()
	if _, err := io.Copy(dst, src); err != nil {
		return
	}
	_ = os.Remove(path)
}

// InitAppLog 在配置目录 logs/ 下按天打开日志，将 stdout/stderr 镜像到文件，并清理过期文件。
// 路径固定，不提供自定义；失败时不影响应用继续启动。
func InitAppLog() (string, error) {
	appLogMu.Lock()
	defer appLogMu.Unlock()
	if appLogFile != nil {
		return appLogPath, nil
	}

	dir, err := DefaultAppLogDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("创建日志目录失败: %w", err)
	}

	now := time.Now()
	path := filepath.Join(dir, AppLogFilePrefix+now.Format("2006-01-02")+AppLogFileSuffix)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return "", fmt.Errorf("打开日志文件失败: %w", err)
	}

	_ = pruneOldAppLogs(dir, now, AppLogRetentionDays)
	_ = pruneOldCrashLogs(dir, now, AppCrashLogRetentionDays)

	fileWriter := &lockedWriter{w: f}
	origStdout = os.Stdout
	origStderr = os.Stderr
	mirror := io.MultiWriter(fileWriter, bestEffortWriter{origStdout})

	pr, pw, err := os.Pipe()
	if err != nil {
		_ = f.Close()
		return "", fmt.Errorf("创建日志管道失败: %w", err)
	}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(mirror, pr)
		_ = pr.Close()
		close(done)
	}()

	os.Stdout = pw
	os.Stderr = pw
	logPipeW = pw
	logPipeDone = done
	appLogFile = f
	appLogPath = path
	appLogWriter = fileWriter
	appLogDir = dir

	// 独立崩溃日志：跨天时先归档为 crash-YYYY-MM-DD.log，避免只增不减
	if _, err := openCrashLogLocked(dir, now); err != nil {
		// 降级：写入当天运行日志
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	}

	stamp := now.Format("2006-01-02 15:04:05")
	_, _ = fmt.Fprintf(appLogWriter, "\n======== FlashShell 启动 %s pid=%d %s log=%s ========\n", stamp, os.Getpid(), AppBuildDescription(), path)
	_ = f.Sync()

	heartbeatStop = make(chan struct{})
	heartbeatDone = make(chan struct{})
	go runAppLogHeartbeat(heartbeatStop, heartbeatDone)

	return path, nil
}

func runAppLogHeartbeat(stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(appLogHeartbeatEvery)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			AppLogf("heartbeat alive")
		}
	}
}

// CloseAppLog 写入关闭记录并关闭日志文件。
func CloseAppLog() {
	appLogMu.Lock()
	stop := heartbeatStop
	done := heartbeatDone
	heartbeatStop = nil
	heartbeatDone = nil
	appLogMu.Unlock()
	if stop != nil {
		close(stop)
		<-done
	}

	appLogMu.Lock()
	defer appLogMu.Unlock()
	if appLogFile == nil {
		return
	}
	stamp := time.Now().Format("2006-01-02 15:04:05")
	_, _ = fmt.Fprintf(appLogFile, "======== FlashShell 退出 %s ========\n", stamp)
	_ = appLogFile.Sync()

	if logPipeW != nil {
		_ = logPipeW.Close()
		logPipeW = nil
	}
	if logPipeDone != nil {
		<-logPipeDone
		logPipeDone = nil
	}
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	if appCrashLogFile != nil {
		_ = appCrashLogFile.Close()
		appCrashLogFile = nil
		appCrashLogWriter = nil
		appCrashLogPath = ""
		appCrashLogDay = ""
	}
	_ = appLogFile.Close()
	appLogFile = nil
	appLogWriter = nil
	appLogPath = ""
	if origStdout != nil {
		os.Stdout = origStdout
		origStdout = nil
	}
	if origStderr != nil {
		os.Stderr = origStderr
		origStderr = nil
	}
}

// AppLogf 写入一条带时间戳的应用日志，并尽量立刻刷盘（便于闪退后仍能读到）。
func AppLogf(format string, args ...interface{}) {
	appLogMu.Lock()
	w := appLogWriter
	f := appLogFile
	appLogMu.Unlock()
	if w == nil {
		return
	}
	msg := fmt.Sprintf(format, args...)
	stamp := time.Now().Format("2006-01-02 15:04:05")
	_, _ = fmt.Fprintf(w, "%s %s\n", stamp, msg)
	if f != nil {
		_ = f.Sync()
	}
}

// LogPanic 将 recover 到的 panic 与堆栈同时写入运行日志和独立 crash.log。
func LogPanic(recovered interface{}) {
	appLogMu.Lock()
	now := time.Now()
	if appLogDir != "" {
		// 长时间不重启时也要跨天轮转 crash.log
		_, _ = openCrashLogLocked(appLogDir, now)
	}
	w := appLogWriter
	f := appLogFile
	if w == nil && f != nil {
		w = f
	}
	cw := appCrashLogWriter
	cf := appCrashLogFile
	if cw == nil && cf != nil {
		cw = cf
	}
	appLogMu.Unlock()
	if w == nil && cw == nil {
		return
	}
	stamp := now.Format("2006-01-02 15:04:05")
	entry := fmt.Sprintf("%s PANIC: %v\n%s\n", stamp, recovered, debug.Stack())
	if cw != nil {
		_, _ = io.WriteString(cw, entry)
		if cf != nil {
			_ = cf.Sync()
		}
	}
	if w != nil {
		_, _ = io.WriteString(w, entry)
		if f != nil {
			_ = f.Sync()
		}
	}
}

// LogCrash 将崩溃/未捕获异常（如前端 JS/Vue 报错）同时写入独立 crash.log 和当天运行日志。
func LogCrash(source, message, stack string) {
	source = strings.TrimSpace(source)
	if source == "" {
		source = "unknown"
	}
	message = truncateLogString(strings.TrimSpace(message), maxCrashMessageBytes)
	stack = truncateLogString(strings.TrimSpace(stack), maxCrashStackBytes)
	if message == "" && stack == "" {
		return
	}

	appLogMu.Lock()
	now := time.Now()
	if appLogDir != "" {
		// 长时间不重启时也要跨天轮转 crash.log
		_, _ = openCrashLogLocked(appLogDir, now)
	}
	w := appLogWriter
	f := appLogFile
	if w == nil && f != nil {
		w = f
	}
	cw := appCrashLogWriter
	cf := appCrashLogFile
	if cw == nil && cf != nil {
		cw = cf
	}
	appLogMu.Unlock()
	if w == nil && cw == nil {
		return
	}

	stamp := now.Format("2006-01-02 15:04:05")
	var b strings.Builder
	fmt.Fprintf(&b, "%s CRASH [%s] %s\n", stamp, source, message)
	if stack != "" {
		b.WriteString(stack)
		b.WriteByte('\n')
	}
	entry := b.String()

	if cw != nil {
		_, _ = io.WriteString(cw, entry)
		if cf != nil {
			_ = cf.Sync()
		}
	}
	if w != nil {
		_, _ = io.WriteString(w, entry)
		if f != nil {
			_ = f.Sync()
		}
	}
}

func truncateLogString(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	return s[:maxBytes] + "...(truncated)"
}

func pruneOldAppLogs(dir string, now time.Time, keepDays int) error {
	if keepDays <= 0 {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	// 保留最近 keepDays 个自然日（含当天），更早的按文件名日期删除
	oldestKeep := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
		AddDate(0, 0, -(keepDays - 1))
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		day, ok := parseAppLogFileDay(name)
		if !ok {
			continue
		}
		if day.Before(oldestKeep) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
	return nil
}

func parseAppLogFileDay(name string) (time.Time, bool) {
	if !strings.HasPrefix(name, AppLogFilePrefix) || !strings.HasSuffix(name, AppLogFileSuffix) {
		return time.Time{}, false
	}
	mid := strings.TrimSuffix(strings.TrimPrefix(name, AppLogFilePrefix), AppLogFileSuffix)
	day, err := time.ParseInLocation("2006-01-02", mid, time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return day, true
}

// pruneOldCrashLogs 清理超过保留天数的轮转崩溃日志（crash-YYYY-MM-DD.log），当前 crash.log 始终保留。
func pruneOldCrashLogs(dir string, now time.Time, keepDays int) error {
	if keepDays <= 0 {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	oldestKeep := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
		AddDate(0, 0, -(keepDays - 1))
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		day, ok := parseCrashLogFileDay(name)
		if !ok {
			continue
		}
		if day.Before(oldestKeep) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
	return nil
}

func parseCrashLogFileDay(name string) (time.Time, bool) {
	if !strings.HasPrefix(name, AppCrashLogRotatedPrefix) || !strings.HasSuffix(name, AppLogFileSuffix) {
		return time.Time{}, false
	}
	mid := strings.TrimSuffix(strings.TrimPrefix(name, AppCrashLogRotatedPrefix), AppLogFileSuffix)
	day, err := time.ParseInLocation("2006-01-02", mid, time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return day, true
}
