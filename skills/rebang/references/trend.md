# 上榜次数与名次走势：trend

一个话题上过几次榜、现在的名次比前几个小时高还是低。需要登录。

```bash
rebang trend 胖东来 -o json                            # 近 3 天各平台的次数，自动选 3 个平台比较名次
rebang trend 雷军 --tab weibo -o json                  # 只看微博
rebang trend DeepSeek --days 30 --tab weibo -o json    # 最近 30 天上过几次微博热搜（会员）
```

| 参数 | 说明 |
| --- | --- |
| `<关键词>` | 必填，写法同 `search`。标题要含有它才算；用空格分开的多个词要全部含有，所以只写一个最短的词 |
| `--days <N>` | 统计最近 N 天，1~365，默认 3；超过 3 天需要会员 |
| `--tab <KEY>` | 只看这些平台，最多 4 个，可用逗号分隔。省略时统计全部平台 |
| `-n, --limit <N>` | 最多列出的条目数，1~200，默认 12；不影响次数 |

JSON：

- `platforms[]`：各平台的次数 `count`（同一标题只算一次）与首次、最后在榜时间，按次数从多到少；次数很少的平台只在 `other_platforms` 里给出名称。`count` 是合计。
- `complete`：为 `false` 时结果太多没有读完，次数要写成“至少 N 次”，这时的数字只是读取上限，**不能拿来比较两个话题谁更热**；用 `--tab weibo,baidu,toutiao` 限定平台再数，通常就能数全。
- `trends[]`：每个平台的名次走势。`times` 是查看的时间，从早到晚，最后一个是现在；`items[].ranks` 与它一一对应，`null` 表示当时不在前 `checked_top` 名，不等于不在榜。`failed_times` 是没有取到的时间，不能当作不在榜。`heat` 是最后一次看到时的热度。
- `items[].direction`：`up` 上升、`down` 下降、`flat` 持平、`new` 刚进入榜单、`off` 现在已不在前 `checked_top` 名；没有这一项就是看不出来。它只比较最近的名次，说整体变化时看完整的 `ranks`，例如 45 → 2 → 5 是冲高后回落。
- `trends` 为空表示最近几个小时不在主要榜单上。
- `items[]`：上榜的条目与链接，按首次上榜时间从早到晚；没有列全时不要说“最早一条是……”，看 `platforms[].first_seen_at`。`first_seen_at` 可能早于 `start_date`。

标题里没有写这个词、但讲同一件事的条目不会计入，一件事有几种叫法时分别查。
