package data

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInitAppLogWritesAndPrunes(t *testing.T) {
	dir := IsolateConfigHome(t)
	t.Cleanup(func() {
		CloseAppLog()
		resetAppLogStateForTest()
	})

	logDir := filepath.Join(dir, AppLogDirName)
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatalf("mkdir logs: %v", err)
	}
	oldName := AppLogFilePrefix + time.Now().AddDate(0, 0, -AppLogRetentionDays-1).Format("2006-01-02") + AppLogFileSuffix
	oldPath := filepath.Join(logDir, oldName)
	if err := os.WriteFile(oldPath, []byte("old\n"), 0644); err != nil {
		t.Fatalf("write old log: %v", err)
	}
	keepName := AppLogFilePrefix + time.Now().AddDate(0, 0, -1).Format("2006-01-02") + AppLogFileSuffix
	keepPath := filepath.Join(logDir, keepName)
	if err := os.WriteFile(keepPath, []byte("keep\n"), 0644); err != nil {
		t.Fatalf("write keep log: %v", err)
	}

	path, err := InitAppLog()
	if err != nil {
		t.Fatalf("InitAppLog: %v", err)
	}
	if !strings.Contains(path, AppLogDirName) {
		t.Fatalf("log path not under logs/: %s", path)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("expected old log pruned, still exists: %v", err)
	}
	if _, err := os.Stat(keepPath); err != nil {
		t.Fatalf("expected recent log kept: %v", err)
	}

	AppLogf("hello %s", "world")
	fmt.Fprintf(os.Stdout, "from-stdout\n")
	// 给管道拷贝一点时间
	time.Sleep(50 * time.Millisecond)

	CloseAppLog()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	body := string(data)
	if !strings.Contains(body, "FlashShell 启动") {
		t.Fatalf("missing startup banner: %s", body)
	}
	if !strings.Contains(body, "hello world") {
		t.Fatalf("missing AppLogf line: %s", body)
	}
	if !strings.Contains(body, "from-stdout") {
		t.Fatalf("missing stdout mirror: %s", body)
	}
	if !strings.Contains(body, "FlashShell 退出") {
		t.Fatalf("missing shutdown banner: %s", body)
	}
}

func TestAppLogSessionHeadersIncludeVersionAndMode(t *testing.T) {
	_ = IsolateConfigHome(t)
	oldVersion, oldMode := AppVersion, AppRunMode
	AppVersion, AppRunMode = "1.1.61", "dev"
	t.Cleanup(func() {
		AppVersion, AppRunMode = oldVersion, oldMode
		CloseAppLog()
		resetAppLogStateForTest()
	})

	path, err := InitAppLog()
	if err != nil {
		t.Fatalf("InitAppLog: %v", err)
	}
	crashPath := CurrentCrashLogPath()
	CloseAppLog()

	for _, p := range []string{path, crashPath} {
		body, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		if !strings.Contains(string(body), "version=1.1.61 mode=dev") {
			t.Fatalf("missing version/mode in %s: %s", p, body)
		}
	}
}

func TestAppBuildDescriptionUsesSafeDefaults(t *testing.T) {
	oldVersion, oldMode := AppVersion, AppRunMode
	t.Cleanup(func() { AppVersion, AppRunMode = oldVersion, oldMode })
	AppVersion, AppRunMode = " ", ""
	if got := AppBuildDescription(); got != "version=unknown mode=production" {
		t.Fatalf("unexpected build description: %q", got)
	}
}

func TestParseAppLogFileDay(t *testing.T) {
	day, ok := parseAppLogFileDay("flashshell-2026-08-19.log")
	if !ok {
		t.Fatal("expected parse ok")
	}
	if day.Format("2006-01-02") != "2026-08-19" {
		t.Fatalf("day=%v", day)
	}
	if _, ok := parseAppLogFileDay("other.log"); ok {
		t.Fatal("expected reject")
	}
}

func TestLogPanicWritesStack(t *testing.T) {
	_ = IsolateConfigHome(t)
	t.Cleanup(func() {
		CloseAppLog()
		resetAppLogStateForTest()
	})
	path, err := InitAppLog()
	if err != nil {
		t.Fatalf("InitAppLog: %v", err)
	}
	crashPath := CurrentCrashLogPath()
	if crashPath == "" || filepath.Base(crashPath) != AppCrashLogFileName {
		t.Fatalf("unexpected crash path: %q", crashPath)
	}
	LogPanic("boom")
	CloseAppLog()
	for _, p := range []string{path, crashPath} {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		body := string(data)
		if !strings.Contains(body, "PANIC: boom") {
			t.Fatalf("missing panic in %s: %s", p, body)
		}
		if !strings.Contains(body, "goroutine") {
			t.Fatalf("missing stack in %s: %s", p, body)
		}
	}
}

func TestLogCrashWritesDedicatedAndDailyLog(t *testing.T) {
	_ = IsolateConfigHome(t)
	t.Cleanup(func() {
		CloseAppLog()
		resetAppLogStateForTest()
	})
	path, err := InitAppLog()
	if err != nil {
		t.Fatalf("InitAppLog: %v", err)
	}
	crashPath := CurrentCrashLogPath()
	LogCrash("vue:render", "cannot read properties of undefined", "at TerminalPane.vue:42")
	CloseAppLog()

	for _, p := range []string{path, crashPath} {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		body := string(data)
		if !strings.Contains(body, "CRASH [vue:render] cannot read properties of undefined") {
			t.Fatalf("missing crash header in %s: %s", p, body)
		}
		if !strings.Contains(body, "at TerminalPane.vue:42") {
			t.Fatalf("missing crash stack in %s: %s", p, body)
		}
	}
}

func TestInitAppLogRotatesStaleCrashLog(t *testing.T) {
	dir := IsolateConfigHome(t)
	t.Cleanup(func() {
		CloseAppLog()
		resetAppLogStateForTest()
	})
	logDir := filepath.Join(dir, AppLogDirName)
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatalf("mkdir logs: %v", err)
	}
	yesterday := time.Now().AddDate(0, 0, -1)
	crashPath := filepath.Join(logDir, AppCrashLogFileName)
	if err := os.WriteFile(crashPath, []byte("2026-12-08 20:00:00 CRASH [window.error] stale\n"), 0644); err != nil {
		t.Fatalf("write stale crash log: %v", err)
	}
	if err := os.Chtimes(crashPath, yesterday, yesterday); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	if _, err := InitAppLog(); err != nil {
		t.Fatalf("InitAppLog: %v", err)
	}
	CloseAppLog()

	rotated := filepath.Join(logDir, AppCrashLogRotatedPrefix+yesterday.Format("2006-01-02")+AppLogFileSuffix)
	body, err := os.ReadFile(rotated)
	if err != nil {
		t.Fatalf("expected rotated crash log %s: %v", rotated, err)
	}
	if !strings.Contains(string(body), "CRASH [window.error] stale") {
		t.Fatalf("rotated log missing stale entry: %s", body)
	}

	cur, err := os.ReadFile(crashPath)
	if err != nil {
		t.Fatalf("read crash.log: %v", err)
	}
	if strings.Contains(string(cur), "CRASH [window.error] stale") {
		t.Fatalf("stale crash entries not rotated out: %s", cur)
	}
	if !strings.Contains(string(cur), "crash log") {
		t.Fatalf("missing crash.log session header: %s", cur)
	}
}

func TestRotateCrashLogLocked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, AppCrashLogFileName)
	if err := os.WriteFile(path, []byte("entry\n"), 0644); err != nil {
		t.Fatalf("write crash.log: %v", err)
	}
	// 同一天不归档
	rotateCrashLogLocked(dir, "2026-12-09", "2026-12-09")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("same-day rotate should keep crash.log: %v", err)
	}
	// 跨天归档
	rotateCrashLogLocked(dir, "2026-12-08", "2026-12-09")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected crash.log rotated away, err=%v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, AppCrashLogRotatedPrefix+"2026-12-08"+AppLogFileSuffix))
	if err != nil {
		t.Fatalf("read rotated log: %v", err)
	}
	if !strings.Contains(string(data), "entry") {
		t.Fatalf("rotated content lost: %s", data)
	}
}

func TestPruneOldCrashLogs(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local)
	write := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x\n"), 0644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return p
	}
	oldPath := write(AppCrashLogRotatedPrefix + now.AddDate(0, 0, -AppCrashLogRetentionDays-1).Format("2006-01-02") + AppLogFileSuffix)
	keepPath := write(AppCrashLogRotatedPrefix + now.AddDate(0, 0, -1).Format("2006-01-02") + AppLogFileSuffix)
	currentPath := write(AppCrashLogFileName)

	if err := pruneOldCrashLogs(dir, now, AppCrashLogRetentionDays); err != nil {
		t.Fatalf("pruneOldCrashLogs: %v", err)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("expected old crash log pruned, err=%v", err)
	}
	if _, err := os.Stat(keepPath); err != nil {
		t.Fatalf("expected recent crash log kept: %v", err)
	}
	if _, err := os.Stat(currentPath); err != nil {
		t.Fatalf("current crash.log must never be pruned: %v", err)
	}
}

func resetAppLogStateForTest() {
	appLogMu.Lock()
	defer appLogMu.Unlock()
	appLogFile = nil
	appLogDir = ""
	appLogPath = ""
	appLogWriter = nil
	appCrashLogFile = nil
	appCrashLogPath = ""
	appCrashLogDay = ""
	appCrashLogWriter = nil
	origStdout = nil
	origStderr = nil
	logPipeW = nil
	logPipeDone = nil
	heartbeatStop = nil
	heartbeatDone = nil
}
