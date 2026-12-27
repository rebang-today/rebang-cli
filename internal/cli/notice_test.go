package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rebang-today/rebang-cli/internal/config"
	"github.com/rebang-today/rebang-cli/internal/skill"
	"github.com/rebang-today/rebang-cli/internal/update"
)

// noticeEnv 准备一个有新版本缓存、且 Claude Code 中装有旧版 Skill 的环境。
func noticeEnv(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	setVersion(t, "1.0.0")
	if err := update.SaveState(update.State{LastCheck: time.Now(), LatestVersion: "1.1.0"}); err != nil {
		t.Fatal(err)
	}
	home := os.Getenv("REBANG_HOME")
	ag := skill.KnownAgents(home)[0]
	if err := os.MkdirAll(ag.Home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := skill.Install(ag, "0.9.0", false); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestJSONNotice(t *testing.T) {
	h := noticeEnv(t)
	out, _, code := h.run(false, "menus")
	if code != 0 {
		t.Fatal(code)
	}
	var v struct {
		Menus  []struct{ ID int64 }
		Notice *struct {
			Update *struct{ Current, Latest, Command string }
			Skill  *struct {
				Installed, Expected, Command string
				Dirs                         []string
			}
		} `json:"_notice"`
	}
	decode(t, out, &v)
	if len(v.Menus) != 2 || v.Notice == nil {
		t.Fatalf("应保留原字段并附加 _notice：%s", out)
	}
	u, s := v.Notice.Update, v.Notice.Skill
	if u == nil || u.Latest != "1.1.0" || u.Current != "1.0.0" || u.Command != "rebang update" {
		t.Fatalf("update 提醒不对：%s", out)
	}
	if s == nil || s.Installed != "0.9.0" || s.Expected != "1.0.0" || s.Command != "rebang skill install" ||
		len(s.Dirs) != 1 || !strings.HasSuffix(s.Dirs[0], filepath.Join(".claude", "skills", "rebang")) {
		t.Fatalf("skill 提醒不对：%s", out)
	}
	if !strings.HasPrefix(out, "{\n  \"menus\"") || !strings.HasSuffix(out, "}\n") {
		t.Fatalf("应保持缩进格式与原字段顺序：%s", out)
	}
}

func TestJSONNoticeOnlyWhenNeeded(t *testing.T) {
	h := noticeEnv(t)
	if out, _, _ := h.run(true, "menus"); strings.Contains(out, "_notice") {
		t.Fatal("table 格式不应附加提醒")
	}
	if out, _, _ := h.run(true, "menus", "-o", "json"); !strings.Contains(out, "_notice") {
		t.Fatal("终端中 -o json 也应附加提醒")
	}
	t.Setenv(EnvNoNotice, "1")
	if out, _, _ := h.run(false, "menus"); strings.Contains(out, "_notice") {
		t.Fatal("REBANG_NO_NOTICE=1 应关闭提醒")
	}
}

func TestJSONNoNoticeWhenCurrent(t *testing.T) {
	h := newHarness(t)
	setVersion(t, "1.1.0")
	if err := update.SaveState(update.State{LastCheck: time.Now(), LatestVersion: "1.1.0"}); err != nil {
		t.Fatal(err)
	}
	if out, _, _ := h.run(false, "menus"); strings.Contains(out, "_notice") {
		t.Fatalf("已是最新且未装 Skill 时不应提醒：%s", out)
	}
}

func TestJSONNoticeCheckFailureSilent(t *testing.T) {
	h := newHarness(t)
	setVersion(t, "1.0.0")
	// 缓存过期且清单地址不可用：检查失败应静默，结果照常输出。
	t.Setenv("REBANG_MANIFEST_URL", h.srv.URL+"/missing-manifest.json")
	out, errOut, code := h.run(false, "menus")
	if code != 0 || strings.Contains(out, "_notice") || errOut != "" {
		t.Fatalf("检查失败应静默：code=%d out=%s err=%s", code, out, errOut)
	}
}

// runTerminal 模拟标准输出与标准错误都是终端。
func runTerminal(h *harness, now time.Time, args ...string) (string, string, int) {
	var out, errb bytes.Buffer
	a := &App{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb,
		StdoutTTY: true, StderrTTY: true, Config: config.Default(),
		Now: func() time.Time { return now },
	}
	code := Execute(a, args)
	return out.String(), errb.String(), code
}

func TestNoticeHighlights(t *testing.T) {
	h := newHarness(t)
	setVersion(t, "1.0.0")
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(update.Manifest{Version: "1.1.0", Highlights: []string{
			"新增\x1b[31m历史榜单", "", strings.Repeat("长", 80), "3", "4", "5", "6"}})
	}))
	defer cdn.Close()
	t.Setenv("REBANG_MANIFEST_URL", cdn.URL)
	// 第一次联网读取，第二次来自缓存，内容应一致。
	for i := range 2 {
		out, _, _ := h.run(false, "menus")
		var v struct {
			Notice struct {
				Update struct{ Highlights []string }
			} `json:"_notice"`
		}
		decode(t, out, &v)
		hs := v.Notice.Update.Highlights
		if len(hs) != update.MaxHighlights || strings.Contains(hs[0], "\x1b") || !strings.Contains(hs[0], "历史榜单") ||
			len([]rune(hs[1])) != update.MaxHighlightRunes+1 {
			t.Fatalf("第 %d 次更新摘要不对：%q", i+1, hs)
		}
	}
}

func TestNoticeHomebrewCommand(t *testing.T) {
	h := noticeEnv(t)
	old := Executable
	Executable = func() (string, error) { return "/opt/homebrew/Cellar/rebang/1.0.0/bin/rebang", nil }
	t.Cleanup(func() { Executable = old })
	if out, _, _ := h.run(false, "menus"); !strings.Contains(out, `"brew upgrade rebang"`) {
		t.Fatalf("Homebrew 安装应提示 brew 命令：%s", out)
	}
}

func TestTerminalReminderOncePerDay(t *testing.T) {
	h := newHarness(t)
	setVersion(t, "1.0.0")
	now := time.Now()
	if err := update.SaveState(update.State{LastCheck: now.Add(48 * time.Hour), LatestVersion: "1.1.0", Highlights: []string{"新增历史榜单"}}); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := runTerminal(h, now, "menus")
	if code != 0 || strings.Contains(out, "1.1.0") {
		t.Fatalf("提示不应进入标准输出：%d %s", code, out)
	}
	for _, want := range []string{"1.1.0", "rebang update", "新增历史榜单"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("提示缺少 %q：%s", want, errOut)
		}
	}
	if _, errOut, _ = runTerminal(h, now.Add(time.Hour), "menus"); errOut != "" {
		t.Fatalf("一天内不应重复提示：%s", errOut)
	}
	// 期间重新检查版本不应清掉提示时间。
	update.Record(&update.Manifest{Version: "1.1.0"}, now.Add(2*time.Hour))
	if _, errOut, _ = runTerminal(h, now.Add(3*time.Hour), "menus"); errOut != "" {
		t.Fatalf("重新检查后不应重复提示：%s", errOut)
	}
	if _, errOut, _ = runTerminal(h, now.Add(25*time.Hour), "menus"); !strings.Contains(errOut, "1.1.0") {
		t.Fatalf("第二天应再次提示：%s", errOut)
	}
}

func TestTerminalReminderSkipped(t *testing.T) {
	h := noticeEnv(t)
	for _, args := range [][]string{{"menus", "-o", "json"}, {"version"}, {"menus", "--help"}, {"--version"}} {
		if _, errOut, _ := runTerminal(h, time.Now(), args...); errOut != "" {
			t.Errorf("%v 不应提示：%s", args, errOut)
		}
	}
	// 标准错误被重定向时不提示。
	if _, errOut, _ := h.run(true, "menus"); errOut != "" {
		t.Errorf("标准错误不是终端时不应提示：%s", errOut)
	}
	t.Setenv(EnvNoNotice, "1")
	if _, errOut, _ := runTerminal(h, time.Now(), "menus"); errOut != "" {
		t.Errorf("REBANG_NO_NOTICE=1 应关闭提示：%s", errOut)
	}
}
