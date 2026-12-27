package cli

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rebang-today/rebang-cli/internal/buildinfo"
	"github.com/rebang-today/rebang-cli/internal/output"
	"github.com/rebang-today/rebang-cli/internal/skill"
	"github.com/rebang-today/rebang-cli/internal/update"
)

// EnvNoNotice 设为 1 时 JSON 结果不附加版本提醒。
const EnvNoNotice = "REBANG_NO_NOTICE"

// noticeCheckTimeout 是每天一次的版本检查的最长等待时间，超时静默。
const noticeCheckTimeout = 1500 * time.Millisecond

// Notice 是 JSON 结果中 "_notice" 的内容（D-63）：提醒 Agent 在完成任务后告诉用户。
type Notice struct {
	Update *UpdateNotice `json:"update,omitempty"`
	Skill  *SkillNotice  `json:"skill,omitempty"`
}

// UpdateNotice 表示有新版本。
type UpdateNotice struct {
	Current    string   `json:"current"`
	Latest     string   `json:"latest"`
	Highlights []string `json:"highlights,omitempty"`
	Command    string   `json:"command"`
}

// SkillNotice 表示本机已安装的 Agent Skill 与程序版本不一致。
type SkillNotice struct {
	Installed string   `json:"installed"`
	Expected  string   `json:"expected"`
	Dirs      []string `json:"dirs"`
	Command   string   `json:"command"`
}

type noticeCache struct{ n *Notice }

// Notice 返回本次调用的版本提醒，没有时返回 nil。新版本信息来自每天最多一次的检查缓存
// （state.json，与交互界面共用）；缓存过期时联网检查一次，失败或超时静默。
func (a *App) Notice() *Notice {
	if a.notice != nil {
		return a.notice.n
	}
	a.notice = &noticeCache{}
	if a.noNotice || os.Getenv(EnvNoNotice) == "1" || update.IsDev(buildinfo.Version) {
		return nil
	}
	n := &Notice{Update: a.checkUpdate(context.Background())}
	if home, err := homeDir(); err == nil {
		for _, ag := range skill.KnownAgents(home) {
			st := skill.StatusOf(ag, buildinfo.Version)
			if !st.Installed || st.UpToDate {
				continue
			}
			if n.Skill == nil {
				n.Skill = &SkillNotice{Installed: st.Version, Expected: buildinfo.Version, Command: "rebang skill install"}
			}
			n.Skill.Dirs = append(n.Skill.Dirs, st.Dir)
		}
	}
	if n.Update == nil && n.Skill == nil {
		return nil
	}
	a.notice.n = n
	return n
}

// checkUpdate 返回新版本信息，没有新版本、检查失败或超时时返回 nil。
func (a *App) checkUpdate(ctx context.Context) *UpdateNotice {
	ctx, cancel := context.WithTimeout(ctx, noticeCheckTimeout)
	defer cancel()
	m, err := update.CheckDaily(ctx, a.Config.Manifest(), buildinfo.Version, a.Now())
	if err != nil || m == nil {
		return nil
	}
	return &UpdateNotice{Current: buildinfo.Version, Latest: m.Version, Highlights: m.Highlights, Command: updateCommand()}
}

// updateCommand 返回适合当前安装方式的升级命令。
func updateCommand() string {
	if exe, err := Executable(); err == nil && update.ManagedBy(exe) == "homebrew" {
		return "brew upgrade rebang"
	}
	return "rebang update"
}

// remindUpdate 在终端命令成功结束后向标准错误提示新版本，每天最多一次（D-50）。
// 标准输出或标准错误不是终端、JSON 输出、交互界面以及维护类命令都不提示。
func (a *App) remindUpdate(ctx context.Context, cmd *cobra.Command) {
	// format 为空说明没有真正运行命令（如 --help、--version）。
	if !a.StdoutTTY || !a.StderrTTY || a.format == "" || a.format == output.JSON ||
		!cmd.HasParent() || exempt(cmd) || os.Getenv(EnvNoNotice) == "1" || update.IsDev(buildinfo.Version) {
		return
	}
	u := a.checkUpdate(ctx)
	if u == nil || !update.RemindDaily(a.Now()) {
		return
	}
	t := a.ErrTheme()
	a.Info("\n%s%s%s\n", t.Dim.Render("新版本 "+u.Latest+" 可用（当前 "+u.Current+"），运行 "), t.Accent.Render(u.Command), t.Dim.Render(" 升级"))
	if len(u.Highlights) > 0 {
		a.Info("%s\n", t.Dim.Render("更新内容："+strings.Join(u.Highlights, "；")))
	}
}
