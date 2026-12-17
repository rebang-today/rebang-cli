package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rebang-today/rebang-cli/internal/api"
	"github.com/rebang-today/rebang-cli/internal/buildinfo"
	"github.com/rebang-today/rebang-cli/internal/config"
	"github.com/rebang-today/rebang-cli/internal/credentials"
	"github.com/rebang-today/rebang-cli/internal/errs"
)

// fakeAPI 模拟服务端 /v1 接口。
type fakeAPI struct {
	t        *testing.T
	mu       sync.Mutex
	requests []*http.Request
	vip      bool
	token    string // 有效 Token
	polls    int
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r)
	f.mu.Unlock()
	ok := func(data any) {
		json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": "success", "data": data})
	}
	fail := func(status, code int, msg string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"code": code, "msg": msg})
	}
	authed := r.Header.Get("Authorization") == "Bearer "+f.token && f.token != ""
	switch r.URL.Path {
	case "/v1/menus":
		ok(map[string]any{"menus": []map[string]any{{"id": 1, "menu_name": "综合", "menu_key": "all"}, {"id": 2, "menu_name": "科技", "menu_key": "tech"}}})
	case "/v1/tabs/menu":
		switch r.URL.Query().Get("menu_id") {
		case "1":
			ok(map[string]any{"tab_info": []map[string]any{{"id": 1, "key": "weibo", "name": "微博"}, {"id": 9, "key": "github", "name": "GitHub"}}})
			return
		case "2":
		default:
			fail(400, 1001, "params error")
			return
		}
		ok(map[string]any{"tab_info": []map[string]any{{"id": 9, "key": "github", "name": "GitHub", "child": []map[string]any{{"id": 10, "key": "daily", "name": "日榜"}}}}})
	case "/v1/tabs/children":
		ok(map[string]any{"tab_key": r.URL.Query().Get("tab_key"), "sub_tabs": []map[string]any{{"key": "daily", "name": "日榜"}}})
	case "/v1/nodes/menu":
		ok(map[string]any{"nodes": []map[string]any{{"node_id": "n-weibo", "name": "微博热搜", "subtitle": "实时"}}})
	case "/v1/latest_list":
		q := r.URL.Query()
		// 来源筛选只对登录用户开放。
		if len(q["exclude_tab_keys"]) > 0 && !authed {
			fail(401, 1004, "unauthorized")
			return
		}
		if q.Get("node_id") == "locked" {
			ok(map[string]any{"list": []any{}, "content_access": map[string]any{"mode": "locked", "reason": "membership_required"}})
			return
		}
		page := q.Get("page")
		items := []map[string]any{}
		start := 0
		if page == "2" {
			if q.Get("snapshot_id") != "snap" {
				fail(400, 1001, "params")
				return
			}
			start = 50
		}
		for i := 0; i < 50; i++ {
			items = append(items, map[string]any{"title": "标题" + itoa(int64(start+i+1)), "www_url": "https://e.com/" + itoa(int64(start+i+1)), "extra_info": map[string]any{"hot_value": "1.2万"}})
		}
		ok(map[string]any{"snapshot_id": "snap", "is_ranking": true, "list": items, "has_more": page == "1"})
	case "/v1/item/search/options":
		ok(map[string]any{"timezone": "Asia/Shanghai", "tabs": []map[string]any{{"key": "weibo", "name": "微博"}}})
	case "/v1/item/search":
		// 需要登录；非会员可以筛选来源、排序，时间只能在近 3 天内（含近 3 天内的自定义日期）。
		if !authed {
			fail(401, 1004, "unauthorized")
			return
		}
		q := r.URL.Query()
		threeDaysAgo := time.Now().In(cst).AddDate(0, 0, -2).Format("2006-01-02")
		if tr := q.Get("time_range"); (tr != "" && tr != "today" && tr != "3d" && tr != "custom") || (tr == "custom" && q.Get("start_date") < threeDaysAgo) {
			if !f.vip {
				fail(400, 1018, "user not vip")
				return
			}
		}
		// 命中词带高亮标记。
		item := map[string]any{"item_key": "k1", "title": "\uE000大模型\uE001发布", "snippet": "新一代\uE000大模型\uE001", "tab_key": "weibo", "www_url": "https://weibo.com/1", "last_seen_at": 1763000000}
		ok(map[string]any{"page": 1, "size": 20, "total": 1, "has_more": false, "list": []map[string]any{item}})
	case "/v1/user/account":
		if !authed {
			fail(401, 1004, "unauthorized")
			return
		}
		isVip := 0
		end := int64(0)
		if f.vip {
			isVip = 1
			end = time.Now().Add(24 * time.Hour).Unix()
		}
		ok(map[string]any{"id": 7, "email": "u@example.com", "email_bound": true, "is_vip": isVip, "vip_end_at": end})
	case "/v1/nodes/following":
		if !authed {
			fail(401, 1004, "unauthorized")
			return
		}
		ok(map[string]any{"nodes": []map[string]any{{"node_id": "n1", "name": "知乎热榜"}}})
	case "/v1/tabs/following":
		if !authed {
			fail(401, 1004, "unauthorized")
			return
		}
		ok(map[string]any{"tab_info": []map[string]any{}})
	case "/v1/item/insight":
		// 需要登录。
		if !authed {
			fail(401, 1004, "unauthorized")
			return
		}
		switch r.URL.Query().Get("item_key") {
		case summaryKey:
			w.Write([]byte(`{"code":200,"msg":"ok","data":{"summary_short":"一句**话**总结","detail":{"quotes":["旧"],"reactions":{"mood":"多数支持","voices":[{"by":"网友甲","text":"不错","quote":"原话"}]},"points":["要点**一**"]},"keywords":["k"],"debug":{"model":"m"}}}`))
		default:
			fail(404, 1003, "record not found")
		}
	case "/v1/monitoring/plans", "/v1/monitoring/unread-counts", "/v1/monitoring/hits":
		if !authed {
			fail(401, 1004, "unauthorized")
			return
		}
		switch r.URL.Path {
		case "/v1/monitoring/plans":
			ok([]map[string]any{{"id": 7, "name": "英伟达", "keywords": []string{"英伟达", "NVIDIA"}, "status": "active"}, {"id": 3, "name": "苹果", "keywords": []string{"苹果"}, "status": "paused"}})
		case "/v1/monitoring/unread-counts":
			ok(map[string]any{"all": 12, "plans": []map[string]any{{"plan_id": 7, "unread_count": 3}}})
		default:
			ok(fakeHits(r.URL.Query()))
		}
	case "/v1/cli/auth/device/code":
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["device_id"] == "" {
			fail(400, 1001, "params")
			return
		}
		ok(map[string]any{"device_code": "dc", "user_code": "WXYZ-2345", "verification_uri": "https://rebang.today/cli/authorize", "expires_in": 600, "interval": 5})
	case "/v1/cli/auth/device/token":
		f.polls++
		if f.polls < 2 {
			fail(400, 1061, "等待在网页上确认授权。")
			return
		}
		ok(map[string]any{"access_token": f.token, "token_type": "Bearer"})
	case "/v1/cli/auth/logout":
		if !authed {
			fail(401, 1004, "unauthorized")
			return
		}
		ok(nil)
	default:
		fail(404, 1003, "not found")
	}
}

type harness struct {
	api    *fakeAPI
	srv    *httptest.Server
	opened []string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	t.Setenv("REBANG_CONFIG_DIR", t.TempDir())
	t.Setenv("REBANG_HOME", t.TempDir())
	t.Setenv(credentials.EnvToken, "")
	t.Setenv("REBANG_API_BASE", "")
	t.Setenv("REBANG_MANIFEST_URL", "")
	h := &harness{api: &fakeAPI{t: t, token: "rb_cli_valid"}}
	h.srv = httptest.NewServer(h.api)
	t.Cleanup(h.srv.Close)
	t.Setenv("REBANG_API_BASE", h.srv.URL)
	return h
}

// run 执行命令，返回标准输出、标准错误与退出码。tty 模拟终端。
func (h *harness) run(tty bool, args ...string) (string, string, int) {
	var out, errb bytes.Buffer
	a := &App{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb,
		StdoutTTY: tty, Config: config.Default(),
		OpenURL: func(u string) error { h.opened = append(h.opened, u); return nil },
		Now:     time.Now,
		Sleep:   func(context.Context, time.Duration) error { return nil },
	}
	code := Execute(a, args)
	return out.String(), errb.String(), code
}

func decode(t *testing.T, s string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), v); err != nil {
		t.Fatalf("invalid json %v: %s", err, s)
	}
}

func TestDefaultFormatDependsOnTTY(t *testing.T) {
	h := newHarness(t)
	out, _, code := h.run(false, "menus")
	if code != 0 {
		t.Fatal(code)
	}
	var v struct{ Menus []struct{ ID int64 } }
	decode(t, out, &v)
	if len(v.Menus) != 2 {
		t.Fatal(out)
	}
	out, _, _ = h.run(true, "menus")
	if !strings.Contains(out, "综合") || strings.HasPrefix(out, "{") {
		t.Fatal(out)
	}
	out, _, _ = h.run(true, "menus", "-o", "md")
	if !strings.HasPrefix(out, "| ID |") {
		t.Fatal(out)
	}
}

func TestUserAgentAndInvocation(t *testing.T) {
	h := newHarness(t)
	h.run(false, "menus")
	r := h.api.requests[0]
	if r.Header.Get("User-Agent") != buildinfo.UserAgent() || r.Header.Get("X-Rebang-Invocation") != "pipe" {
		t.Fatalf("%v", r.Header)
	}
}

func TestTabsResolvesMenuKey(t *testing.T) {
	h := newHarness(t)
	out, stderr, code := h.run(false, "tabs", "--menu", "tech")
	if code != 0 {
		t.Fatal(stderr)
	}
	var v struct {
		Tabs []struct {
			Key   string
			Child []struct{ Key string }
		}
	}
	decode(t, out, &v)
	if v.Tabs[0].Key != "github" || v.Tabs[0].Child[0].Key != "daily" {
		t.Fatal(out)
	}
	_, stderr, code = h.run(false, "tabs", "--menu", "nope")
	if code != errs.ExitUsage {
		t.Fatalf("code %d %s", code, stderr)
	}
}

func TestTabsAll(t *testing.T) {
	h := newHarness(t)
	out, stderr, code := h.run(false, "tabs", "--all")
	if code != 0 {
		t.Fatal(stderr)
	}
	var v struct {
		Tabs []struct {
			Key   string
			Menus []string
			Child []struct{ Key string }
		}
	}
	decode(t, out, &v)
	// github 同时出现在综合与科技，应合并为一条并保留二级 Tab。
	if len(v.Tabs) != 2 || v.Tabs[0].Key != "weibo" || v.Tabs[1].Key != "github" ||
		strings.Join(v.Tabs[1].Menus, ",") != "all,tech" || len(v.Tabs[1].Child) != 1 {
		t.Fatal(out)
	}
	if _, _, code := h.run(false, "tabs", "--all", "--menu", "tech"); code != errs.ExitUsage {
		t.Fatal(code)
	}
}

func TestNodes(t *testing.T) {
	h := newHarness(t)
	out, _, code := h.run(false, "nodes", "--menu", "1")
	if code != 0 || !strings.Contains(out, "n-weibo") {
		t.Fatal(out)
	}
	out, _, code = h.run(false, "nodes", "--tab", "github")
	if code != 0 || !strings.Contains(out, `"sub_tab": "daily"`) {
		t.Fatal(out)
	}
	_, _, code = h.run(false, "nodes")
	if code != errs.ExitUsage {
		t.Fatal(code)
	}
}

func TestListPaginatesWithSnapshot(t *testing.T) {
	h := newHarness(t)
	out, stderr, code := h.run(false, "list", "--node", "n-weibo", "-n", "60")
	if code != 0 {
		t.Fatal(stderr)
	}
	var v ListResult
	decode(t, out, &v)
	if len(v.Items) != 60 || v.Items[59].Rank != 60 || v.Items[59].Title != "标题60" || v.Items[0].Heat != "1.2万" {
		t.Fatalf("%d %+v", len(v.Items), v.Items[len(v.Items)-1])
	}
	out, _, _ = h.run(true, "list", "--tab", "weibo", "-n", "3", "-o", "md")
	if !strings.HasPrefix(out, "1. [标题1](https://e.com/1)（1.2万）") {
		t.Fatal(out)
	}
	// 只给一级 Tab 时默认使用第一个二级 Tab。
	out, _, _ = h.run(false, "list", "--tab", "weibo", "-n", "1")
	decode(t, out, &v)
	last := h.api.requests[len(h.api.requests)-1]
	if v.SubTab != "daily" || last.URL.Query().Get("sub_tab") != "daily" {
		t.Fatalf("sub_tab=%q query=%s", v.SubTab, last.URL.RawQuery)
	}
}

func TestHeat(t *testing.T) {
	cases := map[string]string{
		`{"display_text_items":[{"text":"1290万热度"}],"hot_value":1}`: "1290万热度",
		`{"hot_value":"1.2万"}`:    "1.2万",
		`{"heat_score":12345}`:    "12345",
		`{"author":{"name":"x"}}`: "",
		``:                        "",
	}
	for in, want := range cases {
		if got := Heat(json.RawMessage(in)); got != want {
			t.Errorf("Heat(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestListLockedNeedsMembership(t *testing.T) {
	h := newHarness(t)
	_, stderr, code := h.run(false, "list", "--node", "locked")
	if code != errs.ExitMembership || !strings.Contains(stderr, `"code": "membership_required"`) {
		t.Fatalf("%d %s", code, stderr)
	}
}

func TestSearchMembership(t *testing.T) {
	h := newHarness(t)
	// 未登录：直接退出码 3。
	if _, _, code := h.run(false, "search", "大模型"); code != errs.ExitAuth {
		t.Fatal(code)
	}
	t.Setenv(credentials.EnvToken, "rb_cli_valid")
	out, _, code := h.run(false, "search", "大模型")
	if code != 0 {
		t.Fatal(code)
	}
	var v SearchResult
	decode(t, out, &v)
	if v.Items[0].SourceName != "微博" || v.Items[0].URL != "https://weibo.com/1" {
		t.Fatal(out)
	}
	_, stderr, code := h.run(false, "search", "大模型", "--days", "7")
	if code != errs.ExitMembership {
		t.Fatalf("%d %s", code, stderr)
	}
	var e struct{ Error errs.Error }
	decode(t, stderr, &e)
	if e.Error.Code != errs.CodeMembershipRequired || e.Error.Hint == "" {
		t.Fatal(stderr)
	}
	// 非会员可以搜近 3 天、指定来源、按时间排序。
	if _, stderr, code := h.run(false, "search", "大模型", "--days", "3", "--source", "weibo", "--sort", "latest"); code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	if last := h.api.requests[len(h.api.requests)-1].URL.Query(); last.Get("time_range") != "3d" || last.Get("sort") != "latest" {
		t.Fatal(last)
	}
	// 高亮标记被去掉。
	if v.Items[0].Title != "大模型发布" || v.Items[0].Snippet != "新一代大模型" {
		t.Fatal(out)
	}
	// 非会员可以搜近 2 天（自定义日期），超过 3 天时提示可用的天数。
	if _, stderr, code := h.run(false, "search", "大模型", "--days", "2"); code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	_, stderr, code = h.run(false, "search", "大模型", "--days", "5")
	if code != errs.ExitMembership || !strings.Contains(stderr, "--days 1~3") {
		t.Fatalf("%d %s", code, stderr)
	}
	// 排除来源；与 --source 互斥。
	if _, stderr, code := h.run(false, "search", "大模型", "--exclude", "douyin, bilibili"); code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	if last := h.api.requests[len(h.api.requests)-1].URL.Query(); len(last["exclude_tab_keys"]) != 2 || last.Get("exclude_tab_keys") != "douyin" {
		t.Fatal(last)
	}
	if _, _, code := h.run(false, "search", "大模型", "--source", "weibo", "--exclude", "douyin"); code != errs.ExitUsage {
		t.Fatal(code)
	}
	// 会员可以搜索更早的时间
	h.api.vip = true
	_, _, code = h.run(false, "search", "大模型", "--days", "7", "--source", "weibo,zhihu")
	if code != 0 {
		t.Fatal(code)
	}
	last := h.api.requests[len(h.api.requests)-1].URL.Query()
	if last.Get("time_range") != "7d" || len(last["tab_keys"]) != 2 {
		t.Fatal(last)
	}
}

func TestListExcludeSources(t *testing.T) {
	h := newHarness(t)
	// 只用于综合热榜。
	if _, _, code := h.run(false, "list", "--tab", "weibo", "--exclude", "douyin"); code != errs.ExitUsage {
		t.Fatal(code)
	}
	// 未登录时不发请求，直接退出码 3。
	n := len(h.api.requests)
	if _, _, code := h.run(false, "list", "--tab", "top", "--exclude", "douyin"); code != errs.ExitAuth || len(h.api.requests) != n {
		t.Fatal(code)
	}
	t.Setenv(credentials.EnvToken, "rb_cli_valid")
	out, stderr, code := h.run(false, "list", "--tab", "top", "--sub-tab", "today", "--exclude", "douyin,bilibili", "-n", "3")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	var v ListResult
	decode(t, out, &v)
	last := h.api.requests[len(h.api.requests)-1].URL.Query()
	if len(v.Exclude) != 2 || len(last["exclude_tab_keys"]) != 2 {
		t.Fatalf("%s %s", out, last)
	}
	// open 使用同样的参数。
	if _, stderr, code := h.run(false, "open", "1", "--tab", "top-tech", "--exclude", "douyin", "--print"); code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
}

func TestSearchWindow(t *testing.T) {
	now := time.Date(2026, 11, 13, 1, 0, 0, 0, time.UTC) // 北京时间 09:00
	if tr, _, _, _ := SearchWindow(3, now); tr != "3d" {
		t.Fatal(tr)
	}
	tr, s, e, err := SearchWindow(5, now)
	if err != nil || tr != "custom" || s != "2026-11-09" || e != "2026-11-13" {
		t.Fatal(tr, s, e, err)
	}
	if tr, _, _, _ := SearchWindow(30, now); tr != "30d" {
		t.Fatal(tr)
	}
	if _, _, _, err := SearchWindow(400, now); errs.ExitCode(err) != errs.ExitUsage {
		t.Fatal(err)
	}
}

func TestAccountRequiresLogin(t *testing.T) {
	h := newHarness(t)
	_, stderr, code := h.run(false, "account")
	if code != errs.ExitAuth || !strings.Contains(stderr, "unauthorized") {
		t.Fatalf("%d %s", code, stderr)
	}
	// 被吊销的 Token：服务端 401
	t.Setenv(credentials.EnvToken, "rb_cli_revoked")
	_, _, code = h.run(false, "account")
	if code != errs.ExitAuth {
		t.Fatal(code)
	}
	t.Setenv(credentials.EnvToken, "rb_cli_valid")
	out, _, code := h.run(false, "account")
	var v AccountView
	decode(t, out, &v)
	if code != 0 || v.Email != "u@example.com" || v.IsMember || !strings.HasSuffix(v.ManageURL, "/pricing") {
		t.Fatal(out)
	}
}

func TestNetworkErrorKeepsCredentials(t *testing.T) {
	h := newHarness(t)
	if err := credentials.SetToken("rb_cli_valid"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REBANG_API_BASE", "http://127.0.0.1:1")
	_, _, code := h.run(false, "account")
	if code != errs.ExitNetwork {
		t.Fatal(code)
	}
	if tok, _ := credentials.Token(); tok != "rb_cli_valid" {
		t.Fatal("token must be kept on network error")
	}
}

func TestLoginStatusLogout(t *testing.T) {
	h := newHarness(t)
	out, stderr, code := h.run(false, "auth", "login", "--no-browser")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	if !strings.Contains(stderr, "WXYZ-2345") || !strings.Contains(stderr, "user_code=WXYZ-2345") || len(h.opened) != 0 {
		t.Fatalf("stderr %s opened %v", stderr, h.opened)
	}
	if !strings.Contains(out, `"logged_in": true`) {
		t.Fatal(out)
	}
	if tok, src := credentials.Token(); tok != "rb_cli_valid" || src != credentials.SourceFile {
		t.Fatal(tok, src)
	}
	var body map[string]string
	for _, r := range h.api.requests {
		if r.URL.Path == "/v1/cli/auth/device/code" {
			body = map[string]string{"ua": r.UserAgent()}
		}
	}
	if body == nil {
		t.Fatal("device code not requested")
	}

	out, _, code = h.run(false, "auth", "status")
	var st AuthStatus
	decode(t, out, &st)
	if code != 0 || !st.LoggedIn || !st.Verified || st.Source != "file" || strings.Contains(out, "rb_cli_valid") {
		t.Fatal(out)
	}

	out, _, code = h.run(false, "auth", "logout")
	if code != 0 || !strings.Contains(out, `"revoked": true`) {
		t.Fatal(out)
	}
	if tok, _ := credentials.Token(); tok != "" {
		t.Fatal("token not cleared")
	}
	_, _, code = h.run(false, "auth", "status")
	if code != errs.ExitAuth {
		t.Fatal(code)
	}
}

func TestLoginOpensBrowser(t *testing.T) {
	h := newHarness(t)
	_, _, code := h.run(false, "auth", "login")
	if code != 0 || len(h.opened) != 1 {
		t.Fatal(code, h.opened)
	}
}

func TestFollowing(t *testing.T) {
	h := newHarness(t)
	t.Setenv(credentials.EnvToken, "rb_cli_valid")
	out, _, code := h.run(false, "following")
	var v FollowingResult
	decode(t, out, &v)
	if code != 0 || v.Nodes[0].NodeID != "n1" || v.Tabs == nil {
		t.Fatal(out)
	}
}

func TestOpen(t *testing.T) {
	h := newHarness(t)
	out, _, code := h.run(false, "open", "2", "--node", "n-weibo", "--print")
	if code != 0 || !strings.Contains(out, "https://e.com/2") || len(h.opened) != 0 {
		t.Fatal(out)
	}
	_, _, code = h.run(false, "open", "https://example.com/x")
	if code != 0 || h.opened[0] != "https://example.com/x" {
		t.Fatal(h.opened)
	}
	_, _, code = h.run(false, "open", "abc")
	if code != errs.ExitUsage {
		t.Fatal(code)
	}
}

func TestUsageErrors(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{{"nope"}, {"menus", "--bogus"}, {"search"}, {"list"}, {"menus", "-o", "xml"}, {"list", "--node", "a", "--tab", "b"}} {
		_, stderr, code := h.run(false, args...)
		if code != errs.ExitUsage {
			t.Errorf("%v: code %d %s", args, code, stderr)
		}
		var e struct{ Error errs.Error }
		decode(t, stderr, &e)
		if e.Error.Code != errs.CodeInvalidArgument {
			t.Errorf("%v: %s", args, stderr)
		}
	}
	_, stderr, _ := h.run(true, "nope")
	if !strings.HasPrefix(stderr, "错误：") {
		t.Fatal(stderr)
	}
}

func TestVersion(t *testing.T) {
	h := newHarness(t)
	out, _, code := h.run(false, "version")
	var v VersionInfo
	decode(t, out, &v)
	if code != 0 || v.Version != buildinfo.Version || v.Platform == "" {
		t.Fatal(out)
	}
}

func TestNoArgsWithoutTTYPrintsHelp(t *testing.T) {
	h := newHarness(t)
	out, _, code := h.run(false)
	if code != 0 || !strings.Contains(out, "search") {
		t.Fatal(out)
	}
}

// fakeHits 模拟 45 条命中内容：偶数编号属于计划 7，编号能被 3 整除的已读；cursor 是偏移量。
func fakeHits(q url.Values) map[string]any {
	var all []map[string]any
	for i := 0; i < 45; i++ {
		plan, name := int64(3), "苹果"
		if i%2 == 0 {
			plan, name = 7, "英伟达"
		}
		read := i%3 == 0
		if q.Get("plan_id") != "" && q.Get("plan_id") != strconv.FormatInt(plan, 10) {
			continue
		}
		if q.Get("read_status") == "unread" && read {
			continue
		}
		all = append(all, map[string]any{
			"item_key": fmt.Sprintf("%032x", i), "title": fmt.Sprintf("命中%02d", i), "source_key": "weibo", "source_name": "微博",
			"www_url": fmt.Sprintf("https://example.com/h%d", i), "mobile_url": fmt.Sprintf("https://m.example.com/h%d", i),
			"matched_at": 1763000000 - i*60, "item_created_at": 1762990000, "is_read": read,
			"plan_matches": []map[string]any{{"plan_id": plan, "plan_name": name, "keywords": []string{name}, "matched_keywords": []string{name}}},
		})
	}
	size, _ := strconv.Atoi(q.Get("page_size"))
	off, _ := strconv.Atoi(q.Get("cursor"))
	if size < 1 || size > 30 {
		return map[string]any{"error": "bad page_size"}
	}
	end := min(off+size, len(all))
	next := ""
	if end < len(all) {
		next = strconv.Itoa(end)
	}
	return map[string]any{"items": all[off:end], "next_cursor": next, "has_more": next != "", "revision_at": 1, "revision_id": 1, "new_count": 0}
}

// TestLoginPromptBeforePolling 确认非终端时，链接、授权码与结构化的一行 JSON
// 在第一次轮询之前就已写到标准错误，Agent 可以立刻转告用户。
func TestLoginPromptBeforePolling(t *testing.T) {
	h := newHarness(t)
	var errb, out bytes.Buffer
	var atFirstSleep string
	a := &App{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb, Config: config.Default(),
		OpenURL: func(string) error { t.Fatal("--no-browser 不应打开浏览器"); return nil },
		Now:     time.Now,
		Sleep: func(context.Context, time.Duration) error {
			if atFirstSleep == "" {
				atFirstSleep = errb.String()
			}
			return nil
		},
	}
	if code := Execute(a, []string{"auth", "login", "--no-browser"}); code != 0 {
		t.Fatalf("%d %s", code, errb.String())
	}
	if !strings.Contains(atFirstSleep, "WXYZ-2345") || !strings.Contains(atFirstSleep, "https://rebang.today/cli/authorize") {
		t.Fatalf("轮询前应已输出链接与授权码：%q", atFirstSleep)
	}
	var line string
	for _, l := range strings.Split(atFirstSleep, "\n") {
		if strings.HasPrefix(l, "{") {
			line = l
		}
	}
	var p LoginPending
	decode(t, line, &p)
	if p.Event != "login_pending" || p.UserCode != "WXYZ-2345" || p.VerificationURI != "https://rebang.today/cli/authorize" ||
		!strings.Contains(p.VerificationURIComplete, "user_code=WXYZ-2345") || p.ExpiresIn != 600 {
		t.Fatalf("结构化行不对：%s", line)
	}
	// 终端表格模式不输出这一行。
	_, stderr, _ := h.run(true, "auth", "login", "--no-browser")
	if strings.Contains(stderr, "login_pending") {
		t.Fatal("终端中不应输出 JSON 行")
	}
}

func TestFollowingMonitoringGuidance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(data any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": "success", "data": data})
		}
		switch r.URL.Path {
		case "/v1/nodes/following":
			ok(map[string]any{"nodes": []map[string]any{
				{"node_id": "n1", "name": "知乎热榜"},
				{"node_id": "monitoring:all", "name": "内容监控", "type": "monitoring", "scope": "all"},
				{"node_id": "monitoring:plan:7", "name": "英伟达监控", "type": "monitoring", "scope": "plan", "plan_id": 7},
				{"node_id": "monitoring:plan:12", "name": "苹果监控"},
			}})
		case "/v1/tabs/following":
			ok(map[string]any{"tab_info": []map[string]any{
				{"id": 1, "key": "weibo", "name": "微博"},
				{"id": 0, "key": "monitoring", "name": "内容监控", "type": "monitoring", "scope": "all", "child": []map[string]any{
					{"id": 0, "key": "monitoring:plan:7", "name": "英伟达", "type": "monitoring", "scope": "plan", "plan_id": 7},
				}},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	h := newHarness(t)
	t.Setenv("REBANG_API_BASE", srv.URL)
	t.Setenv(credentials.EnvToken, "rb_cli_valid")

	outJSON, stderr, code := h.run(false, "following")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	var res FollowingResult
	decode(t, outJSON, &res)
	if len(res.Nodes) != 4 || res.Nodes[2].Type != "monitoring" || res.Nodes[2].Scope != "plan" || res.Nodes[2].PlanID != 7 {
		t.Fatalf("JSON 应保留新增监控元数据字段：%+v", res.Nodes)
	}
	if len(res.Tabs) != 2 || res.Tabs[1].Children[0].PlanID != 7 {
		t.Fatalf("SubTab 应保留 plan_id：%+v", res.Tabs)
	}

	outMD, _, code := h.run(true, "following", "-o", "md")
	if code != 0 {
		t.Fatal(code)
	}
	for _, bad := range []string{"rebang list --node monitoring", "rebang list --tab monitoring"} {
		if strings.Contains(outMD, bad) {
			t.Fatalf("不应为监控虚拟关注项输出会报 400 的 list 命令：%q\n%s", bad, outMD)
		}
	}
	for _, want := range []string{
		"rebang list --node n1",
		"rebang list --tab weibo",
		"rebang monitor hits |",
		"rebang monitor hits --plan 7",
		"rebang monitor hits --plan 12",
	} {
		if !strings.Contains(outMD, want) {
			t.Fatalf("following 输出缺少 %q：\n%s", want, outMD)
		}
	}
}

func TestAccountAndSummaryUseServerIsVip(t *testing.T) {
	var serverIsVip int8
	var serverVipEndAt int64
	var insightCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(data any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": "success", "data": data})
		}
		switch r.URL.Path {
		case "/v1/user/account":
			ok(api.Account{ID: 7, Email: "u@example.com", EmailBound: true, IsVip: serverIsVip, VipEndAt: serverVipEndAt})
		case "/v1/item/insight":
			insightCalls++
			_, _ = w.Write([]byte(`{"code":200,"msg":"ok","data":{"summary_short":"总结","detail":{}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	h := newHarness(t)
	t.Setenv("REBANG_API_BASE", srv.URL)
	t.Setenv(credentials.EnvToken, "rb_cli_valid")

	// 本机时钟偏快（vip_end_at 已小于本机 Now），但服务端权威判定 is_vip=1：应识别为会员并放行 summary。
	serverIsVip = 1
	serverVipEndAt = time.Now().Add(-10 * time.Minute).Unix()
	out, stderr, code := h.run(false, "account")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	var acctView AccountView
	decode(t, out, &acctView)
	if !acctView.IsMember {
		t.Fatalf("is_vip=1 时应以服务端为准识别为会员：%+v", acctView)
	}
	if _, stderr, code := h.run(false, "summary", summaryKey); code != 0 || insightCalls != 1 {
		t.Fatalf("is_vip=1 时 summary 应成功：code=%d calls=%d stderr=%s", code, insightCalls, stderr)
	}

	// 本机时钟偏慢（vip_end_at 大于本机 Now），但服务端权威判定 is_vip=0：应拦截且不请求 /v1/item/insight。
	serverIsVip = 0
	serverVipEndAt = time.Now().Add(10 * time.Minute).Unix()
	out, _, code = h.run(false, "account")
	decode(t, out, &acctView)
	if code != 0 || acctView.IsMember {
		t.Fatalf("is_vip=0 时应识别为非会员：%+v", acctView)
	}
	if _, _, code := h.run(false, "summary", summaryKey); code != errs.ExitMembership || insightCalls != 1 {
		t.Fatalf("is_vip=0 时 summary 应退出码 4 且不发总结请求：code=%d calls=%d", code, insightCalls)
	}
}

func TestSearchHasMoreOnLimitTruncation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(data any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "msg": "success", "data": data})
		}
		switch r.URL.Path {
		case "/v1/item/search/options":
			ok(map[string]any{"timezone": "Asia/Shanghai", "tabs": []map[string]any{{"key": "weibo", "name": "微博"}}})
		case "/v1/item/search":
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			const total = 75
			start := (page - 1) * 50
			end := min(start+50, total)
			var list []map[string]any
			for i := start; i < end; i++ {
				list = append(list, map[string]any{
					"item_key": fmt.Sprintf("k%02d", i), "title": fmt.Sprintf("结果%02d", i),
					"tab_key": "weibo", "www_url": fmt.Sprintf("https://weibo.com/%d", i), "last_seen_at": 1763000000,
				})
			}
			ok(map[string]any{"page": page, "size": 50, "total": total, "has_more": end < total, "list": list})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	h := newHarness(t)
	t.Setenv("REBANG_API_BASE", srv.URL)
	t.Setenv(credentials.EnvToken, "rb_cli_valid")

	// 第 2 页返回 25 条（p.HasMore=false），--limit 60 只消费前 10 条截断：has_more 必须为 true。
	out, stderr, code := h.run(false, "search", "大模型", "-n", "60")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	var res SearchResult
	decode(t, out, &res)
	if len(res.Items) != 60 || res.Total != 75 || !res.HasMore {
		t.Fatalf("未消费完当页数据时 has_more 应为 true：len=%d total=%d has_more=%v", len(res.Items), res.Total, res.HasMore)
	}

	// --limit 75 恰好消费完第 2 页全部 25 条：has_more 为 false。
	out, stderr, code = h.run(false, "search", "大模型", "-n", "75")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	decode(t, out, &res)
	if len(res.Items) != 75 || res.Total != 75 || res.HasMore {
		t.Fatalf("消费完末页全部数据时 has_more 应为 false：len=%d total=%d has_more=%v", len(res.Items), res.Total, res.HasMore)
	}
}

func TestAuthLogoutProtectsCorruptedFileAndEnvTokenTrim(t *testing.T) {
	h := newHarness(t)
	// REBANG_TOKEN 带首尾空白与换行时应自动 TrimSpace 后正常鉴权。
	t.Setenv(credentials.EnvToken, "  rb_cli_valid\n")
	if _, stderr, code := h.run(false, "account"); code != 0 {
		t.Fatalf("带首尾空白的 REBANG_TOKEN 应鉴权成功：code=%d %s", code, stderr)
	}
	t.Setenv(credentials.EnvToken, "")

	// auth.json 版本过高或损坏时，auth logout 必须报错且不删除/覆盖原文件（保护 DeviceID）。
	p, err := credentials.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(os.Getenv("REBANG_CONFIG_DIR"), 0o700); err != nil {
		t.Fatal(err)
	}
	raw := `{"version":99,"device_id":"keep_device_id_on_logout","token":"rb_cli_valid"}`
	if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := h.run(false, "auth", "logout")
	if code != errs.ExitGeneral || !strings.Contains(stderr, "版本 99") {
		t.Fatalf("高版本凭证文件 logout 应报错：code=%d stderr=%s", code, stderr)
	}
	if got, err := os.ReadFile(p); err != nil || string(got) != raw {
		t.Fatalf("auth logout 不应改动或删除高版本 auth.json：err=%v got=%q", err, got)
	}
}

func TestAuthLogoutTrimsFileToken(t *testing.T) {
	h := newHarness(t)
	h.api.token = "rb_cli_xxx"
	p, err := credentials.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(os.Getenv("REBANG_CONFIG_DIR"), 0o700); err != nil {
		t.Fatal(err)
	}
	// auth.json 中的 token 含首尾空白与换行时，吊销请求必须发送去除空白后的干净 Bearer Token。
	raw := `{"version":1,"device_id":"dev_trim_logout","token":" rb_cli_xxx\n"}`
	if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	out, stderr, code := h.run(false, "auth", "logout")
	if code != 0 || stderr != "" {
		t.Fatalf("带首尾空白的文件 Token 应吊销成功：code=%d stderr=%q out=%s", code, stderr, out)
	}
	var res struct {
		LoggedIn bool `json:"logged_in"`
		Revoked  bool `json:"revoked"`
	}
	decode(t, out, &res)
	if res.LoggedIn || !res.Revoked {
		t.Fatalf("logout 输出应为已退出且已吊销：out=%s", out)
	}

	var logoutReq *http.Request
	for _, r := range h.api.requests {
		if r.URL.Path == "/v1/cli/auth/logout" {
			logoutReq = r
		}
	}
	if logoutReq == nil {
		t.Fatal("未向服务端发送 /v1/cli/auth/logout 吊销请求")
	}
	if got := logoutReq.Header.Get("Authorization"); got != "Bearer rb_cli_xxx" {
		t.Fatalf("吊销请求 Authorization 头应已去除空白：got=%q", got)
	}
	if tok, _ := credentials.Token(); tok != "" {
		t.Fatalf("logout 后本地 token 应已清除：got=%q", tok)
	}
}
