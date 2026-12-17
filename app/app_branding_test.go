package app

import (
	"os"
	"path/filepath"
	"testing"

	"FlashDock/data"
	"gopkg.in/yaml.v3"
)

func TestPersistAppIconPresetWritesGlobalConfig(t *testing.T) {
	home := data.IsolateConfigHome(t)
	a := NewApp("")
	got, err := a.persistAppIconPreset("helm")
	if err != nil {
		t.Fatalf("persistAppIconPreset: %v", err)
	}
	if got != "helm" {
		t.Fatalf("preset = %q, want helm", got)
	}

	cfg, err := a.configManager.GetGlobalConfig()
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if cfg.AppIconPreset != "helm" {
		t.Fatalf("in-memory appIconPreset = %q, want helm", cfg.AppIconPreset)
	}

	raw, err := os.ReadFile(filepath.Join(home, "global_config.yaml"))
	if err != nil {
		t.Fatalf("read yaml: %v", err)
	}
	var disk data.GlobalConfig
	if err := yaml.Unmarshal(raw, &disk); err != nil {
		t.Fatalf("unmarshal yaml: %v", err)
	}
	if disk.AppIconPreset != "helm" {
		t.Fatalf("disk appIconPreset = %q, want helm", disk.AppIconPreset)
	}
}

func TestPersistAppIconPresetRejectsUnknown(t *testing.T) {
	data.IsolateConfigHome(t)
	a := NewApp("")
	got, err := a.persistAppIconPreset("not-a-real-preset")
	if err != nil {
		t.Fatalf("persistAppIconPreset: %v", err)
	}
	if got != "default" {
		t.Fatalf("unknown preset normalized to %q, want default", got)
	}
}

func TestResolveNativeRestoreBoundsMultiMonitor(t *testing.T) {
	tests := []struct {
		name                           string
		saved                          bool
		savedX, savedY, savedW, savedH int
		work                           windowRect
		hasWork                        bool
		dpi                            int
		wantX, wantY, wantW, wantH     int
	}{
		{
			name:   "right extended monitor preserves saved position without double offset",
			saved:  true,
			savedX: 2020, savedY: 100, savedW: 1200, savedH: 768,
			work:    windowRect{Left: 1920, Top: 0, Right: 3840, Bottom: 1040},
			hasWork: true,
			dpi:     96,
			wantX:   2020, wantY: 100, wantW: 1200, wantH: 768,
		},
		{
			name:   "left extended monitor with negative coordinates preserves position",
			saved:  true,
			savedX: -1700, savedY: 80, savedW: 1200, savedH: 768,
			work:    windowRect{Left: -1920, Top: 0, Right: 0, Bottom: 1040},
			hasWork: true,
			dpi:     96,
			wantX:   -1700, wantY: 80, wantW: 1200, wantH: 768,
		},
		{
			name:   "top extended monitor with negative Y preserves position",
			saved:  true,
			savedX: 200, savedY: -950, savedW: 1200, savedH: 768,
			work:    windowRect{Left: 0, Top: -1080, Right: 1920, Bottom: 0},
			hasWork: true,
			dpi:     96,
			wantX:   200, wantY: -950, wantW: 1200, wantH: 768,
		},
		{
			name:   "partially off right edge clamps inside extended monitor",
			saved:  true,
			savedX: 3000, savedY: 100, savedW: 1200, savedH: 768,
			work:    windowRect{Left: 1920, Top: 0, Right: 3840, Bottom: 1040},
			hasWork: true,
			dpi:     96,
			wantX:   2640, wantY: 100, wantW: 1200, wantH: 768,
		},
		{
			name:   "saved bounds on disconnected monitor centers on current monitor",
			saved:  true,
			savedX: 2020, savedY: 100, savedW: 1200, savedH: 768,
			work:    windowRect{Left: 0, Top: 0, Right: 1920, Bottom: 1040},
			hasWork: true,
			dpi:     96,
			wantX:   360, wantY: 136, wantW: 1200, wantH: 768,
		},
		{
			name:    "unsaved startup maximised on high DPI extended monitor centers with DPI scaling",
			saved:   false,
			work:    windowRect{Left: 2560, Top: 0, Right: 5120, Bottom: 1380},
			hasWork: true,
			dpi:     144,
			wantX:   2940, wantY: 114, wantW: 1800, wantH: 1152,
		},
		{
			name:   "saved window larger than smaller monitor clamps size and position",
			saved:  true,
			savedX: 1950, savedY: 20, savedW: 2000, savedH: 1200,
			work:    windowRect{Left: 1920, Top: 0, Right: 3200, Bottom: 720},
			hasWork: true,
			dpi:     96,
			wantX:   1920, wantY: 0, wantW: 1280, wantH: 720,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			x, y, w, h := resolveNativeRestoreBounds(tc.saved, tc.savedX, tc.savedY, tc.savedW, tc.savedH, tc.work, tc.hasWork, tc.dpi)
			if x != tc.wantX || y != tc.wantY || w != tc.wantW || h != tc.wantH {
				t.Fatalf("got (%d, %d, %d, %d), want (%d, %d, %d, %d)",
					x, y, w, h, tc.wantX, tc.wantY, tc.wantW, tc.wantH)
			}
		})
	}
}
