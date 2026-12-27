package cli

import (
	"github.com/spf13/cobra"

	"github.com/rebang-today/rebang-cli/internal/api"
	"github.com/rebang-today/rebang-cli/internal/output"
)

// FollowingResult 是 following 命令的 JSON 输出。
type FollowingResult struct {
	Nodes []api.Node `json:"nodes"`
	Tabs  []api.Tab  `json:"tabs"`
}

// BriefFollowingResult 是 following --brief 的 JSON 输出：只保留查看榜单需要的 ID 与名称。
type BriefFollowingResult struct {
	Nodes []BriefNode `json:"nodes"`
	Tabs  []BriefTab  `json:"tabs"`
}

// BriefNode 是精简的节点，Subtitle 说明是哪个分榜。
type BriefNode struct {
	NodeID   string `json:"node_id"`
	Name     string `json:"name"`
	Subtitle string `json:"subtitle,omitempty"`
}

// BriefTab 是精简的 Tab。
type BriefTab struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

func briefFollowing(nodes []api.Node, tabs []api.Tab) BriefFollowingResult {
	out := BriefFollowingResult{Nodes: make([]BriefNode, 0, len(nodes)), Tabs: make([]BriefTab, 0, len(tabs))}
	for _, n := range nodes {
		out.Nodes = append(out.Nodes, BriefNode{NodeID: n.NodeID, Name: n.Name, Subtitle: n.Subtitle})
	}
	for _, t := range tabs {
		out.Tabs = append(out.Tabs, BriefTab{Key: t.Key, Name: t.Name})
	}
	return out
}

func newFollowingCmd(a *App) *cobra.Command {
	var brief bool
	cmd := &cobra.Command{
		Use:   "following [--brief]",
		Short: "我的关注（需登录）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireLogin(); err != nil {
				return err
			}
			c := a.Client()
			nodes, err := c.FollowingNodes(cmd.Context())
			if err != nil {
				return api.MapError(err)
			}
			tabs, err := c.FollowingTabs(cmd.Context())
			if err != nil {
				return api.MapError(err)
			}
			if nodes == nil {
				nodes = []api.Node{}
			}
			if tabs == nil {
				tabs = []api.Tab{}
			}
			rows := [][]string{}
			for _, n := range nodes {
				rows = append(rows, []string{"节点", n.NodeID, n.Name, "rebang list --node " + n.NodeID})
			}
			for _, t := range tabs {
				rows = append(rows, []string{"Tab", t.Key, t.Name, "rebang list --tab " + t.Key})
			}
			var data any = FollowingResult{Nodes: nodes, Tabs: tabs}
			if brief {
				data = briefFollowing(nodes, tabs)
			}
			return a.Writer().Write(output.Result{
				Data:    data,
				Compact: brief,
				Columns: []output.Column{{Title: "类型", Kind: output.KindDim}, {Title: "ID", Kind: output.KindAccent}, {Title: "名称"}, {Title: "查看", Kind: output.KindDim}},
				Rows:    rows,
			})
		},
	}
	cmd.Flags().BoolVar(&brief, "brief", false, "精简 JSON：只保留 ID 与名称，每条一行；关注较多时使用")
	return cmd
}
