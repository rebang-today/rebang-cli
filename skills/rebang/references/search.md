# 搜索热榜条目：search

按关键词搜索上过热榜的条目，回答“这件事有没有上过热榜”“最近各平台在讨论什么”。需要登录（未登录退出码 3，按 [account.md](account.md) 的“按需登录”处理）。

```bash
rebang search "大模型" -o json                              # 默认：非会员近 3 天，会员近一年
rebang search "大模型" --days 1 -o json                     # 只搜当天
rebang search "英伟达" --source weibo,zhihu -o json         # 限定来源
rebang search "英伟达" --exclude douyin,bilibili -o json    # 排除来源
rebang search "英伟达" --days 3 --sort latest -o json       # 按时间排序
rebang search "英伟达" --days 30 -n 50 -o json              # 最近 30 天（会员）
rebang search "英伟达" --days 3 -n 30 --brief -o json       # 精简输出，多数情况用它
```

| 参数 | 说明 |
| --- | --- |
| `<关键词>` | 必填。多个词会用空格拼成一个查询 |
| `--days <N>` | 搜索最近 N 天，1~365；默认非会员近 3 天、会员近一年 |
| `--source <KEY>` | 限定来源 Tab KEY，可重复或用逗号分隔；KEY 见 SKILL.md 的表或 `rebang tabs --find`，不要按平台名猜（如百度贴吧是 `baidu-tieba`）。有一个 KEY 不对或不支持搜索，整条命令就会以退出码 2 失败，按错误信息去掉它 |
| `--exclude <KEY>` | 排除来源 Tab KEY，写法同 `--source`，两者不能同时使用 |
| `--sort <方式>` | `relevance`（默认，按相关度）或 `latest`（按时间） |
| `-n, --limit <N>` | 最多返回条数，1~200，默认 20 |
| `--brief` | 精简 JSON：标题相同的结果合并成一条，去掉 `snippet` 与 `item_key`，每条一行，体积不到一半。多数情况都该用 |

## 会员限制

普通用户只能搜近 3 天（`--days` 为 1~3），可以限定或排除来源、按时间排序。更早的时间需要会员，否则退出码为 4。遇到时：

1. 改为 `--days 3` 在权限内完成，并说明结果只覆盖近 3 天。
2. 按 SKILL.md 的“回答的结尾”轻轻提示一句。
3. 不要编造受限部分的结果。用户想开通时，引导到 `rebang account` 输出的 `manage_url`（需登录）或 https://rebang.today/pricing 。

## 输出

JSON：

- `query`、`time_range`、`sources`、`sort`：本次使用的条件。
- `start_date`、`end_date`、`days`：实际搜索的日期范围（首尾都包含）与天数，回答中写明范围时用它。旧版服务端可能不返回，此时以你指定的 `--days` 为准。范围按“这段时间内仍在榜”计算，所以 `first_seen_at` 可能早于 `start_date`。
- `member_tip`：结果因为不是会员而受限时才有，见 SKILL.md 的“回答的结尾”。
- `total`：命中总数，含无关结果，不要当作热度引用；`has_more`：是否还有更多（增大 `-n` 或缩小条件）。
- `exclude_sources`：用了 `--exclude` 时排除的来源。
- `items[]`：`title`、`url`、`mobile_url`（移动版链接，可能为空；读原文时优先用，见 [reading.md](reading.md)）、`snippet`（命中片段）、`source`（Tab KEY）、`source_name`（平台名）、`item_key`（用于 `summary`）、`first_seen_at`（首次上榜）、`last_seen_at`（最后在榜）。
- 加 `--brief` 时 `items[]` 为：`title`、`first_seen_at`、`last_seen_at`（各来源中最早与最晚的时间）、`sources[]`（`name`、`url`）。合并只看标题是否完全相同，`-n` 与 `total` 仍按合并前计算；需要 `snippet`（判断是否相关，或读不到原文时作依据）、`mobile_url`，或要用 `summary` 时，去掉 `--brief` 再查。

## 写好关键词

- 用最短、最有辨识度的词。中文会拆成词匹配，加上“事件”“公司”“最新”或地名反而混入大量无关结果：搜“病猪”14 条大多相关，搜“病猪事件”有 700 多条，绝大多数无关。
- 命中很多时，先按标题是否含主体名称过滤，再看剩下的。
- 一个主体多试几种叫法：中文名、英文名、简称、相关人物或产品。例如“英伟达”“NVIDIA”“黄仁勋”。
- 结果可能包含同名或顺带提及的无关条目，引用前检查标题与 `snippet` 是否真的在讲这件事。
- 研究一个话题的舆论用 `rebang-research` skill；只想知道今天有什么热点用 `rebang-briefing`，不需要搜索。
- 只想知道上过几次榜、在涨还是在跌，用 `rebang trend`，见 [trend.md](trend.md)。
