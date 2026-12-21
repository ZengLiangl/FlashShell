package cmds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// 索引按天命名（如 spring-boot-logs-2026.12.14、spring-boot-logs-sls-hk-2026.12.14），
// 但查询用的数据视图模式（spring-boot-logs-*）会把所有日期的索引都匹配上。
// 范围一大（本月/近2月），每个 24h 窗口都扫全部 30+ 个分片，窗口一多就撞上总超时。
// 这里一次性拉取实际索引名，按窗口时间挑出真正可能命中的索引（含 ±1 天时区余量）。

type logStatsIndexEntry struct {
	Name string
	Date time.Time // UTC 零点；零值表示名字里没有日期，始终保留
}

// 单次 ES 查询最多涉及的索引数。月跨度通常是 30~40 个日索引，合并成一次查询
// 比逐日 30 次请求快得多；跨度继续增大时再按索引数拆成多段，避免一次扫过多分片。
const logStatsMaxIndicesPerScan = 40

type logStatsScanRange struct {
	From  time.Time
	To    time.Time
	Index string
}

var logStatsIndexDatePattern = regexp.MustCompile(`(?:19|20)\d{2}[.\-]\d{2}[.\-]\d{2}`)

func parseLogStatsIndexDate(name string) time.Time {
	raw := logStatsIndexDatePattern.FindString(name)
	if raw == "" {
		return time.Time{}
	}
	t, err := time.Parse("2006.01.02", strings.ReplaceAll(raw, "-", "."))
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func dateOnlyUTC(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// loadIndexCatalog 调 ES _cat/indices 拿具体索引名。
// Kibana console proxy 不透传 _cat 接口，所以走 ES 直连（优先 --es-url，否则同主机 9200）；
// 失败就安静退回原索引模式，不影响原本能跑通的查询。
func (c *logStatsClient) loadIndexCatalog(ctx context.Context, pattern string) {
	if c.indexCatalogTried {
		return
	}
	c.indexCatalogTried = true
	if !strings.ContainsAny(pattern, "*?") {
		return
	}

	base := strings.TrimSuffix(strings.TrimSpace(c.spec.ESURL), "/")
	if base == "" {
		u, err := url.Parse(c.spec.BaseURL)
		if err != nil {
			return
		}
		scheme := u.Scheme
		if scheme == "" {
			scheme = "http"
		}
		host := u.Hostname()
		if host == "" {
			return
		}
		base = fmt.Sprintf("%s://%s:9200", scheme, host)
	}
	target := base + "/_cat/indices/" + url.PathEscape(pattern) + "?format=json&h=index&expand_wildcards=open"
	catCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	data, status, err := c.doRequest(catCtx, http.MethodGet, target, nil)
	if err != nil || status >= 300 {
		return
	}
	var rows []struct {
		Index string `json:"index"`
	}
	if json.Unmarshal(data, &rows) != nil {
		return
	}
	entries := make([]logStatsIndexEntry, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, r := range rows {
		name := strings.TrimSpace(r.Index)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		entries = append(entries, logStatsIndexEntry{Name: name, Date: parseLogStatsIndexDate(name)})
	}
	if len(entries) == 0 {
		return
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	c.indexCatalog = entries
	c.indexCatalogOK = true
	// 能直连 ES 拿到索引清单，说明 9200 可用：后续查询优先走 ES 直连，
	// 避免每次都绕 Kibana console proxy 多一层转发（实测单次查询可差数倍）。
	if c.endpoint != "es" {
		_ = c.switchToES("直连 ES 可用，已优先使用")
	}
}

// indexNamesForWindow 返回该时间窗可能命中的具体索引名。
func (c *logStatsClient) indexNamesForWindow(from, to time.Time) []string {
	if !c.indexCatalogOK {
		return nil
	}
	// 索引后缀按 @timestamp 的 UTC 日期命名；窗口两端各留 1 天时区余量。
	start := dateOnlyUTC(from.UTC()).AddDate(0, 0, -1)
	end := dateOnlyUTC(to.UTC()).AddDate(0, 0, 1)
	type bucket struct {
		primary  []string // 非 -sls- 副本索引
		fallback []string
	}
	buckets := make(map[string]*bucket)
	var order []string
	var undated []string
	for _, e := range c.indexCatalog {
		if e.Date.IsZero() {
			undated = append(undated, e.Name)
			continue
		}
		if e.Date.Before(start) || e.Date.After(end) {
			continue
		}
		key := e.Date.Format("2006-01-02")
		b := buckets[key]
		if b == nil {
			b = &bucket{}
			buckets[key] = b
			order = append(order, key)
		}
		if strings.Contains(strings.ToLower(e.Name), "-sls-") {
			b.fallback = append(b.fallback, e.Name)
		} else {
			b.primary = append(b.primary, e.Name)
		}
	}
	// 普通日索引与 sls 副本索引会重复采集同一条日志；同一天有普通索引时只用普通索引，
	// 没有普通索引（或只有 sls 索引）时再退回 sls，避免重复读取 512KB 大正文。
	names := make([]string, 0, 8)
	names = append(names, undated...)
	for _, key := range order {
		b := buckets[key]
		if len(b.primary) > 0 {
			names = append(names, b.primary...)
		} else {
			names = append(names, b.fallback...)
		}
	}
	return names
}

// scanRanges 把细粒度时间窗合并成少量 ES 查询区间：
//   - 索引清单可用时，相邻窗口涉及的索引去重后不超过 logStatsMaxIndicesPerScan 就合并；
//     没有任何候选索引的窗口直接跳过（例如本月中尚未到来的日期）。
//   - 索引清单不可用（直连 ES 不通/索引名不带日期）时，退回原来的逐窗查询。
func (c *logStatsClient) scanRanges(ctx context.Context, pattern string, windows [][2]time.Time) []logStatsScanRange {
	if len(windows) == 0 {
		return nil
	}
	if !strings.ContainsAny(pattern, "*?") {
		return []logStatsScanRange{{From: windows[0][0], To: windows[len(windows)-1][1], Index: pattern}}
	}
	if !c.indexCatalogOK {
		c.loadIndexCatalog(ctx, pattern)
	}
	if !c.indexCatalogOK {
		out := make([]logStatsScanRange, 0, len(windows))
		for _, win := range windows {
			out = append(out, logStatsScanRange{From: win[0], To: win[1], Index: pattern})
		}
		return out
	}

	var out []logStatsScanRange
	var curNames []string
	curSet := make(map[string]struct{})
	var curFrom, curTo time.Time
	flush := func() {
		if len(curNames) == 0 {
			return
		}
		out = append(out, logStatsScanRange{From: curFrom, To: curTo, Index: strings.Join(curNames, ",")})
		curNames = nil
		curSet = make(map[string]struct{})
	}
	for _, win := range windows {
		names := c.indexNamesForWindow(win[0], win[1])
		if len(names) == 0 {
			continue
		}
		added := make([]string, 0, len(names))
		for _, n := range names {
			if _, ok := curSet[n]; !ok {
				added = append(added, n)
			}
		}
		if len(curNames) > 0 && len(curSet)+len(added) > logStatsMaxIndicesPerScan {
			flush()
			added = append(added[:0], names...)
		}
		if len(curNames) == 0 {
			curFrom = win[0]
		}
		for _, n := range added {
			if _, ok := curSet[n]; ok {
				continue
			}
			curSet[n] = struct{}{}
			curNames = append(curNames, n)
		}
		curTo = win[1]
	}
	flush()
	return out
}

// indexForWindow 返回该时间窗实际需要查询的索引表达式。
// ok=false 表示没有任何索引可能覆盖这个窗口，可直接跳过该窗口。
func (c *logStatsClient) indexForWindow(ctx context.Context, pattern string, from, to time.Time) (string, bool) {
	if !strings.ContainsAny(pattern, "*?") {
		return pattern, true
	}
	if !c.indexCatalogOK {
		c.loadIndexCatalog(ctx, pattern)
	}
	if !c.indexCatalogOK {
		return pattern, true
	}
	names := c.indexNamesForWindow(from, to)
	if len(names) == 0 {
		return "", false
	}
	return strings.Join(names, ","), true
}
