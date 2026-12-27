package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rebang-today/rebang-cli/internal/errs"
)

func TestListMany(t *testing.T) {
	h := newHarness(t)
	out, stderr, code := h.run(false, "list", "--tab", "weibo, zhihu,missing", "-n", "2", "--brief")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	var v struct {
		Lists []struct {
			Tab   string
			Items []BriefListItem
			Error *errs.Error
		}
	}
	decode(t, out, &v)
	// 顺序与参数一致；个别平台失败不影响其余平台。
	if len(v.Lists) != 3 || v.Lists[0].Tab != "weibo" || v.Lists[1].Tab != "zhihu" || len(v.Lists[1].Items) != 2 {
		t.Fatal(out)
	}
	if strings.Count(out, "\n") != 5 {
		t.Fatalf("每条应占一行：%s", out)
	}
	if e := v.Lists[2]; e.Tab != "missing" || e.Error == nil || e.Error.Code != errs.CodeNotFound || !strings.Contains(e.Error.Hint, "tabs --find") {
		t.Fatal(out)
	}
	out, _, code = h.run(false, "list", "--tab", "weibo,zhihu", "-n", "1", "-o", "md")
	if code != 0 || !strings.Contains(out, "## weibo\n\n1. ") || !strings.Contains(out, "## zhihu\n\n1. ") {
		t.Fatal(out)
	}
	// 二级 Tab 对每个平台都生效。
	before := len(h.api.requests)
	out, stderr, code = h.run(false, "list", "--tab", "top-tech,top-fin", "--sub-tab", "weekly", "-n", "1", "--brief")
	if code != 0 || strings.Count(out, `"sub_tab":"weekly"`) != 2 {
		t.Fatalf("%s %s", out, stderr)
	}
	for _, r := range h.api.requests[before:] {
		if got := r.URL.Query().Get("sub_tab"); got != "weekly" {
			t.Errorf("%s 的 sub_tab 为 %q", r.URL, got)
		}
	}
	if _, stderr, code := h.run(false, "list", "--tab", "missing,missing"); code != errs.ExitGeneral || !strings.Contains(stderr, errs.CodeNotFound) {
		t.Fatalf("%d %s", code, stderr)
	}
	for _, args := range [][]string{
		{"list", "--tab", "top,top-tech", "--exclude", "weibo"},
		{"list", "--tab", "a,b,c,d,e,f,g,h,i"},
		{"open", "1", "--tab", "weibo,zhihu", "--print"},
	} {
		if _, _, code := h.run(false, args...); code != errs.ExitUsage {
			t.Errorf("%v: %d", args, code)
		}
	}
}

// 必须带筛选的榜单自动使用默认筛选，并说明时间范围。
func TestListDefaultFilter(t *testing.T) {
	h := newHarness(t)
	out, stderr, code := h.run(false, "list", "--tab", "github", "-n", "1")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	var v ListResult
	decode(t, out, &v)
	last := h.api.requests[len(h.api.requests)-1].URL.Query()
	if v.Period != "今日" || last.Get("extra_filter") != "date_type=daily&chinese=false" {
		t.Fatalf("%s %v", out, last)
	}
	if out, _, _ := h.run(false, "list", "--tab", "weibo", "-n", "1"); strings.Contains(out, "period") {
		t.Fatal(out)
	}
}

func TestFindByName(t *testing.T) {
	h := newHarness(t)
	out, stderr, code := h.run(false, "tabs", "--find", "git hub")
	var tabs struct{ Tabs []MenuTab }
	decode(t, out, &tabs)
	if code != 0 || len(tabs.Tabs) != 1 || tabs.Tabs[0].Key != "github" {
		t.Fatalf("%s %s", out, stderr)
	}
	out, stderr, code = h.run(false, "nodes", "--find", "微博")
	if code != 0 || strings.Count(out, "n-weibo") != 1 {
		t.Fatalf("%s %s", out, stderr)
	}
	for _, c := range []string{"tabs", "nodes"} {
		if _, stderr, code := h.run(false, c, "--find", "不存在"); code != errs.ExitGeneral || !strings.Contains(stderr, errs.CodeNotFound) {
			t.Errorf("%s: %d %s", c, code, stderr)
		}
		if _, _, code := h.run(false, c, "--find", "微博", "--menu", "tech"); code != errs.ExitUsage {
			t.Errorf("%s: %d", c, code)
		}
	}
	if !matchName("B站", "bilibili", "哔哩哔哩") {
		t.Error("B站 应能找到哔哩哔哩")
	}
}

// 凭证文件存在但读不出来时，不能报告为未登录。
func TestUnreadableCredentials(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("需要文件权限生效")
	}
	h := newHarness(t)
	p := filepath.Join(os.Getenv("REBANG_CONFIG_DIR"), "auth.json")
	if err := os.WriteFile(p, []byte(`{"version":1,"token":"rb_cli_valid"}`), 0o000); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"account"}, {"search", "x"}, {"auth", "status"}} {
		out, stderr, code := h.run(false, args...)
		if code != errs.ExitGeneral || !strings.Contains(stderr, errs.CodeCredentialsUnreadable) || strings.Contains(stderr, "auth login") || out != "" {
			t.Errorf("%v: %d %s %s", args, code, out, stderr)
		}
	}
	// 不需要登录的榜单照常可用。
	if _, stderr, code := h.run(false, "list", "--tab", "weibo", "-n", "1"); code != 0 {
		t.Fatal(stderr)
	}
}
