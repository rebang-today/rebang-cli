package cli

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/rebang-today/rebang-cli/internal/errs"
	"github.com/rebang-today/rebang-cli/internal/output"
)

const (
	// trendDefaultDays 是 trend 默认统计的天数，所有登录用户都能用。
	trendDefaultDays = 3
	// trendSearchLimit 是统计上榜次数时最多读取的搜索结果数，控制一条命令占用的搜索额度。
	trendSearchLimit = 200
	// trendListDepth 是比较名次时查看的名次范围。
	trendListDepth = 50
	// trendMaxTabs、trendAutoTabs 分别是 --tab 可指定的平台数与自动选择的平台数。
	trendMaxTabs  = 4
	trendAutoTabs = 3
	// trendMaxEntries 是每个平台最多列出的条目数。
	trendMaxEntries = 8
	// trendMaxPlatforms 是列出次数的平台数，其余只给出名称。
	trendMaxPlatforms = 8
	// trendRetryWait 是请求过于频繁时再次尝试前的等待时间。
	trendRetryWait = 3 * time.Second
)

// trendHoursAgo 是与当前名次比较的历史整点，相对最近一个可比整点。
// 相邻的两个整点不能省略，否则会漏掉刚过去的高点，把回落看成上涨。
var trendHoursAgo = []int{8, 3, 1, 0}

// trendRankedTabs 是名次能反映热度的大众榜单，没有指定 --tab 时从中选择。
var trendRankedTabs = []string{"weibo", "baidu", "toutiao", "zhihu", "douyin", "bilibili", "kuaishou", "xiaohongshu", "baidu-tieba", "hupu"}

// 名次的变化方向。
const (
	directionUp   = "up"
	directionDown = "down"
	directionFlat = "flat"
	directionNew  = "new"
	directionOff  = "off"
)

var directionNames = map[string]string{
	directionUp: "上升", directionDown: "下降", directionFlat: "持平", directionNew: "刚上榜", directionOff: "已掉出",
}

// TrendPlatform 是话题在一个平台的上榜次数，同一标题只算一次。
type TrendPlatform struct {
	Tab       string `json:"tab"`
	Name      string `json:"name,omitempty"`
	Count     int    `json:"count"`
	FirstSeen string `json:"first_seen_at,omitempty"`
	LastSeen  string `json:"last_seen_at,omitempty"`
}

func (p TrendPlatform) label() string { return cmp.Or(p.Name, p.Tab) }

// TrendEntry 是一个条目的名次走势。
type TrendEntry struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	Direction string `json:"direction,omitempty"`
	// Ranks 与所在榜单的 Times 一一对应；nil 表示当时不在查看的名次范围内。
	Ranks []*int `json:"ranks"`
	// Heat 是最后一次在榜时的热度。
	Heat string `json:"heat,omitempty"`
}

// TrendList 是话题在一个平台榜单上的名次走势。
type TrendList struct {
	Tab    string `json:"tab"`
	Name   string `json:"name,omitempty"`
	SubTab string `json:"sub_tab,omitempty"`
	// Times 从早到晚，最后一个是现在。
	Times []string `json:"times,omitempty"`
	// CheckedTop 是查看的名次范围，例如 50 表示前 50 名。
	CheckedTop int `json:"checked_top,omitempty"`
	// FailedTimes 是没有取到的时间，不能当作不在榜。
	FailedTimes []string `json:"failed_times,omitempty"`
	// NoHistory 表示该榜单不支持历史，只有当前名次。
	NoHistory bool         `json:"no_history,omitempty"`
	Omitted   int          `json:"omitted,omitempty"`
	Error     *errs.Error  `json:"error,omitempty"`
	Items     []TrendEntry `json:"items"`
}

func (l TrendList) label() string { return cmp.Or(l.Name, l.Tab) }

// TrendResult 是 trend 命令的 JSON 输出。
type TrendResult struct {
	Query     string `json:"query"`
	StartDate string `json:"start_date,omitempty"`
	EndDate   string `json:"end_date,omitempty"`
	Days      int    `json:"days"`
	// Count 是全部平台的上榜次数之和。
	Count int `json:"count"`
	// Complete 为 false 时结果太多没有读完，各项次数都只是下限。
	Complete  bool            `json:"complete"`
	MemberTip *MemberTip      `json:"member_tip,omitempty"`
	Platforms []TrendPlatform `json:"platforms"`
	// OtherPlatforms 是次数较少、没有列入 Platforms 的平台名称。
	OtherPlatforms []string          `json:"other_platforms,omitempty"`
	Trends         []TrendList       `json:"trends"`
	Items          []BriefSearchItem `json:"items"`
}

// titleMatcher 判断标题是否含有全部关键词，忽略大小写。搜索会按词拆分，结果里有大量无关条目。
func titleMatcher(query string) func(string) bool {
	words := strings.Fields(strings.ToLower(query))
	return func(title string) bool {
		t := strings.ToLower(title)
		return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(t, w) })
	}
}

// trendExhausted 判断命中的条目是否已经读完：结果按相关度排序，标题含关键词的在前，末尾连续多条都不含时不必再翻页。
func trendExhausted(match func(string) bool) func([]SearchResultItem) bool {
	const tail = 10
	return func(items []SearchResultItem) bool {
		if len(items) < tail {
			return false
		}
		return !slices.ContainsFunc(items[len(items)-tail:], func(it SearchResultItem) bool { return match(it.Title) })
	}
}

// trendHours 返回要比较的历史整点，从早到晚。离现在不到半小时的整点与当前几乎相同，不参与比较。
func trendHours(now time.Time) []HistoryHour {
	base := now.In(cst).Add(-30 * time.Minute).Truncate(time.Hour)
	out := make([]HistoryHour, 0, len(trendHoursAgo))
	for _, ago := range trendHoursAgo {
		t := base.Add(-time.Duration(ago) * time.Hour)
		out = append(out, HistoryHour{Date: t.Format("2006-01-02"), Hour: t.Hour()})
	}
	return out
}

// countPlatforms 按平台统计上榜次数，次数多的在前。
func countPlatforms(items []SearchResultItem) []TrendPlatform {
	out := []TrendPlatform{}
	index := map[string]int{}
	seen := map[[2]string]bool{}
	for _, it := range items {
		i, ok := index[it.Source]
		if !ok {
			i = len(out)
			index[it.Source] = i
			out = append(out, TrendPlatform{Tab: it.Source, Name: it.SourceName, FirstSeen: it.FirstSeen})
		}
		p := &out[i]
		if k := [2]string{it.Source, it.Title}; !seen[k] {
			seen[k] = true
			p.Count++
		}
		if it.FirstSeen != "" && (p.FirstSeen == "" || it.FirstSeen < p.FirstSeen) {
			p.FirstSeen = it.FirstSeen
		}
		p.LastSeen = max(p.LastSeen, it.LastSeen)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

// trendTabs 选出需要比较名次的平台：只看比较时段（since 之后）内还在榜的，其余平台查了也没有名次。
// 平台较多时，最近一小时内仍在榜的优先，其次是次数多的。
func trendTabs(platforms []TrendPlatform, tabs []string, complete bool, since, now time.Time) []string {
	if len(tabs) > 0 && !complete {
		return tabs
	}
	allowed := tabs
	if len(allowed) == 0 {
		allowed = trendRankedTabs
	}
	from := since.In(cst).Format(time.RFC3339)
	active := now.In(cst).Add(-time.Hour).Format(time.RFC3339)
	out, left := []string{}, []string{}
	for _, p := range platforms {
		switch {
		case p.LastSeen < from || !slices.Contains(allowed, p.Tab):
		case p.LastSeen >= active:
			out = append(out, p.Tab)
		default:
			left = append(left, p.Tab)
		}
	}
	out = append(out, left...)
	if len(tabs) == 0 && len(out) > trendAutoTabs {
		out = out[:trendAutoTabs]
	}
	return out
}

// paced 依次启动 n 个请求，启动间隔固定，不等前一个返回：既不超过服务端的频率限制，也不必逐个等待。
func paced(ctx context.Context, n int, fn func(i int)) error {
	var wg sync.WaitGroup
	defer wg.Wait()
	for i := range n {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(allTabsInterval):
		}
		wg.Go(func() { fn(i) })
	}
	return nil
}

// pacedRetry 与 paced 相同，但因请求过于频繁而失败的会稍等后再取一次，避免别的命令正好同时在用时缺少几个时间点。
func pacedRetry(ctx context.Context, a *App, n int, fn func(i int) error) error {
	fails := make([]error, n)
	if err := paced(ctx, n, func(i int) { fails[i] = fn(i) }); err != nil {
		return err
	}
	var again []int
	for i, err := range fails {
		if err != nil && errs.From(err).Code == errs.CodeRateLimited {
			again = append(again, i)
		}
	}
	if len(again) == 0 {
		return nil
	}
	if err := a.Sleep(ctx, trendRetryWait); err != nil {
		return err
	}
	return paced(ctx, len(again), func(i int) { _ = fn(again[i]) })
}

// trendSnapshot 是一个平台在某个时间的榜单。
type trendSnapshot struct {
	time string
	res  *ListResult
	err  error
}

// fetchTrends 取各平台当前与几个历史整点的榜单，得出话题的名次走势。
func fetchTrends(ctx context.Context, a *App, tabs []string, match func(string) bool, now time.Time) ([]TrendList, *MemberTip, error) {
	c := a.Client()
	hours := trendHours(now)
	// 每个平台的快照从早到晚排列，最后一个是现在。
	snaps := make([][]trendSnapshot, len(tabs))
	last := len(hours)
	for i := range tabs {
		snaps[i] = make([]trendSnapshot, last+1)
	}
	if err := pacedRetry(ctx, a, len(tabs), func(i int) error {
		res, err := FetchList(ctx, c, ListRequest{Tab: tabs[i], Limit: trendListDepth})
		snaps[i][last] = trendSnapshot{time: now.In(cst).Format(time.RFC3339), res: res, err: err}
		return err
	}); err != nil {
		return nil, nil, err
	}

	type job struct{ tab, hour int }
	var jobs []job
	for i := range tabs {
		if s := snaps[i][last]; s.err == nil && s.res.HasHistory {
			for h := range hours {
				jobs = append(jobs, job{i, h})
			}
		}
	}
	if err := pacedRetry(ctx, a, len(jobs), func(n int) error {
		j := jobs[n]
		cur, h := snaps[j.tab][last].res, hours[j.hour]
		res, err := FetchList(ctx, c, ListRequest{Tab: cur.Tab, SubTab: cur.SubTab, noSubTab: cur.SubTab == "", History: &h, Limit: trendListDepth})
		snaps[j.tab][j.hour] = trendSnapshot{time: h.time().Format(time.RFC3339), res: res, err: err}
		return err
	}); err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	var tip *MemberTip
	out := make([]TrendList, 0, len(tabs))
	for i, tab := range tabs {
		cur := snaps[i][last]
		if cur.err != nil {
			out = append(out, TrendList{Tab: tab, Error: errs.From(cur.err), Items: []TrendEntry{}})
			continue
		}
		if tip == nil {
			tip = listMemberTip(cur.res.ContentAccess, a.Config.Web())
		}
		out = append(out, buildTrend(tab, snaps[i], match))
	}
	return out, tip, nil
}

// buildTrend 把一个平台各时间的榜单整理成条目的名次走势，snaps 从早到晚，最后一个是现在且一定取到了。
func buildTrend(tab string, snaps []trendSnapshot, match func(string) bool) TrendList {
	cur := snaps[len(snaps)-1].res
	out := TrendList{Tab: tab, SubTab: cur.SubTab, CheckedTop: len(cur.Items), NoHistory: !cur.HasHistory, Items: []TrendEntry{}}
	ok := []trendSnapshot{}
	for _, s := range snaps {
		switch {
		case s.err != nil:
			out.FailedTimes = append(out.FailedTimes, s.time)
		case s.res != nil:
			ok = append(ok, s)
		}
	}
	for _, s := range ok {
		out.Times = append(out.Times, s.time)
	}
	index := map[string]int{}
	for n, s := range ok {
		for _, it := range s.res.Items {
			if !match(it.Title) {
				continue
			}
			key := it.ItemKey
			if key == "" {
				key = it.Title
			}
			i, seen := index[key]
			if !seen {
				i = len(out.Items)
				index[key] = i
				out.Items = append(out.Items, TrendEntry{Ranks: make([]*int, len(ok))})
			}
			e := &out.Items[i]
			e.Title, e.URL, e.Heat = it.Title, readableURL(it.URL), it.Heat
			rank := it.Rank
			e.Ranks[n] = &rank
		}
	}
	// 当前名次靠前的在前，已经掉出的排在后面。
	rankNow := func(e TrendEntry) int {
		if r := e.Ranks[len(e.Ranks)-1]; r != nil {
			return *r
		}
		return trendListDepth + 1
	}
	sort.SliceStable(out.Items, func(i, j int) bool { return rankNow(out.Items[i]) < rankNow(out.Items[j]) })
	for i := range out.Items {
		out.Items[i].Direction = trendDirection(out.Items[i].Ranks, len(out.FailedTimes) > 0)
	}
	if n := len(out.Items) - trendMaxEntries; n > 0 {
		out.Omitted, out.Items = n, out.Items[:trendMaxEntries]
	}
	return out
}

// trendDirection 比较当前与最近的整点；相差不超过 1 名时再看更早一个整点，仍然如此算持平。
// 没有可比的历史名次，或有时间没取到因而无法确定是否刚上榜时返回空。
func trendDirection(ranks []*int, failed bool) string {
	last := len(ranks) - 1
	cur := ranks[last]
	if cur == nil {
		return directionOff
	}
	if last == 0 {
		return ""
	}
	if !slices.ContainsFunc(ranks[:last], func(r *int) bool { return r != nil }) {
		if failed {
			return ""
		}
		return directionNew
	}
	for i := last - 1; i >= 0 && i >= last-2; i-- {
		prev := trendListDepth + 1
		if r := ranks[i]; r != nil {
			prev = *r
		}
		switch d := prev - *cur; {
		case d > 1:
			return directionUp
		case d < -1:
			return directionDown
		}
	}
	return directionFlat
}

// DoTrend 统计话题的上榜次数，并比较它当前与过去几个整点的名次。
func DoTrend(ctx context.Context, a *App, query string, days int, tabs []string, limit int) (*TrendResult, error) {
	now := a.Now()
	match := titleMatcher(query)
	exhausted := trendExhausted(match)
	found, err := DoSearch(ctx, a.Client(), query, days, SearchFilter{Sources: tabs, enough: exhausted}, trendSearchLimit, now)
	if err != nil {
		return nil, err
	}
	complete := !found.HasMore || exhausted(found.Items)
	found.Items = slices.DeleteFunc(found.Items, func(it SearchResultItem) bool { return !match(it.Title) })
	platforms := countPlatforms(found.Items)
	// 条目较多时，先列出大众榜单上的，再按相关度。
	sort.SliceStable(found.Items, func(i, j int) bool {
		return slices.Contains(trendRankedTabs, found.Items[i].Source) && !slices.Contains(trendRankedTabs, found.Items[j].Source)
	})
	items := briefSearch(found).Items
	res := &TrendResult{
		Query: query, StartDate: found.StartDate, EndDate: found.EndDate, Days: days,
		Complete:  complete,
		MemberTip: searchMemberTip(found.accessRange, a.Config.Web()),
		Platforms: platforms, Trends: []TrendList{},
	}
	for i, p := range platforms {
		res.Count += p.Count
		if i >= trendMaxPlatforms {
			res.OtherPlatforms = append(res.OtherPlatforms, p.label())
		}
	}
	if len(platforms) > trendMaxPlatforms {
		res.Platforms = platforms[:trendMaxPlatforms]
	}
	if found.Days > 0 {
		res.Days = found.Days
	}
	if len(items) > limit {
		items = items[:limit]
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].FirstSeen < items[j].FirstSeen })
	res.Items = items

	if targets := trendTabs(platforms, tabs, complete, trendHours(now)[0].time(), now); len(targets) > 0 {
		var tip *MemberTip
		if res.Trends, tip, err = fetchTrends(ctx, a, targets, match, now); err != nil {
			return nil, err
		}
		for i := range res.Trends {
			for _, p := range platforms {
				if p.Tab == res.Trends[i].Tab {
					res.Trends[i].Name = p.Name
				}
			}
		}
		if res.MemberTip == nil {
			res.MemberTip = tip
		}
	}
	return res, nil
}

func newTrendCmd(a *App) *cobra.Command {
	var days, limit int
	var tabs []string
	cmd := &cobra.Command{
		Use:   "trend <关键词> [--days N] [--tab <key>[,<key>…]] [--limit N]",
		Short: "话题的上榜次数与名次走势（需登录）",
		Long: `统计标题含关键词的条目上过哪些平台、各几次，并比较它现在与过去几个整点的名次。

需要登录。默认统计近 3 天；更早的时间需要会员，否则返回退出码 4（membership_required）。
多个关键词用空格分开，标题要全部包含才算。`,
		Example: `  rebang trend 胖东来
  rebang trend 雷军 --tab weibo -o json
  rebang trend DeepSeek --days 30 --tab weibo -o json   # 最近 30 天上过几次微博热搜`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireLogin(); err != nil {
				return err
			}
			q := strings.Join(strings.Fields(strings.Join(args, " ")), " ")
			if q == "" {
				return errs.Usage("关键词不能为空")
			}
			if days < 1 {
				return errs.Usage("--days 取值范围 1~365")
			}
			if limit < 1 || limit > trendSearchLimit {
				return errs.Usage("--limit 取值范围 1~%d", trendSearchLimit)
			}
			keys := splitKeys(tabs)
			if len(keys) > trendMaxTabs {
				return errs.Usage("--tab 一次最多 %d 个平台", trendMaxTabs)
			}
			res, err := DoTrend(cmd.Context(), a, q, days, keys, limit)
			if err != nil {
				return err
			}
			rows := [][]string{}
			for _, l := range res.Trends {
				for _, e := range l.Items {
					rows = append(rows, []string{l.label(), e.Title, rankPath(e.Ranks), directionNames[e.Direction]})
				}
			}
			return a.Writer().Write(output.Result{
				Data:          res,
				Compact:       true,
				CompactNested: true,
				Columns:       []output.Column{{Title: "平台", Kind: output.KindDim}, {Title: "标题", Max: 50, Shrink: true}, {Title: "名次（从早到晚）"}, {Title: "走势", Kind: output.KindAccent}},
				Rows:          rows,
				Footer:        footer(a, trendSummary(res)),
				Markdown:      func() string { return trendMarkdown(res) },
			})
		},
	}
	cmd.Flags().IntVar(&days, "days", trendDefaultDays, "统计最近 N 天的上榜次数（1~365；普通用户只能用 1~3）")
	cmd.Flags().StringSliceVar(&tabs, "tab", nil, fmt.Sprintf("只看这些平台（Tab KEY），可重复或用逗号分隔，最多 %d 个；省略时统计全部平台，并自动选出 %d 个平台比较名次", trendMaxTabs, trendAutoTabs))
	cmd.Flags().IntVarP(&limit, "limit", "n", 12, fmt.Sprintf("最多列出的条目数（1~%d），不影响次数统计", trendSearchLimit))
	return cmd
}

// rankPath 把各时间的名次连成一行，例如“— → 12 → 3”。
func rankPath(ranks []*int) string {
	parts := make([]string, 0, len(ranks))
	for _, r := range ranks {
		if r == nil {
			parts = append(parts, "—")
			continue
		}
		parts = append(parts, strconv.Itoa(*r))
	}
	return strings.Join(parts, " → ")
}

// trendSummary 是给人看的次数统计与说明。
func trendSummary(res *TrendResult) string {
	var b strings.Builder
	least := ""
	if !res.Complete {
		least = "至少"
	}
	fmt.Fprintf(&b, "近 %d 天标题含「%s」的条目共上榜%s %d 次", res.Days, res.Query, least, res.Count)
	for i, p := range res.Platforms {
		sep := "、"
		if i == 0 {
			sep = "："
		}
		fmt.Fprintf(&b, "%s%s %d 次", sep, p.label(), p.Count)
	}
	if n := len(res.OtherPlatforms); n > 0 {
		fmt.Fprintf(&b, "，另有 %d 个平台", n)
	}
	b.WriteString("。")
	if len(res.Trends) == 0 {
		b.WriteString("\n最近几个小时不在主要榜单上，没有可比较的名次。")
	}
	for _, l := range res.Trends {
		switch {
		case l.Error != nil:
			fmt.Fprintf(&b, "\n%s 未取到：%s", l.label(), l.Error.Message)
		case len(l.FailedTimes) > 0:
			fmt.Fprintf(&b, "\n%s 有 %d 个时间没有取到，不代表当时不在榜。", l.label(), len(l.FailedTimes))
		case l.NoHistory:
			fmt.Fprintf(&b, "\n%s 不支持历史，只有当前名次。", l.label())
		}
	}
	if t := res.MemberTip; t != nil {
		b.WriteString("\n" + t.Message + " " + t.URL)
	}
	return b.String()
}

func trendMarkdown(res *TrendResult) string {
	var b strings.Builder
	b.WriteString(strings.ReplaceAll(trendSummary(res), "\n", "\n\n") + "\n")
	for _, l := range res.Trends {
		if len(l.Items) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n\n", l.label())
		for _, e := range l.Items {
			fmt.Fprintf(&b, "- %s：%s", output.MDLink(e.Title, e.URL), rankPath(e.Ranks))
			if d := directionNames[e.Direction]; d != "" {
				fmt.Fprintf(&b, "（%s）", d)
			}
			b.WriteString("\n")
		}
	}
	if len(res.Items) > 0 {
		b.WriteString("\n## 上榜条目\n\n")
		for _, it := range res.Items {
			names := make([]string, 0, len(it.Sources))
			for _, s := range it.Sources {
				names = append(names, output.MDLink(s.Name, s.URL))
			}
			fmt.Fprintf(&b, "- %s — %s，%s 至 %s\n", it.Title, strings.Join(names, "、"), formatShort(it.FirstSeen), formatShort(it.LastSeen))
		}
	}
	return b.String()
}
