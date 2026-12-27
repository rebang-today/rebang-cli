package cli

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rebang-today/rebang-cli/internal/api"
)

// MemberTip 在结果因为没有会员而变少时附带（D-73）：Agent 把它写在回答结尾。
// 天数与条数都来自服务端，规则调整后不需要更新客户端与 skill。
type MemberTip struct {
	Message string `json:"message"`
	URL     string `json:"url"`
}

// searchMemberTip 只在搜索已经用满非会员的天数时给出提示；用户主动只搜今天时不提示。
// 旧版服务端不返回范围，此时没有提示。
func searchMemberTip(r *api.SearchRange, web string) *MemberTip {
	if r == nil || r.MemberDays <= r.MaxDays || r.Days < r.MaxDays {
		return nil
	}
	return &MemberTip{
		Message: fmt.Sprintf("本次搜索范围是最近 %d 天，开通热榜会员后可放宽到%s。", r.Days, daysText(r.MemberDays)),
		URL:     web + "/pricing",
	}
}

func daysText(days int) string {
	if days == 365 || days == 366 {
		return "近一年"
	}
	return fmt.Sprintf("近 %d 天", days)
}

// listMemberTip 在榜单只显示前几条时给出提示。
func listMemberTip(a *api.ContentAccess, web string) *MemberTip {
	if a == nil || a.Mode != "preview" {
		return nil
	}
	return &MemberTip{
		Message: fmt.Sprintf("该榜单非会员只能看前 %d 条，开通热榜会员后可查看完整榜单。", a.PreviewLimit),
		URL:     web + "/pricing",
	}
}

// readableURL 把链接中百分号编码的汉字还原，其余编码保持原样，因此链接含义不变，也能直接放进 Markdown。
// 微博、百度的链接里带着整个标题，编码后的长度是原文的三倍，会占用 Agent 大量上下文。
func readableURL(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if r, n := escapedHan(s[i:]); n > 0 {
			b.WriteRune(r)
			i += n
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// escapedHan 识别开头的一个编码汉字（%E4%BD%A0），返回该字与占用的长度；不是时长度为 0。
func escapedHan(s string) (rune, int) {
	for n := 9; n <= 12; n += 3 {
		if len(s) < n || strings.Count(s[:n], "%") != n/3 {
			return 0, 0
		}
		raw, err := url.PathUnescape(s[:n])
		if err != nil {
			return 0, 0
		}
		if r, size := utf8.DecodeRuneInString(raw); size == len(raw) && unicode.Is(unicode.Han, r) {
			return r, n
		}
	}
	return 0, 0
}

// BriefListItem 是 list --brief 的条目：只保留挑选与引用需要的字段，链接只留一个。
type BriefListItem struct {
	Rank  int    `json:"rank"`
	Title string `json:"title"`
	Heat  string `json:"heat,omitempty"`
	Label string `json:"label,omitempty"`
	URL   string `json:"url"`
}

// BriefListResult 是 list --brief 的 JSON 输出，除条目外与 ListResult 相同。
type BriefListResult struct {
	ListResult
	Items []BriefListItem `json:"items"`
}

func briefList(res *ListResult) *BriefListResult {
	out := &BriefListResult{ListResult: *res, Items: make([]BriefListItem, 0, len(res.Items))}
	// 快照 ID 很长，只用于翻页，精简输出中没有用处。
	out.SnapshotID = ""
	// 实时榜单的这两个时间与 refreshed_at 几乎相同，只在看历史时有用。
	if out.Date == "" {
		out.CheckedAt, out.NextRefreshAt = "", ""
	}
	for _, it := range res.Items {
		out.Items = append(out.Items, BriefListItem{Rank: it.Rank, Title: it.Title, Heat: it.Heat, Label: it.Label, URL: readableURL(it.URL)})
	}
	return out
}

// BriefSource 是同一标题在某个来源的链接。
type BriefSource struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// BriefSearchItem 是 search --brief 的条目：标题完全相同的结果合并成一条。
type BriefSearchItem struct {
	Title string `json:"title"`
	// FirstSeen、LastSeen 取合并后各来源中最早与最晚的在榜时间。
	FirstSeen string        `json:"first_seen_at,omitempty"`
	LastSeen  string        `json:"last_seen_at,omitempty"`
	Sources   []BriefSource `json:"sources"`
}

// BriefSearchResult 是 search --brief 的 JSON 输出，除条目外与 SearchResult 相同。
type BriefSearchResult struct {
	SearchResult
	Items []BriefSearchItem `json:"items"`
}

func briefSearch(res *SearchResult) *BriefSearchResult {
	out := &BriefSearchResult{SearchResult: *res, Items: []BriefSearchItem{}}
	index := map[string]int{}
	for _, it := range res.Items {
		name := it.SourceName
		if name == "" {
			name = it.Source
		}
		src := BriefSource{Name: name, URL: readableURL(it.URL)}
		i, seen := index[it.Title]
		if !seen {
			index[it.Title] = len(out.Items)
			out.Items = append(out.Items, BriefSearchItem{Title: it.Title, FirstSeen: it.FirstSeen, LastSeen: it.LastSeen, Sources: []BriefSource{src}})
			continue
		}
		b := &out.Items[i]
		b.Sources = append(b.Sources, src)
		// 时间都是北京时间的 RFC 3339，可直接按字符串比较。
		if it.FirstSeen != "" && (b.FirstSeen == "" || it.FirstSeen < b.FirstSeen) {
			b.FirstSeen = it.FirstSeen
		}
		if it.LastSeen > b.LastSeen {
			b.LastSeen = it.LastSeen
		}
	}
	return out
}
