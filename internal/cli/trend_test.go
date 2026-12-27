package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rebang-today/rebang-cli/internal/credentials"
	"github.com/rebang-today/rebang-cli/internal/errs"
)

// trendNow 是测试中的当前时间，比较的整点为 14、19、21、22 点。
var trendNow = time.Date(2026, 12, 27, 22, 40, 0, 0, cst)

type trendServer struct {
	mu sync.Mutex
	// ranks 是各平台各时间的榜单标题，时间为空表示实时。
	ranks map[string]map[string][]string
	// search 返回某一页的条目与是否还有更多。
	search     func(page string) ([]map[string]any, bool)
	noHistory  bool
	limited    int // 前几次历史榜单请求返回 429
	searches   int
	listed     map[string]int
	subTabGets int
}

func (s *trendServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := func(status, code int, data any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "msg": "msg", "data": data})
	}
	q := r.URL.Query()
	switch r.URL.Path {
	case "/v1/item/search/options":
		reply(200, 200, map[string]any{"tabs": []map[string]any{{"key": "weibo", "name": "微博"}, {"key": "ithome", "name": "IT之家"}}})
	case "/v1/item/search":
		s.searches++
		list, more := s.search(q.Get("page"))
		reply(200, 200, map[string]any{"total": 999, "has_more": more, "list": list,
			"range": map[string]any{"start_date": "2026-12-25", "end_date": "2026-12-27", "days": 3, "max_days": 365}})
	case "/v1/tabs/children":
		s.subTabGets++
		reply(200, 200, map[string]any{"sub_tabs": []any{}})
	case "/v1/latest_list":
		if s.limited > 0 && q.Get("hour") != "" {
			s.limited--
			reply(429, 429, nil)
			return
		}
		s.listed[q.Get("tab")]++
		titles, ok := s.ranks[q.Get("tab")][q.Get("hour")]
		if !ok {
			reply(400, 1001, nil)
			return
		}
		items := []map[string]any{}
		for _, t := range titles {
			items = append(items, map[string]any{"title": t, "item_key": t, "www_url": "https://e.com/" + t})
		}
		reply(200, 200, map[string]any{"is_ranking": true, "has_history": !s.noHistory, "list": items})
	default:
		http.NotFound(w, r)
	}
}

func trendHarness(t *testing.T, s *trendServer) *harness {
	t.Helper()
	s.listed = map[string]int{}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	h := newHarness(t)
	h.now = trendNow
	t.Setenv("REBANG_API_BASE", srv.URL)
	t.Setenv(credentials.EnvToken, "rb_cli_valid")
	return h
}

// board 生成一个榜单，key 为名次。
func board(at map[int]string) []string {
	out := make([]string, 50)
	for i := range out {
		out[i] = "其他" + itoa(int64(i+1))
	}
	for rank, title := range at {
		out[rank-1] = title
	}
	return out
}

func hit(title, tab string, first, last time.Time) map[string]any {
	return map[string]any{"title": title, "item_key": tab + title, "tab_key": tab, "www_url": "https://e.com/" + title, "created_at": first.Unix(), "last_seen_at": last.Unix()}
}

func TestTrend(t *testing.T) {
	s := &trendServer{
		search: func(string) ([]map[string]any, bool) {
			return []map[string]any{
				hit("甲公司涨价", "ithome", trendNow.Add(-50*time.Hour), trendNow),
				hit("甲公司新品", "ithome", trendNow.Add(-5*time.Hour), trendNow),
				hit("甲公司回落", "weibo", trendNow.Add(-9*time.Hour), trendNow),
				hit("乙公司的事", "weibo", trendNow.Add(-9*time.Hour), trendNow),
				hit("甲公司旧事", "zhihu", trendNow.Add(-60*time.Hour), trendNow.Add(-40*time.Hour)),
			}, false
		},
		ranks: map[string]map[string][]string{"weibo": {
			"14": board(map[int]string{20: "甲公司回落"}),
			"19": board(map[int]string{9: "甲公司回落", 3: "甲公司掉出"}),
			"21": board(map[int]string{2: "甲公司回落"}),
			"22": board(map[int]string{2: "甲公司回落"}),
			"":   board(map[int]string{8: "甲公司回落", 30: "甲公司刚上"}),
		}},
	}
	h := trendHarness(t, s)
	out, stderr, code := h.run(false, "trend", "甲公司")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	var v TrendResult
	decode(t, out, &v)
	// 只统计标题含关键词的条目；次数多的平台在前。
	if v.Count != 4 || !v.Complete || v.Days != 3 || len(v.Platforms) != 3 || v.Platforms[0].Tab != "ithome" || v.Platforms[0].Count != 2 || v.Platforms[0].Name != "IT之家" {
		t.Fatal(out)
	}
	// 条目按首次上榜时间从早到晚。
	if len(v.Items) != 4 || v.Items[0].Title != "甲公司旧事" || v.Items[3].Title != "甲公司新品" {
		t.Fatal(out)
	}
	// 只查还在榜的大众平台：知乎早已不在榜，IT之家不是大众榜单。
	if len(v.Trends) != 1 || v.Trends[0].Tab != "weibo" || v.Trends[0].Name != "微博" || !reflect.DeepEqual(s.listed, map[string]int{"weibo": 5}) || s.subTabGets != 1 {
		t.Fatalf("%s %v %d", out, s.listed, s.subTabGets)
	}
	tr := v.Trends[0]
	if len(tr.Times) != 5 || tr.Times[0] != "2026-12-27T14:00:00+08:00" || tr.Times[4] != "2026-12-27T22:40:00+08:00" || tr.CheckedTop != 50 || len(tr.Items) != 3 {
		t.Fatal(out)
	}
	for i, want := range []struct{ title, path, direction string }{
		{"甲公司回落", "20 → 9 → 2 → 2 → 8", directionDown},
		{"甲公司刚上", "— → — → — → — → 30", directionNew},
		{"甲公司掉出", "— → 3 → — → — → —", directionOff},
	} {
		if e := tr.Items[i]; e.Title != want.title || rankPath(e.Ranks) != want.path || e.Direction != want.direction {
			t.Errorf("%d: %s %s %s", i, e.Title, rankPath(e.Ranks), e.Direction)
		}
	}
	for _, format := range []string{"md", "table"} {
		out, _, code := h.run(true, "trend", "甲公司", "-o", format)
		if code != 0 || !strings.Contains(out, "20 → 9 → 2 → 2 → 8") || !strings.Contains(out, "共上榜 4 次：IT之家 2 次") {
			t.Errorf("%s: %s", format, out)
		}
	}
}

// 某个整点没有取到时要列出来，不能当作不在榜，也不能因此说成刚上榜。
func TestTrendFailedTimes(t *testing.T) {
	search := func(string) ([]map[string]any, bool) {
		return []map[string]any{hit("甲公司刚上", "weibo", trendNow, trendNow)}, false
	}
	now := board(map[int]string{30: "甲公司刚上"})
	h := trendHarness(t, &trendServer{search: search, ranks: map[string]map[string][]string{"weibo": {"14": board(nil), "19": board(nil), "21": board(nil), "": now}}})
	out, stderr, code := h.run(false, "trend", "甲公司")
	if code != 0 {
		t.Fatal(stderr)
	}
	var v TrendResult
	decode(t, out, &v)
	if tr := v.Trends[0]; !reflect.DeepEqual(tr.FailedTimes, []string{"2026-12-27T22:00:00+08:00"}) || len(tr.Times) != 4 || tr.Items[0].Direction != "" {
		t.Fatal(out)
	}

	// 请求过于频繁时会再取一次。
	h = trendHarness(t, &trendServer{search: search, limited: 2, ranks: map[string]map[string][]string{"weibo": {"14": board(nil), "19": board(nil), "21": board(nil), "22": board(nil), "": now}}})
	out, _, _ = h.run(false, "trend", "甲公司")
	v = TrendResult{}
	decode(t, out, &v)
	if tr := v.Trends[0]; len(tr.FailedTimes) != 0 || len(tr.Times) != 5 || tr.Items[0].Direction != directionNew {
		t.Fatal(out)
	}

	h = trendHarness(t, &trendServer{search: search, noHistory: true, ranks: map[string]map[string][]string{"weibo": {"": now}}})
	out, _, _ = h.run(false, "trend", "甲公司")
	v = TrendResult{}
	decode(t, out, &v)
	if tr := v.Trends[0]; !tr.NoHistory || len(tr.Times) != 1 || tr.Items[0].Direction != "" {
		t.Fatal(out)
	}

	// 指定的平台取不到时，次数照常返回。
	h = trendHarness(t, &trendServer{search: search})
	out, _, code = h.run(false, "trend", "甲公司", "--tab", "weibo")
	v = TrendResult{}
	decode(t, out, &v)
	if code != 0 || v.Count != 1 || v.Trends[0].Error == nil {
		t.Fatal(out)
	}
}

// 命中的条目读完后不再翻页；一直有命中时最多读取固定条数，并说明次数只是下限。
func TestTrendPaging(t *testing.T) {
	old := trendNow.Add(-48 * time.Hour)
	page := func(title string) []map[string]any {
		out := []map[string]any{}
		for i := range 50 {
			out = append(out, hit(title+itoa(int64(i)), "ithome", old, old))
		}
		return out
	}
	s := &trendServer{search: func(p string) ([]map[string]any, bool) {
		if p == "1" {
			return page("甲公司"), true
		}
		return page("无关"), true
	}}
	h := trendHarness(t, s)
	out, _, _ := h.run(false, "trend", "甲公司", "-n", "5")
	var v TrendResult
	decode(t, out, &v)
	if s.searches != 2 || !v.Complete || v.Count != 50 || len(v.Items) != 5 || len(v.Trends) != 0 {
		t.Fatalf("%d %s", s.searches, out)
	}

	s = &trendServer{search: func(p string) ([]map[string]any, bool) { return page("甲公司" + p + "-"), true }}
	h = trendHarness(t, s)
	out, _, _ = h.run(true, "trend", "甲公司", "-o", "md")
	if s.searches != 4 || !strings.Contains(out, "至少 200 次") {
		t.Fatalf("%d %s", s.searches, out)
	}
}

func TestTrendUsage(t *testing.T) {
	h := newHarness(t)
	if _, _, code := h.run(false, "trend", "x"); code != errs.ExitAuth {
		t.Fatal(code)
	}
	t.Setenv(credentials.EnvToken, "rb_cli_valid")
	for _, args := range [][]string{{"trend"}, {"trend", " "}, {"trend", "x", "--days", "0"}, {"trend", "x", "-n", "0"}, {"trend", "x", "--tab", "a,b,c,d,e"}} {
		if _, _, code := h.run(false, args...); code != errs.ExitUsage {
			t.Errorf("%v: %d", args, code)
		}
	}
	if _, _, code := h.run(false, "trend", "x", "--days", "30"); code != errs.ExitMembership {
		t.Error(code)
	}
}

func TestTrendDirection(t *testing.T) {
	r := func(n int) *int {
		if n == 0 {
			return nil
		}
		return &n
	}
	for _, c := range []struct {
		ranks []*int
		want  string
	}{
		{[]*int{r(9), r(5), r(5), r(5)}, directionFlat},
		{[]*int{r(9), r(9), r(5), r(4)}, directionUp},      // 最近只差 1 名时看更早一个整点
		{[]*int{r(30), r(20), r(3), r(10)}, directionDown}, // 比早些时候高，但刚从高点回落
		{[]*int{r(5), r(0), r(0), r(40)}, directionUp},
		{[]*int{r(0), r(0), r(0), r(9)}, directionNew},
		{[]*int{r(5), r(5), r(5), r(0)}, directionOff},
	} {
		if got := trendDirection(c.ranks, false); got != c.want {
			t.Errorf("%s: %s，应为 %s", rankPath(c.ranks), got, c.want)
		}
	}
}

// 离现在不到半小时的整点与当前几乎相同，不参与比较；跨天时日期要正确。
func TestTrendHours(t *testing.T) {
	got := trendHours(time.Date(2026, 12, 27, 2, 10, 0, 0, cst))
	want := []HistoryHour{{"2026-12-26", 17}, {"2026-12-26", 22}, {"2026-12-27", 0}, {"2026-12-27", 1}}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}
