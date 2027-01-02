# 浏览热榜：menus、tabs、nodes、list、open

热榜按 **菜单 → Tab → 二级 Tab / 节点** 组织：

- 菜单（menu）：综合、科技、娱乐、财经等大类，用 ID、`menu_key` 或名称指定。
- Tab：一个平台或一个聚合榜，如 `weibo`（微博）、`zhihu`（知乎）、`github`。Tab KEY 同时用于 `list --tab` 与 `search --source`。
- 二级 Tab（sub-tab）：Tab 下的分榜，如 `github` 下的 `python`。聚合榜 `top` 与 `top-*` 有 `today`（默认）、`weekly`、`monthly`。
- 节点（node）：一个可以直接查看的榜单，用 `node_id` 指定。

SKILL.md 的表里没有的平台，用 `rebang tabs --find <平台名>` 查 KEY，不要猜。

## rebang menus

列出菜单。无参数。

JSON：`menus[]`，每项 `id`、`menu_key`、`menu_name`、`menu_path`。

## rebang tabs

```bash
rebang tabs --find 小红书 -o json # 按平台名称查 KEY
rebang tabs --all -o json        # 全部菜单的 Tab，按 KEY 去重（150 多个，输出很长）
rebang tabs --menu tech -o json  # 某个菜单下的 Tab
```

| 参数 | 说明 |
| --- | --- |
| `--find <平台名>` | 在全部菜单中按名称或 KEY 查找，常见别名（如“B站”）也能找到。找不到时退出码 1 |
| `--all` | 列出全部菜单的 Tab。会对每个菜单各请求一次，结果可在本次对话中复用 |
| `--menu <ID、KEY 或名称>` | 只看某个菜单 |

三个参数只能用一个。

JSON：`tabs[]`，每项 `key`、`name`、`child[]`（二级 Tab：`key`、`name`）。`--all` 与 `--find` 时每项还有 `menus`（所属菜单 KEY）；`--menu` 时顶层还有 `menu_id`。

## rebang nodes

```bash
rebang nodes --find GitHub   # 按平台名称查节点：GitHub 本周、本月等
rebang nodes --menu tech     # 菜单下可直接查看的榜单节点
rebang nodes --tab github    # Tab 下的二级 Tab，等价于可查看的榜单
```

| 参数 | 说明 |
| --- | --- |
| `--find <平台名>` | 在全部菜单中按名称查找节点，`subtitle` 说明是哪个分榜或时间范围 |
| `--menu <ID、KEY 或名称>` | 菜单下的节点 |
| `--tab <KEY>` | 一级 Tab 下的二级 Tab |

三个参数必须且只能指定一个。

JSON：`--menu` 与 `--find` 时为 `nodes[]`（`node_id`、`name`、`subtitle`、`desc`、`source_website`）；`--tab` 时为 `nodes[]`（`tab`、`sub_tab`、`name`）。

## rebang list

查看一个榜单的实时内容，或过去某个整点的内容。

```bash
rebang list --tab weibo -n 20 -o json
rebang list --tab weibo,zhihu,baidu -n 15 --brief -o json   # 一次看多个平台
rebang list --tab github --sub-tab python -n 10 -o json
rebang list --node <NODE_ID> -o json
rebang list --tab top --exclude douyin,bilibili -o json   # 综合热榜排除来源（需登录）
rebang list --tab weibo --date <YYYY-MM-DD> --hour 9 -o json   # 历史榜单（需登录，非会员近 3 天）
```

| 参数 | 说明 |
| --- | --- |
| `--tab <KEY>[,<KEY>…]` | 一级 Tab。用逗号分隔可一次看多个平台，最多 8 个，不能与 `--exclude` 同用 |
| `--sub-tab <KEY>` | 二级 Tab，配合 `--tab`；不指定时使用默认分榜。一次看多个平台时对每个平台都生效，适合 `--tab top-tech,top-fin --sub-tab weekly`；没有这个分榜的平台，那一项为 `error` |
| `--node <NODE_ID>` | 节点，与 `--tab` 二选一 |
| `--exclude <KEY>` | 只用于综合热榜（`--tab top` 或 `top-*`）：排除这些来源后重新排名，可重复或用逗号分隔；需要登录，未登录退出码 3 |
| `--date <YYYY-MM-DD>` | 历史榜单的日期（北京时间），见下文；需要登录，非会员可看近 3 天（含今天），更早的需要会员；不能与 `--exclude` 同用 |
| `--hour <0~23>` | 历史榜单的整点（北京时间）。省略时今天取最近的整点，过去的日期取 23 点；只给 `--hour` 表示今天 |
| `-n, --limit <N>` | 最多返回条数，1~500，默认 30 |
| `--brief` | 精简 JSON：条目只保留 `rank`、`title`、`heat`、`label`、`url`，每条一行，链接中的汉字不编码。多数情况都该用；实时榜单不含 `checked_at` 与 `next_refresh_at`。需要 `desc`、`mobile_url` 或 `item_key` 时不要加 |

JSON：

- 看多个平台时为 `lists[]`，顺序与参数一致，每项是一个榜单（字段同下）；取不到的平台为 `{"tab","error"}`，不影响其余平台。
- `period`：榜单本身有时间范围时才有，如 GitHub 为“今日”、京东为“近 2 小时”。
- `items[]`：`rank`、`title`、`url`、`mobile_url`（移动版链接，可能为空；读原文时优先用，见 [reading.md](reading.md)）、`desc`（简介）、`heat`（热度文本，可能为空）、`label`（如“热”“新”）、`published_at`、`item_key`（用于 `summary`）、`extra_info`（平台原始字段，不稳定，尽量不用）。
- `is_ranking`：是否是有名次的排行榜；为 false 时 `rank` 只是顺序。
- `node_id`、`tab`、`sub_tab`、`exclude_sources`（用了 `--exclude` 时）、`snapshot_id`、`next_refresh_at`（下次刷新时间）。
- `refreshed_at`（这份内容首次出现的时间）、`checked_at`（最后一次确认仍是这份内容的时间）、`has_history`（该榜单是否支持历史）。
- `date`、`hour`：只在查历史榜单时有，表示返回的是哪个整点。
- `content_access`：`mode` 为 `preview` 时非会员只能看到前 `preview_limit` 条，需要如实说明结果不完整，此时还有 `member_tip`（`message`、`url`），按 SKILL.md 的“回答的结尾”使用；榜单完全仅对会员开放时退出码为 4。

### 历史榜单

`--date` 加 `--hour` 返回北京时间该整点展示的榜单，条目字段与实时榜单相同。适合回答“上周六早上微博在聊什么”、比较同一个榜单在不同时间的变化。`--tab` 同样可以一次看多个平台。

- 问“某件事什么时候上过榜”用 `rebang search`，它按关键词跨平台查；历史榜单一次只看一个整点。
- 购物、公众号等少数榜单不支持历史。先看实时榜单的 `has_history`。
- 退出码 1（`not_found`）或 2 时，错误信息会说明最早能查到什么时候，或该榜单不支持历史，照着改，不要逐天试探。退出码 4 表示更早的日期需要会员，说明中有能看到哪天起。
- `checked_at` 明显早于所查整点（超过 2 小时）时，来源当时已停止更新，回答中要说明内容实际停留在哪个时间。
- 每个整点一次请求。一天的变化取 2~4 个整点就够，用 `;` 连起来依次执行，不要并发，也不要拉取全部 24 小时。

## rebang open

用浏览器打开链接，或打开榜单中的第 N 条。你通常只需要链接，用 `--print`：

```bash
rebang open 3 --tab weibo --print -o json   # 只输出第 3 条的链接，不打开浏览器
rebang open https://example.com/a           # 在用户的浏览器中打开
```

| 参数 | 说明 |
| --- | --- |
| `--node`、`--tab`、`--sub-tab`、`--exclude`、`--date`、`--hour` | 参数是序号时指定榜单，与 `list` 相同；序号来自历史榜单时带上同样的 `--date`、`--hour` |
| `--print` | 只输出链接，不打开浏览器 |
| `--mobile` | 优先使用移动版链接 |

JSON：`url`、`title`、`opened`。只在用户明确要求打开时才去掉 `--print`。
