package cmds

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestParseLogStatsIndexDate(t *testing.T) {
	cases := map[string]string{
		"spring-boot-logs-2026.12.14":        "2026-12-14",
		"spring-boot-logs-sls-hk-2026.12.13": "2026-12-13",
		"spring-boot-logs-2026.12.09-fixed":  "2026-12-09",
		"spring-boot-logs-2026-12-15":        "2026-12-15",
		"spring-boot-logs-current":           "",
	}
	for name, want := range cases {
		got := parseLogStatsIndexDate(name)
		if want == "" {
			if !got.IsZero() {
				t.Fatalf("%s 不应解析出日期，实际 %s", name, got)
			}
			continue
		}
		if got.Format("2006-01-02") != want {
			t.Fatalf("%s 解析日期=%s，期望 %s", name, got.Format("2006-01-02"), want)
		}
	}
}

func TestIndexNamesForWindowPrefersPrimaryDropsSlsReplica(t *testing.T) {
	entries := []struct{ name, date string }{
		{"spring-boot-logs-2026.12.14", "2026-12-14"},
		{"spring-boot-logs-2026.12.15", "2026-12-15"},
		{"spring-boot-logs-sls-hk-2026.12.14", "2026-12-14"},
		{"spring-boot-logs-sls-hk-2026.12.15", "2026-12-15"},
		{"spring-boot-logs-sls-hk-2026.12.16", "2026-12-16"},
	}
	c := &logStatsClient{indexCatalogOK: true}
	for _, e := range entries {
		tm, _ := time.Parse("2006-01-02", e.date)
		c.indexCatalog = append(c.indexCatalog, logStatsIndexEntry{Name: e.name, Date: tm})
	}
	c.indexCatalog = append(c.indexCatalog, logStatsIndexEntry{Name: "spring-boot-logs-static"})

	from := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	names := c.indexNamesForWindow(from, to)
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "spring-boot-logs-2026.12.14") || !strings.Contains(joined, "spring-boot-logs-2026.12.15") {
		t.Fatalf("应保留普通索引，实际 %s", joined)
	}
	if strings.Contains(joined, "sls-hk-2026.12.14") || strings.Contains(joined, "sls-hk-2026.12.15") {
		t.Fatalf("同一天已有普通索引时不应再查 sls 副本，实际 %s", joined)
	}
	if !strings.Contains(joined, "sls-hk-2026.12.16") {
		t.Fatalf("只有 sls 索引的日期仍应保留，实际 %s", joined)
	}
	if !strings.Contains(joined, "spring-boot-logs-static") {
		t.Fatalf("无日期索引应始终保留，实际 %s", joined)
	}
}

func TestScanRangesCoalescesAndSkipsEmptyWindows(t *testing.T) {
	c := &logStatsClient{indexCatalogOK: true}
	for _, ds := range []string{"2026-12-14", "2026-12-15"} {
		tm, _ := time.Parse("2006-01-02", ds)
		c.indexCatalog = append(c.indexCatalog, logStatsIndexEntry{Name: "spring-boot-logs-" + strings.ReplaceAll(ds, "-", "."), Date: tm})
	}
	loc := time.FixedZone("CST", 8*3600)
	var windows [][2]time.Time
	for d := 13; d <= 20; d++ {
		from := time.Date(2026, 12, d, 0, 0, 0, 0, loc)
		windows = append(windows, [2]time.Time{from, from.Add(24 * time.Hour)})
	}
	ranges := c.scanRanges(context.Background(), "spring-boot-logs-*", windows)
	if len(ranges) != 1 {
		t.Fatalf("本月相邻日窗口应合并为 1 个查询区间，实际 %d: %+v", len(ranges), ranges)
	}
	if !strings.Contains(ranges[0].Index, "spring-boot-logs-2026.12.14") || !strings.Contains(ranges[0].Index, "spring-boot-logs-2026.12.15") {
		t.Fatalf("合并后的索引清单不对: %s", ranges[0].Index)
	}
	if !ranges[0].From.Equal(windows[0][0]) || !ranges[0].To.Equal(windows[4][1]) {
		t.Fatalf("合并时间范围不对: %s ~ %s", ranges[0].From, ranges[0].To)
	}

	// 没有任何候选索引的窗口（未来日期）应直接跳过
	future := [][2]time.Time{{windows[7][0].Add(30 * 24 * time.Hour), windows[7][1].Add(30 * 24 * time.Hour)}}
	if got := c.scanRanges(context.Background(), "spring-boot-logs-*", future); len(got) != 0 {
		t.Fatalf("无候选索引的窗口应跳过，实际 %+v", got)
	}
}

func TestScanRangesSplitsWhenIndexCountExceedsLimit(t *testing.T) {
	c := &logStatsClient{indexCatalogOK: true}
	for i := 0; i < 25; i++ {
		d1, _ := time.Parse("2006-01-02", "2026-12-14")
		d2, _ := time.Parse("2006-01-02", "2026-12-20")
		c.indexCatalog = append(c.indexCatalog,
			logStatsIndexEntry{Name: "idx-a-" + string(rune('a'+i)) + "-2026.12.14", Date: d1},
			logStatsIndexEntry{Name: "idx-b-" + string(rune('a'+i)) + "-2026.12.20", Date: d2})
	}
	w1 := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	w2 := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	ranges := c.scanRanges(context.Background(), "idx-*", [][2]time.Time{{w1, w1.Add(time.Hour)}, {w2, w2.Add(time.Hour)}})
	if len(ranges) != 2 {
		t.Fatalf("两窗各 25 个索引，超过上限应拆成 2 段，实际 %d", len(ranges))
	}
}

func TestGroupSQLTraceWindowsSpanLimit(t *testing.T) {
	base := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	var windows []sqlTraceWindow
	for i := 0; i < 7; i++ {
		from := base.AddDate(0, 0, i)
		windows = append(windows, sqlTraceWindow{TraceID: "t", From: from, To: from.Add(20 * time.Second)})
	}
	groups := groupSQLTraceWindows(windows)
	if len(groups) != 3 {
		t.Fatalf("7 个逐日任务窗按 72h 上限应分 3 组，实际 %d", len(groups))
	}
	if len(groups[0].Windows) != 3 || len(groups[1].Windows) != 3 || len(groups[2].Windows) != 1 {
		t.Fatalf("分组窗口数不对: %d/%d/%d", len(groups[0].Windows), len(groups[1].Windows), len(groups[2].Windows))
	}
	for _, g := range groups {
		if g.To.Sub(g.From) > sqlMetaGroupSpan+time.Minute {
			t.Fatalf("分组跨度超过 72h: %s ~ %s", g.From, g.To)
		}
	}
}
