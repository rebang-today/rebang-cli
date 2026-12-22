package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rebang-today/rebang-cli/internal/credentials"
	"github.com/rebang-today/rebang-cli/internal/errs"
)

func TestParseHistoryHour(t *testing.T) {
	now := time.Date(2026, 12, 22, 1, 30, 0, 0, time.UTC) // 北京时间 09:30
	for _, c := range []struct{ date, hour, want string }{
		{"2026-12-20", "8", "2026-12-20 08:00"},
		{"2026-12-20", "0", "2026-12-20 00:00"},
		{"2026-12-20", "", "2026-12-20 23:00"},
		{"2026-12-22", "", "2026-12-22 09:00"},
		{"", "7", "2026-12-22 07:00"},
	} {
		h, err := parseHistoryHour(c.date, c.hour, now)
		if err != nil || h.String() != c.want {
			t.Errorf("%q %q => %v %v，应为 %s", c.date, c.hour, h, err, c.want)
		}
	}
	if h, err := parseHistoryHour("", "", now); h != nil || err != nil {
		t.Errorf("都不传应为实时榜单：%v %v", h, err)
	}
	for _, c := range [][2]string{{"2026-12-22", "10"}, {"2026-12-23", ""}, {"12-20", ""}, {"2026-12-20", "24"}, {"2026-12-20", "-1"}, {"2026-12-20", "x"}} {
		if _, err := parseHistoryHour(c[0], c[1], now); errs.ExitCode(err) != errs.ExitUsage {
			t.Errorf("%v 应为参数错误，得到 %v", c, err)
		}
	}
}

// historyServer 模拟历史榜单：node=ok 有数据，其余 node 用于各种错误。
func historyServer(t *testing.T) (*harness, *[]string) {
	t.Helper()
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := func(status, code int, data any) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "msg": "msg", "data": data})
		}
		q := r.URL.Query()
		node := q.Get("node_id")
		switch r.URL.Path {
		case "/v1/latest_list":
			queries = append(queries, r.URL.RawQuery)
			switch node {
			case "vip":
				reply(400, 1018, nil)
				return
			case "unsupported":
				reply(400, 1001, nil)
				return
			case "early", "empty":
				reply(404, 1025, nil)
				return
			}
			items := []map[string]any{}
			for i := 0; i < 50; i++ {
				items = append(items, map[string]any{"title": "旧闻", "www_url": "https://e.com/p" + q.Get("page") + "-" + itoa(int64(i+1))})
			}
			page := map[string]any{"snapshot_id": "hist", "is_ranking": true, "list": items, "has_more": q.Get("page") == "1"}
			if q.Get("page") == "1" {
				checked := time.Date(2026, 12, 1, 8, 0, 0, 0, cst)
				if node == "stale" {
					checked = checked.Add(-5 * time.Hour)
				}
				page["refresh_time"], page["checked_time"], page["has_history"] = checked.Add(-time.Minute).Unix(), checked.Unix(), true
			}
			reply(200, 200, page)
		case "/v1/latest_list/history/access":
			access := map[string]any{"today": "2026-12-22", "earliest": map[string]any{"date": "2026-12-10", "hour": 5}, "locked_before": ""}
			switch node {
			case "vip":
				access["locked_before"] = "2026-12-20"
			case "unsupported":
				reply(400, 1001, nil)
				return
			case "empty":
				access["earliest"] = nil
			}
			reply(200, 200, access)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	h := newHarness(t)
	t.Setenv("REBANG_API_BASE", srv.URL)
	t.Setenv(credentials.EnvToken, "rb_cli_valid")
	return h, &queries
}

func TestListHistory(t *testing.T) {
	h, queries := historyServer(t)
	out, stderr, code := h.run(false, "list", "--node", "ok", "--date", "2026-12-01", "--hour", "8", "-n", "60")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	var v ListResult
	decode(t, out, &v)
	if v.Date != "2026-12-01" || v.Hour == nil || *v.Hour != 8 || !v.HasHistory || v.CheckedAt != "2026-12-01T08:00:00+08:00" || len(v.Items) != 60 {
		t.Fatalf("%s", out)
	}
	// 日期只在第一页传，翻页沿用 snapshot_id。
	if qs := *queries; len(qs) != 2 || !strings.Contains(qs[0], "date=2026-12-01&hour=8") || strings.Contains(qs[1], "date=") || !strings.Contains(qs[1], "snapshot_id=hist") {
		t.Fatalf("%v", *queries)
	}

	// 0 点要原样输出，不能当成没有。
	out, _, _ = h.run(false, "list", "--node", "ok", "--date", "2026-12-01", "--hour", "0", "-n", "1")
	if !strings.Contains(out, `"hour": 0`) {
		t.Fatalf("%s", out)
	}

	// 人看的输出说明时间点，打开第 N 条的提示带上同样的时间。
	out, _, _ = h.run(true, "list", "--node", "ok", "--date", "2026-12-01", "--hour", "8", "-n", "1")
	if !strings.Contains(out, "历史榜单：2026-12-01 08:00（北京时间）") || strings.Contains(out, "停止更新") || !strings.Contains(out, "rebang open N --node ok --date 2026-12-01 --hour 8") {
		t.Fatalf("%s", out)
	}
	out, _, _ = h.run(true, "list", "--node", "stale", "--date", "2026-12-01", "--hour", "8", "-n", "1", "-o", "md")
	if !strings.Contains(out, "> 历史榜单：") || !strings.Contains(out, "已停止更新，这是 2026-12-01 03:00") {
		t.Fatalf("%s", out)
	}

	// open 按同一份历史榜单取序号。
	out, _, code = h.run(false, "open", "2", "--node", "ok", "--date", "2026-12-01", "--hour", "8", "--print")
	if code != 0 || !strings.Contains(out, "https://e.com/p1-2") {
		t.Fatalf("%d %s", code, out)
	}
	if qs := *queries; !strings.Contains(qs[len(qs)-1], "date=2026-12-01&hour=8") {
		t.Fatalf("%v", qs)
	}
}

func TestListHistoryErrors(t *testing.T) {
	h, queries := historyServer(t)
	for _, c := range []struct {
		node, code, want string
		exit             int
	}{
		{"vip", errs.CodeMembershipRequired, "2026-12-20 起", errs.ExitMembership},
		{"unsupported", errs.CodeInvalidArgument, "不支持历史", errs.ExitUsage},
		{"early", errs.CodeNotFound, "最早只能查到 2026-12-10 05:00", errs.ExitGeneral},
		{"empty", errs.CodeNotFound, "还没有历史数据", errs.ExitGeneral},
	} {
		_, stderr, code := h.run(false, "list", "--node", c.node, "--date", "2026-12-01")
		if code != c.exit || !strings.Contains(stderr, `"code": "`+c.code+`"`) || !strings.Contains(stderr, c.want) {
			t.Errorf("%s：%d %s", c.node, code, stderr)
		}
	}
	n := len(*queries)
	if _, _, code := h.run(false, "list", "--tab", "top", "--exclude", "douyin", "--date", "2026-12-01"); code != errs.ExitUsage {
		t.Fatal(code)
	}
	t.Setenv(credentials.EnvToken, "")
	if _, _, code := h.run(false, "list", "--node", "ok", "--date", "2026-12-01"); code != errs.ExitAuth {
		t.Fatal(code)
	}
	if len(*queries) != n {
		t.Fatal("参数错误与未登录不应发请求")
	}
}
