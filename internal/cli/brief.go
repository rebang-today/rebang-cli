package cli

import (
	"fmt"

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

// BriefListItem 是 list --brief 的条目：只保留挑选与打开原文需要的字段。
type BriefListItem struct {
	Rank      int    `json:"rank"`
	Title     string `json:"title"`
	Heat      string `json:"heat,omitempty"`
	Label     string `json:"label,omitempty"`
	URL       string `json:"url"`
	MobileURL string `json:"mobile_url,omitempty"`
}

// BriefListResult 是 list --brief 的 JSON 输出，除条目外与 ListResult 相同。
type BriefListResult struct {
	ListResult
	Items []BriefListItem `json:"items"`
}

func briefList(res *ListResult) *BriefListResult {
	out := &BriefListResult{ListResult: *res, Items: make([]BriefListItem, 0, len(res.Items))}
	for _, it := range res.Items {
		out.Items = append(out.Items, BriefListItem{Rank: it.Rank, Title: it.Title, Heat: it.Heat, Label: it.Label, URL: it.URL, MobileURL: it.MobileURL})
	}
	return out
}

// BriefSource 是同一标题在某个来源的链接。
type BriefSource struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	MobileURL string `json:"mobile_url,omitempty"`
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
		src := BriefSource{Name: name, URL: it.URL, MobileURL: it.MobileURL}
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
