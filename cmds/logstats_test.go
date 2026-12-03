package cmds

import (
	"strings"
	"testing"
)

const testLogStatsDiscoverURL = "http://kibana.example.com:5601/app/discover#/?_g=(filters:!(),refreshInterval:(pause:!t,value:60000),time:(from:now%2Fw,to:now%2Fw))&_a=(columns:!(message),filters:!(),index:'2ec92a83-2f48-4c55-8bcd-9e0856d7431f',interval:auto,query:(language:kuery,query:%22对账数据总条数%22),sort:!(!('@timestamp',desc)))"

func TestLogStatsPatternDerivedFromQueryLabel(t *testing.T) {
	spec, err := parseLogStatsArgs([]string{
		"log-stats", testLogStatsDiscoverURL,
		"--range", "本周", "--compare", "对账退单总条数",
	})
	if err != nil {
		t.Fatalf("解析参数失败: %v", err)
	}

	mainLine := "2026-11-29 02:00:01.153 800184478772 [acquiring-thread-11] INFO  c.g.s.s.i.SettleFlowServiceImpl - [reqStatementFlow,159] - 对账数据总条数：23235"
	if n, ok := extractLogStatNumber(spec.Pattern, mainLine); !ok || n != 23235 {
		t.Fatalf("主项应提取 23235，实际 n=%d ok=%v pattern=%s", n, ok, spec.PatternText)
	}

	compareLine := "2026-11-29 02:00:13.969 800184478772 [acquiring-thread-11] INFO  c.g.s.s.i.SettleFlowServiceImpl - [pullRefundOrders,241] - 对账退单总条数:141"
	if n, ok := extractLogStatNumber(spec.ComparePattern, compareLine); !ok || n != 141 {
		t.Fatalf("对比项应提取 141，实际 n=%d ok=%v pattern=%s", n, ok, spec.ComparePatternText)
	}
}

func TestLogStatsLegacyDefaultLabelStillMatches(t *testing.T) {
	spec, err := parseLogStatsArgs([]string{"log-stats", testLogStatsDiscoverURL, "--query", "订单"})
	if err != nil {
		t.Fatalf("解析参数失败: %v", err)
	}
	line := "2026-11-29 02:00:01.153 800184478772 [worker-1] INFO  Demo - 统计数量：123"
	if n, ok := extractLogStatNumber(spec.Pattern, line); !ok || n != 123 {
		t.Fatalf("兼容原有「统计数量」规则失败: n=%d ok=%v pattern=%s", n, ok, spec.PatternText)
	}
}

func TestLogStatsComplexQueryKeepsDefaultPattern(t *testing.T) {
	spec, err := parseLogStatsArgs([]string{"log-stats", testLogStatsDiscoverURL, "--query", "level:ERROR"})
	if err != nil {
		t.Fatalf("解析参数失败: %v", err)
	}
	if strings.Contains(spec.PatternText, "level") {
		t.Fatalf("KQL 查询不应被当作标签: %s", spec.PatternText)
	}
	if spec.PatternText != logStatsPatternForQuery("level:ERROR", logStatsDefaultLabel) {
		t.Fatalf("复杂查询应退回默认规则: %s", spec.PatternText)
	}
}

func TestLogStatsExplicitPatternWins(t *testing.T) {
	custom := `自定义\s*=\s*(-?\d+)`
	spec, err := parseLogStatsArgs([]string{"log-stats", testLogStatsDiscoverURL, "--pattern", custom})
	if err != nil {
		t.Fatalf("解析参数失败: %v", err)
	}
	if spec.PatternText != custom {
		t.Fatalf("显式 --pattern 应优先，实际 %q", spec.PatternText)
	}
}

func TestIsLogStatsPlainLabel(t *testing.T) {
	for _, s := range []string{"对账数据总条数", "TotalCount", "order.count", "api/v1", "foo bar"} {
		if !isLogStatsPlainLabel(s) {
			t.Fatalf("%q 应视为简单标签", s)
		}
	}
	for _, s := range []string{"", "  ", "level:ERROR", "foo AND bar*", `"phrase"`, "a(b)", "x>1"} {
		if isLogStatsPlainLabel(s) {
			t.Fatalf("%q 不应视为简单标签", s)
		}
	}
}
