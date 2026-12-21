package cmds

import (
	"strings"
	"testing"
	"time"
)

func TestBuildSQLTraceWindowsClustersByGap(t *testing.T) {
	hits := []logStatsHit{
		{TS: "2026-12-14T02:00:03Z", Raw: "2026-12-14 02:00:03.639 443472967917 [acquiring-thread-7] DEBUG x - Preparing: INSERT INTO t VALUES"},
		{TS: "2026-12-14T02:00:05Z", Raw: "2026-12-14 02:00:05.105 443472967917 [acquiring-thread-7] DEBUG x - Preparing: INSERT INTO t VALUES"},
		{TS: "2026-12-14T02:10:00Z", Raw: "2026-12-14 02:10:00.100 443472967917 [acquiring-thread-7] DEBUG x - Preparing: INSERT INTO t VALUES"},
		// sls 副本时间平移 -8h，必须单独成窗，否则参数会漏查
		{TS: "2026-12-13T18:00:03Z", Raw: "2026-12-14 02:00:03.639 443472967917 [acquiring-thread-7] DEBUG x - Preparing: INSERT INTO t VALUES"},
	}
	windows := buildSQLTraceWindows(hits)
	if len(windows) != 3 {
		t.Fatalf("应聚成 3 个时间窗（两次任务 + sls 平移副本），实际 %d: %+v", len(windows), windows)
	}
	first := windows[0]
	if !first.From.Equal(time.Date(2026, 12, 13, 17, 59, 53, 0, time.UTC)) || !first.To.Equal(time.Date(2026, 12, 13, 18, 0, 13, 0, time.UTC)) {
		t.Fatalf("第一个窗口应为 18:00:03±10s，实际 %s ~ %s", first.From, first.To)
	}
}

func TestBuildSQLParamsMetaQuery(t *testing.T) {
	from := time.Date(2026, 12, 14, 1, 59, 53, 0, time.UTC)
	to := time.Date(2026, 12, 14, 2, 0, 23, 0, time.UTC)
	q := buildSQLParamsMetaQuery("message", "@timestamp", []sqlTraceWindow{{TraceID: "443472967917", Thread: "acquiring-thread-7", From: from, To: to}})
	b := q["bool"].(map[string]any)
	if b["minimum_should_match"] != 1 {
		t.Fatalf("minimum_should_match 应为 1")
	}
	should := b["should"].([]any)
	if len(should) != 1 {
		t.Fatalf("应有 1 个 should 子句，实际 %d", len(should))
	}
	inner := should[0].(map[string]any)["bool"].(map[string]any)
	must := inner["must"].([]any)[0].(map[string]any)["match_phrase"].(map[string]any)["message"]
	if must != "443472967917" {
		t.Fatalf("子句应限定 traceId，实际 %v", must)
	}
	filter := inner["filter"].([]any)[0].(map[string]any)["range"].(map[string]any)["@timestamp"].(map[string]any)
	if filter["gte"] != from.Format(time.RFC3339Nano) || filter["lte"] != to.Format(time.RFC3339Nano) {
		t.Fatalf("子句时间窗不对: %v", filter)
	}
}

func TestBuildSQLParamsMetaQueryMultipleWindows(t *testing.T) {
	from := time.Date(2026, 12, 14, 1, 59, 53, 0, time.UTC)
	to := time.Date(2026, 12, 14, 2, 0, 23, 0, time.UTC)
	q := buildSQLParamsMetaQuery("message", "@timestamp", []sqlTraceWindow{
		{TraceID: "111", From: from, To: to},
		{TraceID: "222", From: from.Add(-8 * time.Hour), To: to.Add(-8 * time.Hour)},
	})
	b := q["bool"].(map[string]any)
	if len(b["should"].([]any)) != 2 {
		t.Fatalf("两个时间窗应生成两个 should 子句")
	}
	must := b["must"].([]any)
	if len(must) != 1 {
		t.Fatalf("未指定类名时 must 应只有 Parameters 一个条件，实际 %d", len(must))
	}
}

func TestBuildSQLParamsMetaQueryAddsClassFilter(t *testing.T) {
	from := time.Date(2026, 12, 14, 1, 59, 53, 0, time.UTC)
	to := time.Date(2026, 12, 14, 2, 0, 23, 0, time.UTC)
	q := buildSQLParamsMetaQuery("message", "@timestamp", []sqlTraceWindow{
		{TraceID: "443472967917", From: from, To: to},
	}, "c.g.s.m.S.insertBatchSomeColumn")
	b := q["bool"].(map[string]any)
	must := b["must"].([]any)
	if len(must) != 2 {
		t.Fatalf("指定单个类名时 must 应有两个条件，实际 %d", len(must))
	}
	cls := must[1].(map[string]any)["match_phrase"].(map[string]any)["message"]
	if cls != "c.g.s.m.S.insertBatchSomeColumn" {
		t.Fatalf("类名过滤条件不对: %v", cls)
	}
}

func TestSQLLogLineClass(t *testing.T) {
	line := "2026-12-14 02:00:03.866 443472967917 [acquiring-thread-7] DEBUG c.g.s.m.S.insertBatchSomeColumn - [debug,135] - ==> Parameters: 1(Long)"
	if got := sqlLogLineClass(line); got != "c.g.s.m.S.insertBatchSomeColumn" {
		t.Fatalf("类名提取错误: %q", got)
	}
	selectLine := "2026-12-14 02:00:00.138 760102799429 [acquiring-thread-6] DEBUG c.g.s.m.S.selectCount - [debug,135] - ==> Parameters: 20261213(String)"
	if got := sqlLogLineClass(selectLine); got != "c.g.s.m.S.selectCount" {
		t.Fatalf("SELECT 类名提取错误: %q", got)
	}
	if got := sqlLogLineClass("plain message"); got != "" {
		t.Fatalf("非标准日志应返回空类名，实际 %q", got)
	}
}

func TestBuildSQLBatchesTruncatedAndDedup(t *testing.T) {
	prep1 := "2026-12-14 02:00:03.639 443472967917 [acquiring-thread-7] DEBUG c.g.s.m.S.insertBatchSomeColumn - [debug,135] - ==>  Preparing: INSERT INTO t_settle_flow (id,amount,currency) VALUES (?,?,?), (?,?,?)"
	param1 := "2026-12-14 02:00:03.866 443472967917 [acquiring-thread-7] DEBUG c.g.s.m.S.insertBatchSomeColumn - [debug,135] - ==> Parameters: 1(Long), 100.50(BigDecimal), CNY(String), 2(Long), 200.50(BigDecimal), USD(String)"
	prep2 := "2026-12-14 02:00:05.105 443472967917 [acquiring-thread-7] DEBUG c.g.s.m.S.insertBatchSomeColumn - [debug,135] - ==>  Preparing: INSERT INTO t_settle_flow (id,amount,currency) VALUES (?,?,?), (?,?,?)"
	truncated2 := "2026-12-14 02:00:05.323 443472967917 [acquiring-thread-7] DEBUG c.g.s.m.S.insertBatchSomeColumn - [debug,135] - ==> Parameters: 3(Long), 300.50(BigDecimal) ...<truncated>"

	hits := []logStatsHit{
		{ID: "a1", Index: "spring-boot-logs-2026.12.14", Raw: prep1},
		{ID: "b1", Index: "spring-boot-logs-sls-hk-2026.12.13", Raw: prep1}, // 重复采集副本
		{ID: "a2", Index: "spring-boot-logs-2026.12.14", Raw: param1},
		{ID: "b2", Index: "spring-boot-logs-sls-hk-2026.12.13", Raw: param1},
		{ID: "a3", Index: "spring-boot-logs-2026.12.14", Raw: prep2},
		{ID: "a4", Index: "spring-boot-logs-2026.12.14", Raw: truncated2, Truncated: true},
		{ID: "b4", Index: "spring-boot-logs-sls-hk-2026.12.13", Raw: truncated2, Truncated: true},
	}

	batches, anyTruncated := buildSQLBatches(hits, "t_settle_flow")
	if len(batches) != 2 {
		t.Fatalf("应配成 2 个批次（去重后），实际 %d", len(batches))
	}
	if !anyTruncated || !batches[1].Truncated {
		t.Fatalf("第二批应被标记为截断: %+v", batches)
	}
	if batches[0].Truncated {
		t.Fatalf("第一批完整，不应标记截断")
	}

	agg := aggregateSQLBatchesOpt(batches, "amount", "currency", "", true)
	if agg.Batches != 2 || agg.TruncatedBatches != 1 || !agg.SkippedTruncated {
		t.Fatalf("汇总截断统计不对: %+v", agg)
	}
	if agg.Rows != 2 || agg.TotalCount != 2 {
		t.Fatalf("默认应只汇总完整批次 2 行，实际 rows=%d total=%d", agg.Rows, agg.TotalCount)
	}
	if got := formatRat(agg.TotalByCur["CNY"].Amount); !strings.Contains(got, "100.5") {
		t.Fatalf("CNY 金额解析错误: %q", got)
	}
}

func TestDedupSQLHitsByContent(t *testing.T) {
	p := []logStatsHit{{Index: "normal", Raw: "prep"}}
	q := []logStatsHit{
		{Index: "normal", Raw: "param"},
		{Index: "sls", Raw: "param"},
		{Index: "normal", Raw: "param2"},
	}
	out := dedupSQLHits(p, q)
	if len(out) != 3 {
		t.Fatalf("应按正文去重得到 3 条，实际 %d", len(out))
	}
}

func TestParseCompactInfo(t *testing.T) {
	prefix, rows, ok := parseSQLPreparingInfo("156601|2000|2026-12-14 02:00:03.639 443 [t] Preparing: INSERT INTO x")
	if !ok || prefix == "" || rows != 2000 {
		t.Fatalf("Preparing 元数据解析失败: %q %d %v", prefix, rows, ok)
	}
	n, pre, ok := parseSQLParamsInfo("524288|2026-12-14 02:00:03.866 443 [t] ==> Parameters: a|b")
	if !ok || n != 524288 || !strings.Contains(pre, "Parameters:") {
		t.Fatalf("Parameters 元数据解析失败: %d %q %v", n, pre, ok)
	}
}
