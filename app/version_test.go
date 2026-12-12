package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"FlashDock/data"
)

// 日志分隔头依赖 data.AppVersion；两者不同步会让崩溃日志标错版本，必须一起改。
func TestDataAppVersionMatchesAppVersion(t *testing.T) {
	if data.AppVersion != Version {
		t.Fatalf("data.AppVersion=%q 与 app.Version=%q 不一致", data.AppVersion, Version)
	}
}

// wails.json 的 productVersion 决定安装包版本，必须与 app.Version 保持一致。
func TestWailsProductVersionMatchesAppVersion(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "wails.json"))
	if err != nil {
		t.Fatalf("read wails.json: %v", err)
	}
	m := regexp.MustCompile(`"productVersion"\s*:\s*"([^"]+)"`).FindStringSubmatch(string(b))
	if len(m) < 2 {
		t.Fatalf("wails.json 缺少 productVersion: %s", string(b))
	}
	if got := strings.TrimSpace(m[1]); got != Version {
		t.Fatalf("wails.json productVersion=%q 与 app.Version=%q 不一致", got, Version)
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"v1.2.1", "1.0.0", 1},
		{"1.0.0", "v1.3.0", -1},
		{"1.10.0", "1.9.9", 1},
		{"2.0.0", "1.9.9", 1},
	}
	for _, c := range cases {
		if got := compareSemver(c.a, c.b); got != c.want {
			t.Fatalf("compareSemver(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestFormatVersionDisplay(t *testing.T) {
	if formatVersionDisplay("1.0.0") != "v1.0.0" {
		t.Fatal(formatVersionDisplay("1.0.0"))
	}
	if formatVersionDisplay("v1.0.0") != "v1.0.0" {
		t.Fatal(formatVersionDisplay("v1.0.0"))
	}
}

func TestGitHubReleaseAPIUsesFlashShellRepo(t *testing.T) {
	if githubOwner != "ZengLiangl" || githubRepo != "FlashShell" {
		t.Fatalf("repo = %s/%s", githubOwner, githubRepo)
	}
	wantAPI := "https://api.github.com/repos/ZengLiangl/FlashShell/releases/latest"
	if got := githubReleasesLatestAPIURL(); got != wantAPI {
		t.Fatalf("latest API = %q want %q", got, wantAPI)
	}
	wantHome := "https://github.com/ZengLiangl/FlashShell"
	if got := githubRepoURL(); got != wantHome {
		t.Fatalf("repo URL = %q want %q", got, wantHome)
	}
}
