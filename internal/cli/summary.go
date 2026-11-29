package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/rebang-today/rebang-cli/internal/api"
	"github.com/rebang-today/rebang-cli/internal/errs"
	"github.com/rebang-today/rebang-cli/internal/output"
	"github.com/rebang-today/rebang-cli/internal/summary"
	"github.com/rebang-today/rebang-cli/internal/ui"
)

// SummaryResult 是 summary 命令的 JSON 输出：简述与服务端原样返回的 detail，均保留 **…** 强调标记。
type SummaryResult struct {
	SummaryShort string          `json:"summary_short"`
	Detail       json.RawMessage `json:"detail"`
	// Quota 只在非会员受每天条数限制时输出。
	Quota *api.InsightQuota `json:"quota,omitempty"`
}

// summaryMaxWidth 是 table 格式下正文的最大宽度，过宽的终端里长行不便阅读。
const summaryMaxWidth = 100

func newSummaryCmd(a *App) *cobra.Command {
	return &cobra.Command{
		Use:   "summary <item_key>",
		Short: "查看条目的 AI 总结",
		Long: "查看条目的 AI 总结：简述（一到三句，加粗处是核心结论），以及要点、经过、观点、网友怎么看等分区。\n\n" +
			"item_key 来自 rebang list 或 rebang search 的 JSON 输出（-o json）。需要登录，非会员每天可看的条数有限，用完后退出码为 4。不是所有条目都有总结，没有时退出码为 8（不计入次数）。",
		Example: "  rebang list --node <节点ID> -o json   # 取 item_key\n  rebang summary <item_key>\n  rebang summary <item_key> -o json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := strings.TrimSpace(args[0])
			if utf8.RuneCountInString(key) != 32 {
				return errs.New(errs.ExitUsage, errs.CodeInvalidArgument, "item_key 应为 32 位", "从 rebang list -o json 或 rebang search -o json 的 item_key 字段获取")
			}
			if err := requireLogin(); err != nil {
				return err
			}
			in, err := a.Client().Insight(cmd.Context(), key)
			if api.IsNotFound(err) {
				return errs.New(errs.ExitNoSummary, errs.CodeSummaryNotFound, "该条目暂无 AI 总结", "不是所有条目都有总结，可以换一条再试")
			}
			if err != nil {
				return api.MapError(err)
			}
			detail := in.Detail
			if len(detail) == 0 {
				detail = json.RawMessage("null")
			}
			sections := summary.Sections(in.ParseDetail())
			short := ui.CleanText(in.SummaryShort)
			return a.Writer().Write(output.Result{
				Data:     SummaryResult{SummaryShort: in.SummaryShort, Detail: detail, Quota: in.Quota},
				Markdown: func() string { return summaryMarkdown(short, sections) + quotaNote(in.Quota, "\n") },
				Pretty: func(t ui.Theme, width int) string {
					out := summaryPretty(t, width, short, sections)
					if n := quotaNote(in.Quota, ""); n != "" {
						out += "\n" + t.Dim.Render(n)
					}
					return out
				},
			})
		},
	}
}

func summaryPretty(t ui.Theme, width int, short string, sections []summary.Line) string {
	if width <= 0 || width > summaryMaxWidth {
		width = summaryMaxWidth
	}
	st := summary.Style{
		Heading: func(s string) string { return t.Accent.Render(s) },
		Label:   func(s string) string { return t.Strong.Render(s) },
		Bold:    func(s string) string { return t.Strong.Render(s) },
		Quote:   func(s string) string { return t.Dim.Render(s) },
		Dim:     func(s string) string { return t.Dim.Render(s) },
	}
	lines := []summary.Line{{Kind: summary.Heading, Text: "AI 总结"}, {Kind: summary.Para, Text: short}}
	if len(sections) > 0 {
		lines = append(lines, summary.Line{Kind: summary.Blank})
		lines = append(lines, sections...)
	}
	return strings.Join(summary.Render(lines, width, st), "\n") + "\n"
}

func summaryMarkdown(short string, sections []summary.Line) string {
	var b strings.Builder
	b.WriteString("## AI 总结\n\n" + short + "\n")
	for _, l := range sections {
		ind := strings.Repeat(" ", l.Indent)
		label := l.Label
		if label != "" && l.Text != "" && !strings.HasSuffix(label, "：") {
			label += " "
		}
		switch l.Kind {
		case summary.Blank:
		case summary.Heading:
			b.WriteString("\n### " + l.Text + "\n\n")
		case summary.Bullet:
			b.WriteString(ind + "- " + label + l.Text + "\n")
		case summary.Quote:
			b.WriteString(ind + "> “" + l.Text + "”\n")
		default:
			b.WriteString(ind + label + l.Text + "\n")
		}
	}
	return b.String()
}

// quotaNote 提示非会员今天还能免费看几条总结；没有额度信息（会员或未限制）时为空。
func quotaNote(q *api.InsightQuota, prefix string) string {
	if q == nil {
		return ""
	}
	return fmt.Sprintf("%s今天还可免费查看 %d 条 AI 总结（每天 %d 条），开通会员不限条数\n", prefix, q.Remaining, q.Limit)
}
