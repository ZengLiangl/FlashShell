package cmds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// --sql-table 的日志取数优化。
//
// 现场日志有两个特点：
//  1. 一条 INSERT 的 Preparing / Parameters 正文都很长（Preparing 约 156KB，
//     Parameters 可达 512KB），而 Parameters 被采集侧按单行 512KB 截断；
//  2. traceId 会被同一线程的日常任务反复复用，按 traceId 扫整周会命中上万条
//     无关日志，并把数 MB 的正文全部下载回来。
//
// 所以 Preparing 只取脚本字段里的「日志头 + 行数」；Parameters 只在每个批次
// 实际出现前后的短时间窗内查，并先用脚本字段拿到长度与日志头，超过采集上限的
// 行只标记截断，不再下载完整 512KB 正文。

const (
	sqlTraceWindowGap  = 2 * time.Minute
	sqlTraceWindowPad  = 10 * time.Second
	sqlTraceWindowSize = 16
	sqlMetaGroupSpan   = 72 * time.Hour
	sqlMGetChunk       = 200
	// 日志采集单行上限 512KB；观测到落盘长度为 524287/524288。
	sqlParamsTruncatedLen = 512*1024 - 64
)

// 返回 "原文字符数|(?"出现次数|日志头"；日志头截到 VALUES 之后，足够解析列名。
const sqlPreparingMetaScript = `def m = params._source[params.field];
if (m == null) { return '0|0|'; }
def n = 0;
def i = m.indexOf('(?');
while (i >= 0) { n++; i = m.indexOf('(?', i + 2); }
def end = m.length();
def v = m.indexOf(') VALUES');
if (v >= 0) { end = v + 8; } else {
  v = m.indexOf('VALUES');
  if (v >= 0) { end = v + 6; } else if (end > 4096) { end = 4096; }
}
if (end > m.length()) { end = m.length(); }
return '' + m.length() + '|' + n + '|' + m.substring(0, end);`

// 返回 "原文字符数|日志头前 512 字符"；日志头里已包含正文时间、traceId、线程与 Parameters:。
const sqlParamsMetaScript = `def m = params._source[params.field];
if (m == null) { return '0|'; }
def end = m.length() > 512 ? 512 : m.length();
return '' + m.length() + '|' + m.substring(0, end);`

type sqlTraceWindow struct {
	TraceID string
	Thread  string
	From    time.Time
	To      time.Time
}

type logStatsCompactHit struct {
	ID     string
	Index  string
	TS     string
	Fields map[string]json.RawMessage
	Info   string
}

// buildSQLTraceWindows 把 Preparing 命中按 (traceId, 线程) 聚成连续批次时间窗。
// 普通索引与 sls 副本索引里的 @timestamp 可能相差数小时，保留全部 Preparing
// 命中即可得到两个时间窗，两边都能查到对应的 Parameters 副本。
func buildSQLTraceWindows(hits []logStatsHit) []sqlTraceWindow {
	type key struct {
		trace  string
		thread string
	}
	groups := make(map[key][]time.Time)
	var order []key
	for _, h := range hits {
		trace, thread := h.Trace, ""
		if m := reLogLinePrefix.FindStringSubmatch(h.Raw); m != nil {
			if trace == "" {
				trace = m[2]
			}
			thread = m[3]
		}
		if trace == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, h.TS)
		if err != nil {
			continue
		}
		k := key{trace: trace, thread: thread}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], ts)
	}

	var out []sqlTraceWindow
	for _, k := range order {
		times := groups[k]
		sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
		start, prev := times[0], times[0]
		flush := func(a, b time.Time) {
			out = append(out, sqlTraceWindow{
				TraceID: k.trace,
				Thread:  k.thread,
				From:    a.Add(-sqlTraceWindowPad),
				To:      b.Add(sqlTraceWindowPad),
			})
		}
		for _, t := range times[1:] {
			if t.Sub(prev) > sqlTraceWindowGap {
				flush(start, prev)
				start = t
			}
			prev = t
		}
		flush(start, prev)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].From.Equal(out[j].From) {
			return out[i].From.Before(out[j].From)
		}
		return out[i].TraceID < out[j].TraceID
	})
	return out
}

// buildSQLParamsMetaQuery 一次查询多个批次时间窗里的 Parameters 元数据。
// classes 非空时限定 logger 类名，把同一 traceId/线程窗口里 SELECT 等语句的 Parameters 排除掉。
func buildSQLParamsMetaQuery(field, timeField string, windows []sqlTraceWindow, classes ...string) map[string]any {
	should := make([]any, 0, len(windows))
	globalFrom, globalTo := windows[0].From, windows[0].To
	for _, w := range windows {
		if w.From.Before(globalFrom) {
			globalFrom = w.From
		}
		if w.To.After(globalTo) {
			globalTo = w.To
		}
		should = append(should, map[string]any{
			"bool": map[string]any{
				"filter": []any{
					map[string]any{
						"range": map[string]any{
							timeField: map[string]any{
								"gte": w.From.Format(time.RFC3339Nano),
								"lte": w.To.Format(time.RFC3339Nano),
							},
						},
					},
				},
				"must": []any{
					map[string]any{"match_phrase": map[string]any{field: w.TraceID}},
				},
			},
		})
	}
	must := []any{
		map[string]any{"match_phrase": map[string]any{field: "Parameters"}},
	}
	if len(classes) > 0 {
		classShould := make([]any, 0, len(classes))
		for _, cls := range classes {
			cls = strings.TrimSpace(cls)
			if cls == "" {
				continue
			}
			classShould = append(classShould, map[string]any{"match_phrase": map[string]any{field: cls}})
		}
		if len(classShould) == 1 {
			must = append(must, classShould[0])
		} else if len(classShould) > 1 {
			must = append(must, map[string]any{
				"bool": map[string]any{"should": classShould, "minimum_should_match": 1},
			})
		}
	}
	return map[string]any{
		"bool": map[string]any{
			"filter": []any{
				map[string]any{
					"range": map[string]any{
						timeField: map[string]any{
							"gte": globalFrom.Format(time.RFC3339Nano),
							"lte": globalTo.Format(time.RFC3339Nano),
						},
					},
				},
			},
			"must":                 must,
			"should":               should,
			"minimum_should_match": 1,
		},
	}
}

func (c *logStatsClient) logField() string {
	if c.spec.Field != "" {
		return c.spec.Field
	}
	return logStatsDefaultField
}

func (c *logStatsClient) timeField() string {
	if c.spec.TimeField != "" {
		return c.spec.TimeField
	}
	return logStatsDefaultTimeField
}

func compactFieldString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var arr []string
	if json.Unmarshal(raw, &arr) == nil && len(arr) > 0 {
		return arr[0]
	}
	return ""
}

// scanCompactOnce 用 script_fields 取紧凑元数据，不返回 _source。
func (c *logStatsClient) scanCompactOnce(ctx context.Context, index string, query map[string]any, script string, onHit func(logStatsCompactHit) bool) (int, error) {
	seen := 0
	var searchAfter []any
	sortBody := logStatsSortWithTiebreaker(c.spec)

	for {
		body := map[string]any{
			"size":             c.spec.PageSize,
			"track_total_hits": false,
			"_source":          false,
			"docvalue_fields":  []string{c.timeField()},
			"script_fields": map[string]any{
				"info": map[string]any{
					"script": map[string]any{
						"lang":   "painless",
						"source": script,
						"params": map[string]any{"field": c.logField()},
					},
				},
			},
			"query": query,
			"sort":  sortBody,
		}
		if len(searchAfter) > 0 {
			body["search_after"] = searchAfter
		}

		data, status, err := c.call(ctx, http.MethodPost, "/"+index+"/_search", body)
		if err != nil {
			return seen, &logStatsHTTPError{Endpoint: c.endpoint, Cause: err}
		}
		if status >= 300 {
			return seen, &logStatsHTTPError{Endpoint: c.endpoint, Status: status, Body: string(data)}
		}

		var out struct {
			TimedOut bool           `json:"timed_out"`
			Shards   logStatsShards `json:"_shards"`
			Hits     struct {
				Hits []struct {
					ID     string                     `json:"_id"`
					Index  string                     `json:"_index"`
					Fields map[string]json.RawMessage `json:"fields"`
					Sort   []any                      `json:"sort"`
				} `json:"hits"`
			} `json:"hits"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return seen, fmt.Errorf("解析紧凑查询结果失败: %v（%s）", err, snippet(data))
		}
		if reason := (logStatsPage{Shards: out.Shards}).PartialFailure(); reason != "" {
			if c.partialReason == "" {
				c.partialReason = reason
			}
		}
		if out.TimedOut {
			c.partialReason = "ES 查询超时（timed_out）"
		}
		if len(out.Hits.Hits) == 0 {
			return seen, nil
		}

		for _, h := range out.Hits.Hits {
			seen++
			if seen > c.spec.MaxDocs {
				c.truncated = true
				return seen, nil
			}
			ts := compactFieldString(h.Fields[c.timeField()])
			if ts == "" && len(h.Sort) > 0 {
				if ms, ok := h.Sort[0].(float64); ok {
					ts = time.UnixMilli(int64(ms)).UTC().Format(time.RFC3339Nano)
				}
			}
			compact := logStatsCompactHit{
				ID:     h.ID,
				Index:  h.Index,
				TS:     ts,
				Fields: h.Fields,
				Info:   compactFieldString(h.Fields["info"]),
			}
			if !onHit(compact) {
				return seen, nil
			}
		}

		last := out.Hits.Hits[len(out.Hits.Hits)-1].Sort
		if len(last) == 0 || len(out.Hits.Hits) < c.spec.PageSize {
			return seen, nil
		}
		searchAfter = last
		if err := ctx.Err(); err != nil {
			return seen, err
		}
	}
}

func (c *logStatsClient) scanCompactFor(ctx context.Context, index string, query map[string]any, script string, onHit func(logStatsCompactHit) bool) (int, error) {
	delivered, err := c.scanCompactOnce(ctx, index, query, script, onHit)
	if err == nil {
		return delivered, nil
	}
	var httpErr *logStatsHTTPError
	if delivered == 0 && c.endpoint != "es" && errors.As(err, &httpErr) && httpErr.proxyTimeout() {
		if serr := c.switchToES("Kibana 代理超时，已自动改走 ES 直连"); serr == nil {
			return c.scanCompactOnce(ctx, index, query, script, onHit)
		}
	}
	return delivered, err
}

func parseSQLPreparingInfo(info string) (prefix string, rows int, ok bool) {
	parts := strings.SplitN(info, "|", 3)
	if len(parts) != 3 {
		return "", 0, false
	}
	rows, _ = strconv.Atoi(parts[1])
	return parts[2], rows, true
}

func parseSQLParamsInfo(info string) (msgLen int, prefix string, ok bool) {
	parts := strings.SplitN(info, "|", 2)
	if len(parts) != 2 {
		return 0, "", false
	}
	n, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, "", false
	}
	return n, parts[1], true
}

// scanSQLPreparing 只下载 Preparing 的日志头与行数，不再拉取完整的占位符长正文。
func (c *logStatsClient) scanSQLPreparing(ctx context.Context, index, prepQuery string) ([]logStatsHit, error) {
	var out []logStatsHit
	ranges := c.scanRanges(ctx, index, logStatsWindows(c.spec.From, c.spec.To, c.spec.Chunk))
	for _, rg := range ranges {
		query := c.buildQueryForQuery(rg.From, rg.To, prepQuery)
		_, err := c.scanCompactFor(ctx, rg.Index, query, sqlPreparingMetaScript, func(ch logStatsCompactHit) bool {
			prefix, rows, ok := parseSQLPreparingInfo(ch.Info)
			if !ok || !strings.Contains(prefix, "Preparing:") {
				return true
			}
			// parseSQLInsertPreparing 用 "(?" 的个数推断批次行数；
			// 用等量占位符补回行数信息，Raw 保持在几 KB 而不是 150KB+。
			raw := prefix
			if rows > 0 {
				raw += strings.Repeat("(?)", rows)
			}
			out = append(out, logStatsHit{ID: ch.ID, Index: ch.Index, TS: ch.TS, Raw: raw})
			return true
		})
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

type sqlTraceWindowGroup struct {
	Day     string
	From    time.Time
	To      time.Time
	Windows []sqlTraceWindow
}

// groupSQLTraceWindows 把批次时间窗按最近 72 小时分组，每组最多 sqlTraceWindowSize 个。
// 这样本月跨度下不会每条任务都发一次 ES 请求，同时每组也只落到相邻几天的少量索引。
func groupSQLTraceWindows(windows []sqlTraceWindow) []sqlTraceWindowGroup {
	groups := make([]sqlTraceWindowGroup, 0, len(windows))
	for _, w := range windows {
		day := w.From.Add(sqlTraceWindowPad).UTC().Format("2006-01-02")
		if len(groups) == 0 ||
			len(groups[len(groups)-1].Windows) >= sqlTraceWindowSize ||
			w.To.Sub(groups[len(groups)-1].From) > sqlMetaGroupSpan {
			groups = append(groups, sqlTraceWindowGroup{Day: day, From: w.From, To: w.To})
		}
		g := &groups[len(groups)-1]
		if w.From.Before(g.From) {
			g.From = w.From
		}
		if w.To.After(g.To) {
			g.To = w.To
		}
		g.Windows = append(g.Windows, w)
	}
	return groups
}

type logStatsMGetDoc struct {
	Index  string
	ID     string
	Found  bool
	Source map[string]any
}

func (c *logStatsClient) mgetDocs(ctx context.Context, docs []map[string]string) ([]logStatsMGetDoc, error) {
	data, status, err := c.call(ctx, http.MethodPost, "/_mget", map[string]any{"docs": docs})
	if err != nil {
		return nil, &logStatsHTTPError{Endpoint: c.endpoint, Cause: err}
	}
	if status >= 300 {
		return nil, &logStatsHTTPError{Endpoint: c.endpoint, Status: status, Body: string(data)}
	}
	var out struct {
		Docs []struct {
			Index  string          `json:"_index"`
			ID     string          `json:"_id"`
			Found  bool            `json:"found"`
			Source map[string]any  `json:"_source"`
			Error  json.RawMessage `json:"error"`
		} `json:"docs"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("解析 _mget 响应失败: %v（%s）", err, snippet(data))
	}
	res := make([]logStatsMGetDoc, 0, len(out.Docs))
	for _, d := range out.Docs {
		if len(d.Error) > 0 && string(d.Error) != "null" {
			return nil, fmt.Errorf("读取 Parameters 文档 %s/%s 失败: %s", d.Index, d.ID, snippet(d.Error))
		}
		res = append(res, logStatsMGetDoc{Index: d.Index, ID: d.ID, Found: d.Found, Source: d.Source})
	}
	return res, nil
}

// scanSQLParameters 在 Preparing 批次前后的短时间窗内查 Parameters。
// skipTruncated=true 时，512KB 截断行只取日志头并标记 Truncated，不下载 512KB 正文。
func (c *logStatsClient) scanSQLParameters(ctx context.Context, index string, prepHits []logStatsHit, skipTruncated bool) ([]logStatsHit, error) {
	windows := buildSQLTraceWindows(prepHits)
	if len(windows) == 0 {
		return nil, nil
	}

	classSet := make(map[string]struct{})
	for _, h := range prepHits {
		if cls := sqlLogLineClass(h.Raw); cls != "" {
			classSet[cls] = struct{}{}
		}
	}
	classes := make([]string, 0, len(classSet))
	for cls := range classSet {
		classes = append(classes, cls)
	}
	sort.Strings(classes)

	var compactHits []logStatsCompactHit
	for _, g := range groupSQLTraceWindows(windows) {
		groupIndex, ok := c.indexForWindow(ctx, index, g.From, g.To)
		if !ok {
			continue
		}
		query := buildSQLParamsMetaQuery(c.logField(), c.timeField(), g.Windows, classes...)
		_, err := c.scanCompactFor(ctx, groupIndex, query, sqlParamsMetaScript, func(ch logStatsCompactHit) bool {
			compactHits = append(compactHits, ch)
			return true
		})
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}

	var out []logStatsHit
	var fetchDocs []map[string]string
	seenPayload := make(map[string]struct{})
	for _, ch := range compactHits {
		msgLen, prefix, ok := parseSQLParamsInfo(ch.Info)
		if !ok || !strings.Contains(prefix, "Parameters:") {
			continue
		}
		if len(classes) > 0 {
			if cls := sqlLogLineClass(prefix); cls != "" {
				if _, allowed := classSet[cls]; !allowed {
					continue
				}
			}
		}
		// prefix 由正文日志时间/线程/类名 + Parameters 开头组成；同一条日志的普通索引与
		// sls 副本 prefix 完全相同，按 prefix 去重可让每个批次只取一份完整正文。
		if _, dup := seenPayload[prefix]; dup {
			continue
		}
		seenPayload[prefix] = struct{}{}
		if skipTruncated && msgLen >= sqlParamsTruncatedLen {
			out = append(out, logStatsHit{
				ID:        ch.ID,
				Index:     ch.Index,
				TS:        ch.TS,
				Raw:       prefix + " ...<truncated>",
				Truncated: true,
			})
			continue
		}
		fetchDocs = append(fetchDocs, map[string]string{"_index": ch.Index, "_id": ch.ID})
	}

	for start := 0; start < len(fetchDocs); start += sqlMGetChunk {
		end := min(start+sqlMGetChunk, len(fetchDocs))
		batch := fetchDocs[start:end]
		docs, err := c.mgetDocs(ctx, batch)
		if err != nil {
			var httpErr *logStatsHTTPError
			if c.endpoint != "es" && errors.As(err, &httpErr) && httpErr.proxyTimeout() {
				if c.switchToES("Kibana 代理超时，已自动改走 ES 直连") == nil {
					docs, err = c.mgetDocs(ctx, batch)
				}
			}
		}
		if err != nil {
			return nil, err
		}
		for _, doc := range docs {
			if !doc.Found || doc.Source == nil {
				continue
			}
			raw := logStatsDocString(doc.Source, c.logField())
			if raw == "" || !strings.Contains(raw, "Parameters:") {
				continue
			}
			out = append(out, logStatsHit{
				ID:    doc.ID,
				Index: doc.Index,
				TS:    logStatsDocString(doc.Source, c.timeField()),
				Raw:   raw,
			})
		}
	}
	return out, nil
}

// dedupSQLHits 合并 Preparing 与 Parameters，并按正文内容去重（普通索引与 sls 副本会重复采集）。
func dedupSQLHits(prepHits, paramHits []logStatsHit) []logStatsHit {
	seen := make(map[string]struct{}, len(prepHits)+len(paramHits))
	out := make([]logStatsHit, 0, len(prepHits)+len(paramHits))
	add := func(list []logStatsHit) {
		for _, h := range list {
			key := h.Raw
			if key == "" {
				key = h.Index + "\x00" + h.ID
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, h)
		}
	}
	add(prepHits)
	add(paramHits)
	return out
}
