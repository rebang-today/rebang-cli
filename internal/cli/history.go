package cli

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/rebang-today/rebang-cli/internal/api"
	"github.com/rebang-today/rebang-cli/internal/errs"
)

// HistoryHour 是历史榜单的时间点：北京时间某天某个小时的整点（D-35）。
type HistoryHour struct {
	Date string
	Hour int
}

func (h HistoryHour) String() string { return fmt.Sprintf("%s %02d:00", h.Date, h.Hour) }

func (h HistoryHour) flagString() string { return fmt.Sprintf(" --date %s --hour %d", h.Date, h.Hour) }

func (h HistoryHour) time() time.Time {
	t, _ := time.ParseInLocation("2006-01-02", h.Date, cst)
	return t.Add(time.Duration(h.Hour) * time.Hour)
}

// parseHistoryHour 解析 --date 与 --hour，都没有给出时返回 nil（实时榜单）。
// 只给日期时，今天取最近的整点，过去的日期取 23 点；只给小时表示今天。
func parseHistoryHour(date, hour string, now time.Time) (*HistoryHour, error) {
	if date == "" && hour == "" {
		return nil, nil
	}
	now = now.In(cst)
	today := now.Format("2006-01-02")
	h := &HistoryHour{Date: date, Hour: 23}
	if date == "" {
		h.Date = today
	}
	if _, err := time.ParseInLocation("2006-01-02", h.Date, cst); err != nil {
		return nil, errs.Usage("--date 格式应为 YYYY-MM-DD（北京时间），例如 %s", today)
	}
	if h.Date == today {
		h.Hour = now.Hour()
	}
	if hour != "" {
		n, err := strconv.Atoi(hour)
		if err != nil || n < 0 || n > 23 {
			return nil, errs.Usage("--hour 取值范围 0~23（北京时间）")
		}
		h.Hour = n
	}
	if h.time().After(now) {
		return nil, errs.Usage("%s 还没到，历史榜单只能查已经过去的整点（现在是北京时间 %s）", h, now.Format("2006-01-02 15:04"))
	}
	return h, nil
}

// historyError 把历史榜单的错误换成能直接照做的说明：查一次可回看范围，指出最早能查到什么时候。
// 范围查不到时（例如网络错误）保留原来的错误。
func historyError(ctx context.Context, c *api.Client, r ListRequest, err error) error {
	mapped := errs.From(api.MapError(err))
	switch mapped.Code {
	case errs.CodeMembershipRequired, errs.CodeInvalidArgument, errs.CodeNotFound:
	default:
		return mapped
	}
	access, aerr := c.HistoryAccess(ctx, r.Node, r.Tab, r.SubTab, defaultFilter(r.Tab, r.SubTab).value)
	if mapped.Code == errs.CodeMembershipRequired {
		if aerr == nil && access.LockedBefore != "" {
			return errs.Membership("非会员只能看 " + access.LockedBefore + " 起的历史榜单，更早的需要会员").WithCause(err)
		}
		return errs.Membership("查看这个日期的历史榜单需要会员").WithCause(err)
	}
	if aerr != nil {
		if errs.From(api.MapError(aerr)).Code == errs.CodeInvalidArgument {
			return errs.New(errs.ExitUsage, errs.CodeInvalidArgument, "该榜单不存在或不支持历史", "list 输出的 has_history 为 true 的榜单才能加 --date、--hour").WithCause(err)
		}
		return mapped
	}
	if access.Earliest == nil {
		return errs.New(errs.ExitGeneral, errs.CodeNotFound, "该榜单还没有历史数据", "").WithCause(err)
	}
	earliest := HistoryHour{Date: access.Earliest.Date, Hour: access.Earliest.Hour}
	if r.History.time().Before(earliest.time()) {
		return errs.New(errs.ExitGeneral, errs.CodeNotFound, fmt.Sprintf("该榜单最早只能查到 %s（北京时间）", earliest), "改用这个时间或更晚的时间").WithCause(err)
	}
	return mapped
}

// historyStaleAfter 内容最后确认的时间比所查整点早这么多时，提示来源当时可能没有更新。
const historyStaleAfter = 2 * time.Hour

// historyNote 是历史榜单的说明，来源当时没有在更新时一并指出。
func historyNote(h HistoryHour, res *ListResult) string {
	s := "历史榜单：" + h.String() + "（北京时间）展示的内容。"
	if t, err := time.Parse(time.RFC3339, res.CheckedAt); err == nil && h.time().Sub(t) > historyStaleAfter {
		s += "来源当时已停止更新，这是 " + formatShort(res.CheckedAt) + " 最后一次确认的内容。"
	}
	return s
}
