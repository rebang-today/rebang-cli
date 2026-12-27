# rebang Agent Skills

这里是随 rebang 发布的 Agent Skill 的唯一来源。分两层：

| 目录 | 层 | 说明 |
| --- | --- | --- |
| `rebang/` | 命令行手册 | 每个命令能做什么、参数、JSON 字段、退出码、按需登录，以及怎样读原文。`SKILL.md` 是入口，细节按主题放在 `references/`，Agent 按需读取 |
| `rebang-briefing/` | 应用 | 热点速览与早报：一次取几个榜单，合并同一件事，用网页搜索补上事实。不需要登录 |
| `rebang-ideas/` | 应用 | 热点选题：从热榜里挑出适合写、适合拍的题目，给出切入角度与时效。不需要登录 |
| `rebang-research/` | 应用 | 话题研究：怎么回事、怎么看、热度走势、负面监测；需要时读原文并生成报告文件 |

**装了 skill 不能比不装更差**（D-77）。用户不装 skill 时，Agent 用自带的网页搜索几十秒就能答；skill 要在差不多的时间里，多给出真实的名次、热度、上榜时间与链接。写 skill 时遵守：

- 热榜提供线索与名次，事实用 Agent 自带的网页搜索补充，默认不逐条打开原文（D-72）。
- 日常问题 3~5 步答完，能合并的命令合并成一次执行；不要求先查版本、账号或 KEY。
- 应用 skill 要能单独使用：常用命令、KEY、沙箱与限流的处理直接写在正文里，不要求先读手册。少见的参数与字段才引用手册。
- 回答先给结论，长度不超过用户的需要；用户要直接拿去用的内容里不混入说明。

## 安装

```bash
rebang skill install                                  # 随程序安装，rebang update 后自动同步
npx skills add rebang-today/rebang-cli -g             # 或者用 skills 工具安装到任意 Agent
```

Claude Code 也可以通过插件市场安装：`/plugin marketplace add rebang-today/rebang-cli`，再 `/plugin install rebang@rebang-today`。

## 新增应用 skill

1. 新建 `rebang-<名称>/SKILL.md`，frontmatter 的 `name` 与目录名一致；`description` 写用户会怎么说，而不是用到哪些命令。
2. 写清步骤、限制处理与输出格式。输出的最后要有受限提示与数据来源，写法与 `rebang/SKILL.md` 的“回答的结尾”一致（D-73）。
3. 用真实问题对比装与不装 skill 的回答，耗时与内容都不能更差（D-77）。
4. 在 `rebang/SKILL.md` 的“基于本手册的应用”表中登记。
5. 运行 `make check`：测试会检查 frontmatter、占位符，以及手册是否覆盖了全部命令与参数。

以 `rebang-` 开头的目录会自动编译进程序，并作为一组安装。
