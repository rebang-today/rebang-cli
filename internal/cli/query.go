package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rebang-today/rebang-cli/internal/api"
	"github.com/rebang-today/rebang-cli/internal/credentials"
	"github.com/rebang-today/rebang-cli/internal/errs"
	"github.com/rebang-today/rebang-cli/internal/output"
)

func tokenNow() (string, credentials.Source) { return credentials.Token() }

func newMenusCmd(a *App) *cobra.Command {
	return &cobra.Command{
		Use:   "menus",
		Short: "列出菜单（综合、科技、娱乐…）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			menus, err := a.Client().Menus(cmd.Context())
			if err != nil {
				return api.MapError(err)
			}
			rows := make([][]string, 0, len(menus))
			for _, m := range menus {
				rows = append(rows, []string{strconv.FormatInt(m.ID, 10), m.Key, m.Name})
			}
			return a.Writer().Write(output.Result{
				Data:    map[string]any{"menus": menus},
				Columns: []output.Column{{Title: "ID", Kind: output.KindDim}, {Title: "KEY", Kind: output.KindAccent}, {Title: "名称"}},
				Rows:    rows,
				Footer:  footer(a, "查看菜单下的 Tab：rebang tabs --menu <ID>"),
			})
		},
	}
}

// footer 只在 table 与 md 模式下给人看的下一步提示。
func footer(a *App, s string) string {
	if a.Format() == output.Table {
		return "\n" + s
	}
	return ""
}

// resolveMenu 支持菜单 ID、KEY 或名称。
func resolveMenu(ctx context.Context, c *api.Client, s string) (api.Menu, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return api.Menu{}, errs.Usage("请用 --menu 指定菜单（ID、KEY 或名称），运行 rebang menus 查看")
	}
	if id, err := strconv.ParseInt(s, 10, 64); err == nil && id > 0 {
		return api.Menu{ID: id}, nil
	}
	menus, err := c.Menus(ctx)
	if err != nil {
		return api.Menu{}, api.MapError(err)
	}
	for _, m := range menus {
		if strings.EqualFold(m.Key, s) || m.Name == s {
			return m, nil
		}
	}
	return api.Menu{}, errs.New(errs.ExitUsage, errs.CodeInvalidArgument, fmt.Sprintf("找不到菜单 %q", s), "运行 rebang menus 查看可用菜单")
}

// MenuTab 是 tabs --all 输出的 Tab，Menus 为它出现的菜单 KEY。
type MenuTab struct {
	api.Tab
	Menus []string `json:"menus"`
}

// allTabs 汇总全部菜单下的 Tab。同一个 Tab 可能出现在多个菜单中，按 KEY 去重并保留首次出现的顺序，
// 让 Agent 一次拿到可用于 list --tab、search --source 的全部 KEY，不必先查菜单再逐个查 Tab。
const allTabsInterval = 250 * time.Millisecond

func allTabs(ctx context.Context, c *api.Client) ([]MenuTab, error) {
	menus, err := c.Menus(ctx)
	if err != nil {
		return nil, api.MapError(err)
	}
	out := []MenuTab{}
	index := map[string]int{}
	for i, m := range menus {
		// 服务端按 CLI 令牌限流（每秒 5 次），菜单逐个请求时留出间隔，避免连续请求被拒。
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(allTabsInterval):
			}
		}
		tabs, err := c.MenuTabs(ctx, m.ID)
		if err != nil {
			return nil, api.MapError(err)
		}
		for _, t := range tabs {
			if i, ok := index[t.Key]; ok {
				out[i].Menus = append(out[i].Menus, m.Key)
				if len(out[i].Children) == 0 {
					out[i].Children = t.Children
				}
				continue
			}
			index[t.Key] = len(out)
			out = append(out, MenuTab{Tab: t, Menus: []string{m.Key}})
		}
	}
	return out, nil
}

func subTabText(t api.Tab) string {
	subs := make([]string, 0, len(t.Children))
	for _, s := range t.Children {
		subs = append(subs, s.Key+"("+s.Name+")")
	}
	return strings.Join(subs, " ")
}

func newTabsCmd(a *App) *cobra.Command {
	var menu string
	var all bool
	cmd := &cobra.Command{
		Use:   "tabs --menu <id> | --all",
		Short: "列出菜单下的 Tab 与二级 Tab",
		Example: `  rebang tabs --menu tech
  rebang tabs --all -o json   # 全部菜单的 Tab，适合一次查出所有 Tab KEY`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c := a.Client()
			if all {
				if menu != "" {
					return errs.Usage("--menu 与 --all 不能同时使用")
				}
				tabs, err := allTabs(cmd.Context(), c)
				if err != nil {
					return err
				}
				rows := [][]string{}
				for _, t := range tabs {
					rows = append(rows, []string{t.Key, t.Name, strings.Join(t.Menus, " "), subTabText(t.Tab)})
				}
				return a.Writer().Write(output.Result{
					Data:    map[string]any{"tabs": tabs},
					Columns: []output.Column{{Title: "TAB", Kind: output.KindAccent}, {Title: "名称"}, {Title: "菜单", Kind: output.KindDim}, {Title: "二级 TAB", Shrink: true, Kind: output.KindDim}},
					Rows:    rows,
					Footer:  footer(a, "查看榜单：rebang list --tab <TAB> [--sub-tab <二级 TAB>]"),
				})
			}
			m, err := resolveMenu(cmd.Context(), c, menu)
			if err != nil {
				return err
			}
			tabs, err := c.MenuTabs(cmd.Context(), m.ID)
			if err != nil {
				return api.MapError(err)
			}
			rows := [][]string{}
			for _, t := range tabs {
				rows = append(rows, []string{t.Key, t.Name, subTabText(t)})
			}
			return a.Writer().Write(output.Result{
				Data:    map[string]any{"menu_id": m.ID, "tabs": tabs},
				Columns: []output.Column{{Title: "TAB", Kind: output.KindAccent}, {Title: "名称"}, {Title: "二级 TAB", Shrink: true, Kind: output.KindDim}},
				Rows:    rows,
				Footer:  footer(a, "查看榜单：rebang list --tab <TAB> [--sub-tab <二级 TAB>]"),
			})
		},
	}
	cmd.Flags().StringVar(&menu, "menu", "", "菜单 ID、KEY 或名称")
	cmd.Flags().BoolVar(&all, "all", false, "列出全部菜单的 Tab（按 KEY 去重，menus 为所属菜单）")
	return cmd
}

// TabNode 是 Tab 下可直接查看的榜单。
type TabNode struct {
	Tab    string `json:"tab"`
	SubTab string `json:"sub_tab"`
	Name   string `json:"name"`
}

func newNodesCmd(a *App) *cobra.Command {
	var menu, tab string
	cmd := &cobra.Command{
		Use:   "nodes --menu <id> | --tab <key>",
		Short: "列出可直接查看的榜单节点",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if (menu == "") == (tab == "") {
				return errs.Usage("--menu 与 --tab 必须且只能指定一个")
			}
			c := a.Client()
			if tab != "" {
				subs, err := c.TabChildren(cmd.Context(), tab)
				if err != nil {
					return api.MapError(err)
				}
				nodes := make([]TabNode, 0, len(subs))
				rows := [][]string{}
				for _, s := range subs {
					nodes = append(nodes, TabNode{Tab: tab, SubTab: s.Key, Name: s.Name})
					rows = append(rows, []string{tab, s.Key, s.Name})
				}
				return a.Writer().Write(output.Result{
					Data:    map[string]any{"tab": tab, "nodes": nodes},
					Columns: []output.Column{{Title: "TAB", Kind: output.KindDim}, {Title: "SUB-TAB", Kind: output.KindAccent}, {Title: "名称"}},
					Rows:    rows,
					Footer:  footer(a, "查看榜单：rebang list --tab <TAB> --sub-tab <SUB-TAB>"),
				})
			}
			m, err := resolveMenu(cmd.Context(), c, menu)
			if err != nil {
				return err
			}
			nodes, err := c.MenuNodes(cmd.Context(), m.ID)
			if err != nil {
				return api.MapError(err)
			}
			return a.Writer().Write(nodesResult(a, map[string]any{"menu_id": m.ID, "nodes": nodes}, nodes))
		},
	}
	cmd.Flags().StringVar(&menu, "menu", "", "菜单 ID、KEY 或名称")
	cmd.Flags().StringVar(&tab, "tab", "", "一级 Tab 的 KEY")
	return cmd
}

func nodesResult(a *App, data any, nodes []api.Node) output.Result {
	rows := [][]string{}
	for _, n := range nodes {
		rows = append(rows, []string{n.NodeID, n.Name, n.Subtitle})
	}
	return output.Result{
		Data:    data,
		Columns: []output.Column{{Title: "NODE", Kind: output.KindAccent}, {Title: "名称"}, {Title: "说明", Shrink: true, Kind: output.KindDim}},
		Rows:    rows,
		Footer:  footer(a, "查看榜单：rebang list --node <NODE>"),
	}
}

// ListItem 是 list 命令输出的条目。
type ListItem struct {
	Rank        int             `json:"rank"`
	Title       string          `json:"title"`
	URL         string          `json:"url"`
	MobileURL   string          `json:"mobile_url,omitempty"`
	Desc        string          `json:"desc,omitempty"`
	Heat        string          `json:"heat,omitempty"`
	Label       string          `json:"label,omitempty"`
	PublishedAt string          `json:"published_at,omitempty"`
	ItemKey     string          `json:"item_key,omitempty"`
	Extra       json.RawMessage `json:"extra_info,omitempty"`
}

// ListResult 是 list 命令的 JSON 输出。
type ListResult struct {
	NodeID     string   `json:"node_id,omitempty"`
	Tab        string   `json:"tab,omitempty"`
	SubTab     string   `json:"sub_tab,omitempty"`
	Exclude    []string `json:"exclude_sources,omitempty"`
	SnapshotID string   `json:"snapshot_id,omitempty"`
	IsRanking  bool     `json:"is_ranking"`
	// Date、Hour 只在查看历史榜单时输出：北京时间该整点展示的内容（D-35）。
	Date string `json:"date,omitempty"`
	Hour *int   `json:"hour,omitempty"`
	// RefreshedAt 是这份内容首次出现的时间，CheckedAt 是最后一次确认的时间。
	RefreshedAt   string             `json:"refreshed_at,omitempty"`
	CheckedAt     string             `json:"checked_at,omitempty"`
	NextRefreshAt string             `json:"next_refresh_at,omitempty"`
	HasHistory    bool               `json:"has_history"`
	ContentAccess *api.ContentAccess `json:"content_access,omitempty"`
	MemberTip     *MemberTip         `json:"member_tip,omitempty"`
	Items         []ListItem         `json:"items"`
}

type listTarget struct {
	node, tab, subTab string
	exclude           []string
	date, hour        string
	// history 由 validate 根据 date、hour 得出，nil 表示实时榜单。
	history *HistoryHour
}

func (t *listTarget) request(limit int) ListRequest {
	return ListRequest{Node: t.node, Tab: t.tab, SubTab: t.subTab, Exclude: t.exclude, History: t.history, Limit: limit}
}

// isTopGroupTab 判断是否为综合热榜（top 与 top-*），只有它们支持排除来源。
func isTopGroupTab(tab string) bool {
	return tab == "top" || strings.HasPrefix(tab, "top-")
}

func (t *listTarget) validate(now time.Time) error {
	t.exclude = splitKeys(t.exclude)
	if t.node == "" && t.tab == "" {
		return errs.Usage("请用 --node 或 --tab 指定榜单，运行 rebang nodes --menu <id> 查看")
	}
	if t.node != "" && t.tab != "" {
		return errs.Usage("--node 与 --tab 不能同时使用")
	}
	if t.subTab != "" && t.tab == "" {
		return errs.Usage("--sub-tab 需要配合 --tab 使用")
	}
	var err error
	if t.history, err = parseHistoryHour(t.date, t.hour, now); err != nil {
		return err
	}
	if len(t.exclude) > 0 {
		if !isTopGroupTab(t.tab) {
			return errs.Usage("--exclude 只能用于综合热榜（--tab top 或 top-*）")
		}
		if t.history != nil {
			return errs.Usage("历史榜单不支持 --exclude")
		}
		// 服务端对匿名请求的来源筛选返回 401，没有凭证时直接提示登录。
		return requireLogin()
	}
	if t.history != nil {
		return requireLogin()
	}
	return nil
}

func addListTargetFlags(cmd *cobra.Command, t *listTarget) {
	cmd.Flags().StringVar(&t.node, "node", "", "节点 ID（rebang nodes 查看）")
	cmd.Flags().StringVar(&t.tab, "tab", "", "一级 Tab 的 KEY")
	cmd.Flags().StringVar(&t.subTab, "sub-tab", "", "二级 Tab 的 KEY")
	cmd.Flags().StringSliceVar(&t.exclude, "exclude", nil, "综合热榜排除的来源（Tab KEY），可重复或用逗号分隔；需要登录")
	cmd.Flags().StringVar(&t.date, "date", "", "查看历史榜单的日期 YYYY-MM-DD（北京时间）；需要登录")
	cmd.Flags().StringVar(&t.hour, "hour", "", "历史榜单的整点 0~23，省略时今天取最近整点、过去的日期取 23 点")
}

// ListRequest 是拉取榜单的条件：Node 或 Tab（+SubTab）二选一。
type ListRequest struct {
	Node, Tab, SubTab string
	// Exclude 为综合热榜要排除的来源，不能与 History 同时使用。
	Exclude []string
	// History 不为 nil 时查看该整点的历史榜单（需登录）。
	History *HistoryHour
	Limit   int
}

// FetchList 拉取榜单，按 snapshot_id 翻页直到 limit。
// 只给出有二级 Tab 的一级 Tab 时，默认使用第一个二级 Tab。
func FetchList(ctx context.Context, c *api.Client, r ListRequest) (*ListResult, error) {
	limit := r.Limit
	if r.Tab != "" && r.SubTab == "" {
		subs, err := c.TabChildren(ctx, r.Tab)
		if err != nil {
			return nil, api.MapError(err)
		}
		if len(subs) > 0 {
			r.SubTab = subs[0].Key
		}
	}
	res := &ListResult{NodeID: r.Node, Tab: r.Tab, SubTab: r.SubTab, Exclude: r.Exclude, Items: []ListItem{}}
	q := api.ListQuery{NodeID: r.Node, Tab: r.Tab, SubTab: r.SubTab, Exclude: r.Exclude, Page: 1, PageSize: 50}
	if r.History != nil {
		q.Date, q.Hour = r.History.Date, r.History.Hour
		res.Date, res.Hour = r.History.Date, &r.History.Hour
	}
	if limit < 50 {
		q.PageSize = limit
	}
	for {
		page, err := c.LatestList(ctx, q)
		if err != nil {
			if r.History != nil {
				return nil, historyError(ctx, c, r, err)
			}
			return nil, api.MapError(err)
		}
		if q.Page == 1 {
			res.RefreshedAt = formatUnix(page.RefreshTime)
			res.CheckedAt = formatUnix(page.CheckedTime)
			res.HasHistory = page.HasHistory
			res.SnapshotID = page.SnapshotID
			res.IsRanking = page.IsRanking
			res.NextRefreshAt = formatUnix(page.NextRefreshTime)
			res.ContentAccess = page.ContentAccess
		}
		for _, it := range page.List {
			if len(res.Items) >= limit {
				break
			}
			res.Items = append(res.Items, ListItem{
				Rank:        len(res.Items) + 1,
				Title:       it.Title,
				URL:         it.URL,
				MobileURL:   it.MobileURL,
				Desc:        it.Desc,
				Heat:        Heat(it.ExtraInfo),
				Label:       it.Label,
				PublishedAt: formatUnix(it.PublishTime),
				ItemKey:     it.ItemKey,
				Extra:       it.ExtraInfo,
			})
		}
		if !page.HasMore || len(res.Items) >= limit || len(page.List) == 0 || page.SnapshotID == "" {
			break
		}
		q.Page++
		q.Snapshot = page.SnapshotID
	}
	if len(res.Items) == 0 && res.ContentAccess != nil && res.ContentAccess.Mode == "locked" {
		return res, errs.Membership("该榜单仅对会员开放")
	}
	return res, nil
}

// heatKeys 是 extra_info 中常见的热度字段，按优先级排列。
var heatKeys = []string{"hot_value", "heat", "hot", "hot_num", "hot_score", "hot_total", "view", "views"}

// Heat 从 extra_info 中提取热度展示值。
func Heat(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	// 多数榜单把展示文案放在 display_text_items，例如“1290万热度”。
	if items, ok := m["display_text_items"].([]any); ok {
		for _, it := range items {
			if obj, ok := it.(map[string]any); ok {
				if s := scalar(obj["text"]); s != "" {
					return s
				}
			}
		}
	}
	for _, k := range heatKeys {
		if v, ok := m[k]; ok {
			if s := scalar(v); s != "" {
				return s
			}
		}
	}
	for k, v := range m {
		if strings.Contains(k, "hot") || strings.Contains(k, "heat") {
			if s := scalar(v); s != "" {
				return s
			}
		}
	}
	return ""
}

func scalar(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x == 0 {
			return ""
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func newListCmd(a *App) *cobra.Command {
	var t listTarget
	var limit int
	var brief bool
	cmd := &cobra.Command{
		Use:   "list --node <id> | --tab <key> [--sub-tab <key>] [--exclude <key>] [--date <日期> [--hour <整点>]] [--brief]",
		Short: "查看实时或历史榜单",
		Example: `  rebang list --tab weibo
  rebang list --tab github --sub-tab daily -n 10
  rebang list --node <NODE> -o md
  rebang list --tab top --exclude douyin,bilibili
  rebang list --tab weibo --date 2026-12-20 --hour 9`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := t.validate(a.Now()); err != nil {
				return err
			}
			if limit < 1 || limit > 500 {
				return errs.Usage("--limit 取值范围 1~500")
			}
			res, err := FetchList(cmd.Context(), a.Client(), t.request(limit))
			if err != nil {
				return err
			}
			rows := [][]string{}
			for _, it := range res.Items {
				rows = append(rows, []string{strconv.Itoa(it.Rank), it.Title, it.Heat, it.URL})
			}
			ft := ""
			if res.MemberTip = listMemberTip(res.ContentAccess, a.Config.Web()); res.MemberTip != nil {
				ft = res.MemberTip.Message + " " + res.MemberTip.URL
			}
			var data any = res
			if brief {
				data = briefList(res)
			}
			if t.history != nil {
				ft = strings.TrimSpace(ft + "\n" + historyNote(*t.history, res))
			}
			r := output.Result{
				Data:    data,
				Compact: brief,
				Columns: []output.Column{{Title: "#", Kind: output.KindRank}, {Title: "标题", Max: 60, Shrink: true}, {Title: "热度", Max: 12, Kind: output.KindAccent}, {Title: "链接", Max: 60, Kind: output.KindDim}},
				Rows:    rows,
				Markdown: func() string {
					var b strings.Builder
					for _, it := range res.Items {
						fmt.Fprintf(&b, "%d. %s", it.Rank, output.MDLink(it.Title, it.URL))
						if it.Heat != "" {
							fmt.Fprintf(&b, "（%s）", it.Heat)
						}
						b.WriteString("\n")
					}
					if ft != "" {
						b.WriteString("\n> " + strings.ReplaceAll(ft, "\n", "\n> ") + "\n")
					}
					return b.String()
				},
			}
			if a.Format() == output.Table {
				r.Footer = "\n" + strings.TrimSpace(ft+"\n用浏览器打开第 N 条：rebang open N "+t.flagString())
			}
			return a.Writer().Write(r)
		},
	}
	addListTargetFlags(cmd, &t)
	cmd.Flags().IntVarP(&limit, "limit", "n", 30, "最多返回条数（1~500）")
	cmd.Flags().BoolVar(&brief, "brief", false, "精简 JSON：只保留排名、标题、热度与链接，每条一行；适合一次浏览多个榜单")
	return cmd
}

func (t listTarget) flagString() string {
	hist := ""
	if t.history != nil {
		hist = t.history.flagString()
	}
	if t.node != "" {
		return "--node " + t.node + hist
	}
	s := "--tab " + t.tab
	if t.subTab != "" {
		s += " --sub-tab " + t.subTab
	}
	if len(t.exclude) > 0 {
		s += " --exclude " + strings.Join(t.exclude, ",")
	}
	return s + hist
}
