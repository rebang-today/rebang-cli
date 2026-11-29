package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/rebang-today/rebang-cli/internal/cli"
	"github.com/rebang-today/rebang-cli/internal/golden"
)

// longDesc 足够长，在预览区放不下，用来测试翻页。
var longDesc = strings.Repeat("第一条的描述，内容很长需要翻页才能看完。", 30)

func insightFake() *fakeSource {
	f := newFake()
	f.lists["|zhihu|"] = []cli.ListItem{
		{Title: "知乎第一", URL: "https://example.com/z1", Heat: "100万", ItemKey: "kz1", Desc: longDesc, PublishedAt: "2026-11-13T08:05:00Z"},
		{Title: "知乎第二", URL: "https://example.com/z2", ItemKey: "kz2", Desc: "第二条的描述"},
		{Title: "知乎第三", URL: "https://example.com/z3", ItemKey: "kz3"},
	}
	return f
}

func plainView(m *model) string { return golden.StripANSI(m.View()) }

func lineWith(v, s string) string {
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

// previewText 返回当前条目预览的全部纯文本行。
func previewText(m *model) string {
	w, _ := m.previewBox()
	return golden.StripANSI(strings.Join(m.previewContent(w), "\n"))
}

func TestPreviewContent(t *testing.T) {
	f := insightFake()
	m := start(t, f, Options{LoggedIn: true, Now: fixedNow})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	key(t, m, "l")
	pt := previewText(m)
	for _, s := range []string{"知乎 · 08:05 · 100万", "简介", "第一条的描述"} {
		if !strings.Contains(pt, s) {
			t.Fatalf("预览缺少 %q\n%s", s, pt)
		}
	}
	if strings.Contains(pt, "AI 总结") || strings.Contains(pt, "加载中") {
		t.Fatalf("交互界面暂不显示 AI 总结\n%s", pt)
	}
	key(t, m, "j")
	if pt := previewText(m); !strings.Contains(pt, "简介\n第二条的描述") {
		t.Fatalf("应显示简介\n%s", pt)
	}
	key(t, m, "j")
	if pt := previewText(m); !strings.Contains(pt, "暂无摘要") || strings.Contains(pt, "简介") {
		t.Fatalf("没有简介时应显示暂无摘要\n%s", pt)
	}
	// 预览占右栏约 40%，列表仍能滚动到最后一条。
	if ph := m.previewHeight(); ph != max(previewMinRows, m.bodyHeight()*2/5) || m.listHeight() != m.bodyHeight()-m.rightHead()-ph {
		t.Fatal(ph, m.listHeight())
	}
}

func TestPreviewHeadStyle(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(old)
	m := start(t, insightFake(), Options{LoggedIn: true, Now: fixedNow})
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 90})
	key(t, m, "l")
	if !strings.Contains(m.View(), stylePreviewHead.Render("简介")) {
		t.Fatal("小标题样式缺失")
	}
}

func TestPreviewPaging(t *testing.T) {
	f := insightFake()
	m := start(t, f, Options{LoggedIn: true, Now: fixedNow})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	key(t, m, "l")
	w, h := m.previewBox()
	n := len(m.previewContent(w))
	if n <= h || !strings.Contains(plainView(m), "↓ 更多") {
		t.Fatalf("内容应超出预览区并提示更多：%d/%d\n%s", n, h, plainView(m))
	}
	pages := 0
	for {
		key(t, m, " ")
		pages++
		if m.pvOff == 0 || pages > 20 {
			break
		}
		if m.pvOff+h < n && !strings.Contains(plainView(m), "↓ 更多") {
			t.Fatal("未到底时应提示更多")
		}
		if m.pvOff+h >= n && strings.Contains(plainView(m), "↓ 更多") {
			t.Fatal("到底后不再提示更多")
		}
	}
	if want := (n-h+h-1)/h + 1; pages != want || m.listCur != 0 {
		t.Fatalf("空格应逐屏翻到底再回到开头：%d 次，期望 %d", pages, want)
	}
	if !strings.Contains(plainView(m), "知乎 · 08:05 · 100万") {
		t.Fatal("回到开头")
	}
	// 换条目后回到顶部；放得下时空格不做任何事。
	key(t, m, " ")
	key(t, m, "j")
	if m.pvOff != 0 {
		t.Fatal("换条目后应回到顶部")
	}
	key(t, m, " ")
	if m.pvOff != 0 || m.listCur != 1 {
		t.Fatal("内容放得下时空格不做任何事")
	}
}

// TestPreviewMoreRow：放不下时最后一行专门放“↓ 更多”，不盖住正文；翻页不漏行。
func TestPreviewMoreRow(t *testing.T) {
	for _, sz := range [][2]int{{48, 16}, {100, 30}} {
		m := start(t, insightFake(), Options{Now: fixedNow})
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		if sz[0] < 56 {
			key(t, m, "p")
		} else {
			key(t, m, "l")
		}
		w, h := m.previewBox()
		all := m.previewContent(w)
		var seen []string
		for i := 0; i < 20; i++ {
			body := m.previewBody(w+2, h)
			last := strings.TrimSpace(golden.StripANSI(body[h-1]))
			more := m.pvOff+h-1 < len(all)
			if more && last != "↓ 更多" {
				t.Fatalf("%v 最后一行应只有“↓ 更多”：%q", sz, last)
			}
			for _, l := range body[:h-1] {
				seen = append(seen, strings.TrimSpace(golden.StripANSI(l)))
			}
			if !more {
				seen = append(seen, strings.TrimSpace(golden.StripANSI(body[h-1])))
			}
			key(t, m, " ")
			if m.pvOff == 0 {
				break
			}
		}
		joined := strings.Join(seen, "\n")
		for _, l := range all {
			if p := strings.TrimSpace(golden.StripANSI(l)); p != "" && !strings.Contains(joined, p) {
				t.Fatalf("%v 翻页漏掉了 %q", sz, p)
			}
		}
	}
}

func TestPreviewPlaceholderDesc(t *testing.T) {
	f := insightFake()
	f.lists["|zhihu|"][1].Desc = " [图片]  [图片] "
	f.lists["|zhihu|"][2].Desc = "[图片] 正文"
	m := start(t, f, Options{Now: fixedNow})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	key(t, m, "l", "j")
	if pt := previewText(m); strings.Contains(pt, "简介") || !strings.Contains(pt, "暂无摘要") {
		t.Fatalf("只有占位文字时不显示简介\n%s", pt)
	}
	key(t, m, "j")
	if pt := previewText(m); !strings.Contains(pt, "简介") {
		t.Fatalf("有正文时显示简介\n%s", pt)
	}
}

func TestPreviewLayouts(t *testing.T) {
	m := start(t, insightFake(), Options{LoggedIn: true, Now: fixedNow})
	key(t, m, "l")
	// 宽屏一律在榜单下方：129、130 与更宽都一样，只有两栏。
	for _, w := range []int{56, 129, 130, 200} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		v := plainView(m)
		if m.previewHeight() != max(previewMinRows, m.bodyHeight()*2/5) || strings.Count(lineWith(v, "知乎第一"), "│") != 1 || !strings.Contains(v, "───") {
			t.Fatalf("%d 列预览应在榜单下方\n%s", w, v)
		}
		if m.rightWidth() != w-m.leftWidth()-1 {
			t.Fatal("榜单占满右栏")
		}
	}
	key(t, m, "right")
	if m.focus != focusList {
		t.Fatal("→ 停在榜单")
	}
}

func TestPreviewHiddenWhenShort(t *testing.T) {
	m := start(t, insightFake(), Options{LoggedIn: true, Now: fixedNow})
	for _, sz := range [][2]int{{48, 30}, {100, 23}} {
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		if m.previewShown() || strings.Contains(plainView(m), "───") || strings.Contains(plainView(m), "简介") {
			t.Fatalf("%v 不应显示预览\n%s", sz, plainView(m))
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	if m.previewHeight() != previewMinRows+2 {
		t.Fatalf("24 行时预览占 40%%：%d", m.previewHeight())
	}
	// 预览区域不响应列表点击。
	y := 1 + m.rightHead() + m.listHeight() + 2
	if h := m.hitTest(m.rightX()+5, y); h.what == hitItem {
		t.Fatalf("点击预览不应选中条目：%+v", h)
	}
}

func TestPreviewNarrow(t *testing.T) {
	f := insightFake()
	m := start(t, f, Options{LoggedIn: true, Now: fixedNow})
	m.Update(tea.WindowSizeMsg{Width: 48, Height: 20})
	if m.previewShown() {
		t.Fatal("单栏默认不显示预览")
	}
	key(t, m, "p")
	v := plainView(m)
	if !m.previewFull() || !strings.Contains(v, "知乎第一") || !strings.Contains(v, "简介") || strings.Contains(v, "知乎第二") {
		t.Fatalf("p 应打开整栏预览\n%s", v)
	}
	// ↑↓ 仍移动榜单光标，预览跟着刷新。
	key(t, m, "j")
	if v := plainView(m); m.listCur != 1 || !strings.Contains(v, "第二条的描述") || !m.previewFull() {
		t.Fatalf("↓ 应移动光标并刷新预览\n%s", v)
	}
	key(t, m, "k", " ")
	if m.pvOff == 0 {
		t.Fatal("空格应翻页")
	}
	key(t, m, "esc")
	if m.previewFull() || !strings.Contains(plainView(m), "知乎第二") {
		t.Fatal("Esc 应回到榜单")
	}
	key(t, m, "p", "p")
	if m.previewFull() {
		t.Fatal("p 应回到榜单")
	}
	if m.previewOff {
		t.Fatal("单栏 p 不改变宽屏的预览开关")
	}
	// ← 关闭整栏预览并打开来源列表；变宽后不再是整栏预览。
	key(t, m, "p", "left")
	if m.previewFull() || !m.picking() {
		t.Fatal("← 应打开来源列表")
	}
	key(t, m, "right", "p")
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.Update(tea.WindowSizeMsg{Width: 48, Height: 20})
	if m.previewFull() {
		t.Fatal("窗口变化后回到榜单")
	}
}

func TestPreviewToggleSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), stateFileName)
	m := start(t, insightFake(), Options{LoggedIn: true, Now: fixedNow, StatePath: path})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	key(t, m, "p")
	if !m.previewOff || m.previewHeight() != 0 || strings.Contains(plainView(m), "───") {
		t.Fatal("p 应关闭预览")
	}
	m.SaveState()
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), `"preview": false`) {
		t.Fatalf("应保存预览开关：%s %v", b, err)
	}
	m2 := start(t, insightFake(), Options{LoggedIn: true, Now: fixedNow, StatePath: path})
	m2.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	if !m2.previewOff || m2.previewShown() {
		t.Fatal("重新启动后应保持关闭")
	}
	key(t, m2, "p")
	m2.SaveState()
	if m3 := start(t, insightFake(), Options{StatePath: path}); m3.previewOff {
		t.Fatal("再次打开后应保存为打开")
	}
}

func TestShortTime(t *testing.T) {
	now := fixedNow()
	cases := map[string]string{
		"":                     "",
		"bad":                  "",
		"2026-11-13T08:05:00Z": "08:05",
		"2026-10-01T08:05:00Z": "10月1日 08:05",
		"2025-10-01T08:05:00Z": "2025年10月1日",
	}
	for in, want := range cases {
		if got := shortTime(in, now); got != want {
			t.Errorf("%q → %q want %q", in, got, want)
		}
	}
}
