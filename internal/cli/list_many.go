package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rebang-today/rebang-cli/internal/errs"
	"github.com/rebang-today/rebang-cli/internal/output"
)

// maxListTabs 是 list 一次可查看的平台数。
const maxListTabs = 8

// ListsResult 是一次查看多个平台时的 JSON 输出，Lists 与 --tab 给出的顺序一致。
type ListsResult struct {
	Lists     []any      `json:"lists"`
	MemberTip *MemberTip `json:"member_tip,omitempty"`
}

// ListFailure 表示其中一个平台没有取到，不影响其余平台。
type ListFailure struct {
	Tab   string      `json:"tab"`
	Error *errs.Error `json:"error"`
}

// listMany 逐个查看多个平台。Agent 每多执行一条命令都要多等几秒，合并成一条命令可以明显缩短回答时间。
// 个别平台失败时照常返回其余平台；全部失败时返回第一个错误。
func listMany(ctx context.Context, a *App, t listTarget, limit int, brief bool) error {
	c := a.Client()
	out := &ListsResult{Lists: make([]any, 0, len(t.tabs))}
	rows := [][]string{}
	var md strings.Builder
	var first error
	ok := 0
	for i, tab := range t.tabs {
		// 每个平台最多两次请求，与 allTabs 一样留出间隔，避免触发限流。
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(allTabsInterval):
			}
		}
		r := t.request(limit)
		r.Tab = tab
		res, err := FetchList(ctx, c, r)
		if errors.Is(err, context.Canceled) {
			return err
		}
		if err != nil {
			e := errs.From(err)
			if first == nil {
				first = e
			}
			out.Lists = append(out.Lists, ListFailure{Tab: tab, Error: e})
			rows = append(rows, []string{tab, "", "未取到：" + e.Message, "", ""})
			fmt.Fprintf(&md, "## %s\n\n未取到：%s\n\n", tab, e.Message)
			continue
		}
		ok++
		if tip := listMemberTip(res.ContentAccess, a.Config.Web()); tip != nil {
			res.MemberTip = tip
			if out.MemberTip == nil {
				out.MemberTip = tip
			}
		}
		if brief {
			out.Lists = append(out.Lists, briefList(res))
		} else {
			out.Lists = append(out.Lists, res)
		}
		for _, it := range res.Items {
			rows = append(rows, []string{tab, strconv.Itoa(it.Rank), it.Title, it.Heat, it.URL})
		}
		fmt.Fprintf(&md, "## %s\n\n", tab)
		writeListMarkdown(&md, res)
		md.WriteString("\n")
	}
	if ok == 0 {
		return first
	}
	return a.Writer().Write(output.Result{
		Data:          out,
		Compact:       brief,
		CompactNested: true,
		Columns:       []output.Column{{Title: "平台", Kind: output.KindDim}, {Title: "#", Kind: output.KindRank}, {Title: "标题", Max: 60, Shrink: true}, {Title: "热度", Max: 12, Kind: output.KindAccent}, {Title: "链接", Max: 60, Kind: output.KindDim}},
		Rows:          rows,
		Markdown:      func() string { return strings.TrimRight(md.String(), "\n") + "\n" },
	})
}

func writeListMarkdown(b *strings.Builder, res *ListResult) {
	for _, it := range res.Items {
		fmt.Fprintf(b, "%d. %s", it.Rank, output.MDLink(it.Title, it.URL))
		if it.Heat != "" {
			fmt.Fprintf(b, "（%s）", it.Heat)
		}
		b.WriteString("\n")
	}
}
