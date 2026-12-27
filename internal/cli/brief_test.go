package cli

import (
	"strings"
	"testing"

	"github.com/rebang-today/rebang-cli/internal/credentials"
	"github.com/rebang-today/rebang-cli/internal/errs"
)

// 精简模式合并标题相同的结果，保留各来源链接，并且每条占一行。
func TestSearchBriefMergesSameTitle(t *testing.T) {
	h := newHarness(t)
	t.Setenv(credentials.EnvToken, "rb_cli_valid")
	out, stderr, code := h.run(false, "search", "合并", "--brief")
	if code != 0 {
		t.Fatalf("%d %s", code, stderr)
	}
	var v BriefSearchResult
	decode(t, out, &v)
	if len(v.Items) != 2 || v.Total != 3 || v.Days != 3 || v.StartDate != "2026-12-23" {
		t.Fatal(out)
	}
	first := v.Items[0]
	if len(first.Sources) != 2 || first.Sources[0].URL != "https://weibo.com/1?a=1&b=2" || strings.Contains(out, "mobile_url") || first.Sources[1].Name != "zhihu" {
		t.Fatalf("%+v", first)
	}
	if first.FirstSeen != formatUnix(1763000000) || first.LastSeen != formatUnix(1763000300) {
		t.Fatalf("%+v", first)
	}
	if lines := strings.Split(strings.TrimSpace(out), "\n"); len(lines) != 2 || strings.Contains(out, "snippet") || strings.Contains(out, "\\u0026") {
		t.Fatalf("lines = %d: %s", len(lines), out)
	}
}

func TestListBrief(t *testing.T) {
	h := newHarness(t)
	out, _, code := h.run(false, "list", "--node", "n-weibo", "-n", "3", "--brief")
	if code != 0 {
		t.Fatal(code)
	}
	var v BriefListResult
	decode(t, out, &v)
	if len(v.Items) != 3 || v.Items[2].Rank != 3 || v.Items[0].Heat != "1.2万" || strings.Contains(out, "extra_info") || strings.Contains(out, "snapshot_id") || strings.Count(out, "\n") != 3 {
		t.Fatal(out)
	}
}

// 会员提示只在结果确实受限时出现。
func TestMemberTip(t *testing.T) {
	h := newHarness(t)
	t.Setenv(credentials.EnvToken, "rb_cli_valid")
	tip := func(args ...string) *MemberTip {
		t.Helper()
		out, stderr, code := h.run(false, args...)
		if code != 0 {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
		var v struct {
			MemberTip *MemberTip `json:"member_tip"`
		}
		decode(t, out, &v)
		return v.MemberTip
	}
	got := tip("search", "合并")
	if got == nil || got.Message != "本次搜索范围是最近 3 天，开通热榜会员后可放宽到近一年。" || !strings.HasSuffix(got.URL, "/pricing") {
		t.Fatalf("%+v", got)
	}
	if tip("search", "合并", "--brief") == nil {
		t.Fatal("精简模式也要有提示")
	}
	if got := tip("search", "合并", "--days", "1"); got != nil {
		t.Fatalf("只搜今天不提示: %+v", got)
	}
	if got := tip("search", "大模型"); got != nil {
		t.Fatalf("旧版服务端没有范围信息，不提示: %+v", got)
	}
	if got := tip("list", "--node", "preview"); got == nil || !strings.Contains(got.Message, "前 10 条") {
		t.Fatalf("%+v", got)
	}
	if got := tip("list", "--node", "n-weibo"); got != nil {
		t.Fatalf("%+v", got)
	}
	h.api.vip = true
	if got := tip("search", "合并"); got != nil {
		t.Fatalf("会员不提示: %+v", got)
	}
}

func TestSearchQuotaExceeded(t *testing.T) {
	h := newHarness(t)
	t.Setenv(credentials.EnvToken, "rb_cli_valid")
	_, stderr, code := h.run(false, "search", "额度")
	var e struct{ Error errs.Error }
	decode(t, stderr, &e)
	if code != errs.ExitRateLimited || e.Error.Code != errs.CodeQuotaExceeded || !strings.Contains(e.Error.Message, "明天") {
		t.Fatalf("%d %s", code, stderr)
	}
}

// 只还原汉字，其余编码保持原样，链接含义不变。
func TestReadableURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://s.weibo.com/weibo?q=%23%E5%BE%AE%E5%8D%9A%23&t=1": "https://s.weibo.com/weibo?q=%23微博%23&t=1",
		"https://e.com/a%20b%26c%2Fd%EF%BC%8C%E4%BD%A0":            "https://e.com/a%20b%26c%2Fd%EF%BC%8C你",
		"https://e.com/%C4%A3%B0%E5?x=100%":                        "https://e.com/%C4%A3%B0%E5?x=100%",
		"https://e.com/%F0%A0%80%80":                               "https://e.com/𠀀",
		"https://e.com/%E4%BD":                                     "https://e.com/%E4%BD",
	} {
		if got := readableURL(in); got != want {
			t.Errorf("readableURL(%q) = %q, want %q", in, got, want)
		}
	}
}
