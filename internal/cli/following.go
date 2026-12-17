package cli

import (
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rebang-today/rebang-cli/internal/api"
	"github.com/rebang-today/rebang-cli/internal/output"
)

// FollowingResult 是 following 命令的 JSON 输出。
type FollowingResult struct {
	Nodes []api.Node `json:"nodes"`
	Tabs  []api.Tab  `json:"tabs"`
}

func newFollowingCmd(a *App) *cobra.Command {
	return &cobra.Command{
		Use:   "following",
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
				rows = append(rows, []string{"节点", n.NodeID, n.Name, followingNodeCmd(n)})
			}
			for _, t := range tabs {
				rows = append(rows, []string{"Tab", t.Key, t.Name, followingTabCmd(t)})
			}
			return a.Writer().Write(output.Result{
				Data:    FollowingResult{Nodes: nodes, Tabs: tabs},
				Columns: []output.Column{{Title: "类型", Kind: output.KindDim}, {Title: "ID", Kind: output.KindAccent}, {Title: "名称"}, {Title: "查看", Kind: output.KindDim}},
				Rows:    rows,
			})
		},
	}
}

// followingNodeCmd 返回查看关注节点的命令；内容监控虚拟节点不能传给 list，分流到 monitor hits。
func followingNodeCmd(n api.Node) string {
	if isMonitoringTarget(n.Type, n.NodeID) {
		return monitoringHitsCmd(n.PlanID, n.NodeID)
	}
	return "rebang list --node " + n.NodeID
}

// followingTabCmd 返回查看关注 Tab 的命令；内容监控虚拟 Tab 分流到 monitor hits。
func followingTabCmd(t api.Tab) string {
	if isMonitoringTarget(t.Type, t.Key) {
		return monitoringHitsCmd(t.PlanID, t.Key)
	}
	return "rebang list --tab " + t.Key
}

func isMonitoringTarget(typ, key string) bool {
	return typ == "monitoring" || key == "monitoring" || strings.HasPrefix(key, "monitoring:")
}

func monitoringHitsCmd(planID int64, key string) string {
	if planID <= 0 && strings.HasPrefix(key, "monitoring:plan:") {
		if id, err := strconv.ParseInt(strings.TrimPrefix(key, "monitoring:plan:"), 10, 64); err == nil && id > 0 {
			planID = id
		}
	}
	if planID > 0 {
		return "rebang monitor hits --plan " + itoa(planID)
	}
	return "rebang monitor hits"
}
