package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rebang-today/rebang-cli/internal/api"
	"github.com/rebang-today/rebang-cli/internal/errs"
	"github.com/rebang-today/rebang-cli/internal/output"
)

// SearchResultItem 是 search 命令输出的条目。
type SearchResultItem struct {
	Title      string `json:"title"`
	URL        string `json:"url"`
	MobileURL  string `json:"mobile_url,omitempty"`
	Snippet    string `json:"snippet,omitempty"`
	Source     string `json:"source"`
	SourceName string `json:"source_name,omitempty"`
	ItemKey    string `json:"item_key"`
	FirstSeen  string `json:"first_seen_at,omitempty"`
	LastSeen   string `json:"last_seen_at,omitempty"`
}

// SearchResult 是 search 命令的 JSON 输出。
type SearchResult struct {
	Query     string             `json:"query"`
	TimeRange string             `json:"time_range"`
	StartDate string             `json:"start_date,omitempty"`
	EndDate   string             `json:"end_date,omitempty"`
	Days      int                `json:"days,omitempty"`
	Sources   []string           `json:"sources,omitempty"`
	Exclude   []string           `json:"exclude_sources,omitempty"`
	Sort      string             `json:"sort,omitempty"`
	Total     int64              `json:"total"`
	HasMore   bool               `json:"has_more"`
	MemberTip *MemberTip         `json:"member_tip,omitempty"`
	Items     []SearchResultItem `json:"items"`

	accessRange *api.SearchRange
}

// SearchWindow 把 --days 转换为服务端的 time_range 参数。
// 0 表示使用服务端默认值；1、3、7、30、90、365 是服务端的固定范围（普通用户可用 1 和 3），其余天数为自定义日期。
func SearchWindow(days int, now time.Time) (timeRange, start, end string, err error) {
	switch days {
	case 0:
		return "", "", "", nil
	case 1:
		return "today", "", "", nil
	case 3, 7, 30, 90, 365:
		return strconv.Itoa(days) + "d", "", "", nil
	}
	if days < 0 || days > 365 {
		return "", "", "", errs.Usage("--days 取值范围 1~365")
	}
	today := now.In(cst)
	return "custom", today.AddDate(0, 0, -(days - 1)).Format("2006-01-02"), today.Format("2006-01-02"), nil
}

// highlightStripper 去掉服务端插入的高亮标记，输出给人和 Agent 的都是原文。
var highlightStripper = strings.NewReplacer(api.HighlightStart, "", api.HighlightEnd, "")

// searchMembership 说明非会员可搜的天数。天数以服务端说明为准；旧版服务端没有说明时不猜天数。
func searchMembership(err error) error {
	var a *api.APIError
	if errors.As(err, &a) && strings.Contains(a.Msg, "天") {
		return errs.Membership(strings.TrimSuffix(a.Msg, "。"))
	}
	return errs.Membership("超出非会员可搜索的时间范围，去掉 --days 可按默认范围搜索，开通会员后可搜近一年")
}

// SearchFilter 是搜索的来源与排序条件；Sources 与 Exclude 互斥。
type SearchFilter struct {
	Sources []string
	Exclude []string
	Sort    string
	// enough 不为 nil 时，已读取的条目满足条件就不再翻页。
	enough func([]SearchResultItem) bool
}

// DoSearch 执行搜索并按 limit 翻页。
func DoSearch(ctx context.Context, c *api.Client, query string, days int, f SearchFilter, limit int, now time.Time) (*SearchResult, error) {
	tr, start, end, err := SearchWindow(days, now)
	if err != nil {
		return nil, err
	}
	sources, sort := f.Sources, f.Sort
	res := &SearchResult{Query: query, TimeRange: tr, StartDate: start, EndDate: end, Sources: sources, Exclude: f.Exclude, Sort: sort, Items: []SearchResultItem{}}
	if res.TimeRange == "" {
		res.TimeRange = "default"
	}
	names := map[string]string{}
	if _, opts, err := c.SearchOptions(ctx); err == nil {
		for _, o := range opts {
			names[o.Key] = o.Name
		}
	}
	size := limit
	if size > 50 {
		size = 50
	}
	for page := 1; ; page++ {
		p, err := c.Search(ctx, api.SearchQuery{Query: query, TabKeys: sources, ExcludeTabKeys: f.Exclude, TimeRange: tr, StartDate: start, EndDate: end, Sort: sort, Page: page, Size: size})
		if err != nil {
			mapped := api.MapError(err)
			if errs.ExitCode(mapped) == errs.ExitMembership {
				return nil, searchMembership(err)
			}
			if len(sources)+len(f.Exclude) > 0 && errs.ExitCode(mapped) == errs.ExitUsage {
				var e *errs.Error
				if errors.As(mapped, &e) {
					e.Hint = "来源 KEY 用 rebang tabs --all 查询；个别来源不支持搜索，去掉后重试"
				}
			}
			return nil, mapped
		}
		res.Total = p.Total
		if r := p.Range; r != nil {
			// 以服务端实际搜索的范围为准，没有指定 --days 时也能说明搜了几天。
			res.StartDate, res.EndDate, res.Days, res.accessRange = r.StartDate, r.EndDate, r.Days, r
		}
		consumed := 0
		for _, it := range p.List {
			if len(res.Items) >= limit {
				break
			}
			consumed++
			res.Items = append(res.Items, SearchResultItem{
				Title: highlightStripper.Replace(it.Title), URL: it.URL, MobileURL: it.MobileURL, Snippet: highlightStripper.Replace(it.Snippet),
				Source: it.TabKey, SourceName: names[it.TabKey], ItemKey: it.ItemKey,
				FirstSeen: formatUnix(it.CreatedAt), LastSeen: formatUnix(it.LastSeenAt),
			})
		}
		// 当页因触达 --limit 提前截断仍有未消费条目时，保留 has_more = true。
		res.HasMore = p.HasMore || consumed < len(p.List)
		if !p.HasMore || len(res.Items) >= limit || len(p.List) == 0 || (f.enough != nil && f.enough(res.Items)) {
			break
		}
	}
	return res, nil
}

func newSearchCmd(a *App) *cobra.Command {
	var days, limit int
	var brief bool
	var sources, exclude []string
	var sort string
	cmd := &cobra.Command{
		Use:   "search <关键词> [--days N] [--source … | --exclude …] [--sort latest] [--limit N] [--brief]",
		Short: "搜索热榜条目",
		Long: `搜索热榜条目。

需要登录。普通用户默认搜索近 3 天，也可以缩小到 1~2 天、指定或排除来源、按时间排序；
更早的时间需要会员，否则返回退出码 4（membership_required）。`,
		Example: `  rebang search 大模型
  rebang search 英伟达 --days 7 --source weibo --source zhihu -o json
  rebang search 英伟达 --exclude douyin,bilibili
  rebang search 英伟达 --days 7 -n 200 --brief -o json`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireLogin(); err != nil {
				return err
			}
			q := strings.TrimSpace(strings.Join(args, " "))
			if q == "" {
				return errs.Usage("关键词不能为空")
			}
			if limit < 1 || limit > 200 {
				return errs.Usage("--limit 取值范围 1~200")
			}
			if sort != "" && sort != "relevance" && sort != "latest" {
				return errs.Usage("--sort 可选 relevance、latest")
			}
			srcs, excl := splitKeys(sources), splitKeys(exclude)
			if len(srcs) > 0 && len(excl) > 0 {
				return errs.Usage("--source 与 --exclude 不能同时使用")
			}
			res, err := DoSearch(cmd.Context(), a.Client(), q, days, SearchFilter{Sources: srcs, Exclude: excl, Sort: sort}, limit, a.Now())
			if err != nil {
				return err
			}
			res.MemberTip = searchMemberTip(res.accessRange, a.Config.Web())
			foot := fmt.Sprintf("共 %d 条结果", res.Total)
			if t := res.MemberTip; t != nil {
				foot += "\n" + t.Message + " " + t.URL
			}
			var data any = res
			if brief {
				data = briefSearch(res)
			}
			rows := [][]string{}
			for i, it := range res.Items {
				src := it.SourceName
				if src == "" {
					src = it.Source
				}
				rows = append(rows, []string{strconv.Itoa(i + 1), it.Title, src, formatShort(it.LastSeen), it.URL})
			}
			return a.Writer().Write(output.Result{
				Data:    data,
				Compact: brief,
				Columns: []output.Column{{Title: "#", Kind: output.KindRank}, {Title: "标题", Max: 60, Shrink: true}, {Title: "来源", Max: 12, Kind: output.KindAccent}, {Title: "最后在榜", Kind: output.KindDim}, {Title: "链接", Max: 60, Kind: output.KindDim}},
				Rows:    rows,
				Footer:  footer(a, foot),
				Markdown: func() string {
					var b strings.Builder
					fmt.Fprintf(&b, "搜索「%s」共 %d 条结果\n\n", q, res.Total)
					for i, it := range res.Items {
						src := it.SourceName
						if src == "" {
							src = it.Source
						}
						fmt.Fprintf(&b, "%d. %s — %s，%s\n", i+1, output.MDLink(it.Title, it.URL), src, formatShort(it.LastSeen))
					}
					if t := res.MemberTip; t != nil {
						fmt.Fprintf(&b, "\n> %s %s\n", t.Message, t.URL)
					}
					return b.String()
				},
			})
		},
	}
	cmd.Flags().IntVar(&days, "days", 0, "搜索最近 N 天（1~365；默认普通用户近 3 天、会员近一年；普通用户只能用 1~3）")
	cmd.Flags().StringSliceVar(&sources, "source", nil, "限定来源（Tab KEY），可重复或用逗号分隔")
	cmd.Flags().StringSliceVar(&exclude, "exclude", nil, "排除来源（Tab KEY），可重复或用逗号分隔；与 --source 互斥")
	cmd.Flags().IntVarP(&limit, "limit", "n", 20, "最多返回条数（1~200）")
	cmd.Flags().BoolVar(&brief, "brief", false, "精简 JSON：合并标题相同的结果，去掉摘要，每条一行；适合先浏览大量结果")
	cmd.Flags().StringVar(&sort, "sort", "", "排序：relevance（默认）或 latest")
	return cmd
}

func formatShort(rfc string) string {
	t, err := time.Parse(time.RFC3339, rfc)
	if err != nil {
		return ""
	}
	return t.In(cst).Format("2006-01-02 15:04")
}

// splitKeys 拆分可重复、可逗号分隔的 Tab KEY 参数，去掉空白与空项。
func splitKeys(values []string) []string {
	var out []string
	for _, s := range values {
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}
