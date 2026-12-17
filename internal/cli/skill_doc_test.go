package cli

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/rebang-today/rebang-cli/skills"
)

// parseManualSections 按子命令章节切分手册文本，防止跨命令同名参数互相掩盖漏检。
func parseManualSections(docs map[string]string) map[string]string {
	sections := map[string]string{}
	for _, content := range docs {
		lines := strings.Split(content, "\n")
		inFence := false
		curKey := ""
		var buf strings.Builder
		flush := func() {
			if curKey != "" {
				sections[curKey] += "\n" + buf.String()
			}
			buf.Reset()
		}
		fileCmd := ""
		hasSubSection := false
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "```") {
				inFence = !inFence
			}
			if !inFence {
				if fileCmd == "" && strings.HasPrefix(line, "# ") {
					// 单命令专题文档（如“# 搜索热榜条目：search”）整篇归属该命令。
					if i := strings.LastIndex(line, "："); i >= 0 {
						cand := strings.TrimSpace(line[i+len("："):])
						if cand != "" && !strings.ContainsAny(cand, "、, ") {
							fileCmd = "rebang " + cand
						}
					}
				}
				if strings.HasPrefix(line, "## ") {
					flush()
					head := strings.TrimSpace(strings.TrimPrefix(line, "## "))
					if strings.HasPrefix(head, "rebang ") {
						curKey = head
						hasSubSection = true
					} else {
						curKey = ""
					}
					continue
				}
			}
			if curKey != "" {
				buf.WriteString(line)
				buf.WriteByte('\n')
			}
		}
		flush()
		if !hasSubSection && fileCmd != "" {
			sections[fileCmd] += "\n" + content
		}
	}
	return sections
}

func checkManualCoverage(root *cobra.Command, fullManual string, sections map[string]string) []string {
	var errs []string
	// 交互界面、补全与帮助不是给 Agent 用的。
	skip := map[string]bool{"help": true, "completion": true}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || skip[sub.Name()] {
				continue
			}
			path := sub.CommandPath()
			if len(sub.Commands()) == 0 {
				if !strings.Contains(fullManual, path) {
					errs = append(errs, fmt.Sprintf("手册中没有命令 %q", path))
				}
				sec, ok := sections[path]
				if !ok && sub.Parent() != nil && sub.Parent() != root {
					parentPath := sub.Parent().CommandPath()
					if psec, pok := sections[parentPath]; pok && strings.Contains(psec, sub.Name()) {
						sec, ok = psec, true
					}
				}
				if !ok {
					errs = append(errs, fmt.Sprintf("手册中没有命令 %q 的专属章节", path))
				} else {
					sub.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) {
						if f.Hidden || f.Name == "help" {
							return
						}
						if !strings.Contains(sec, "--"+f.Name) {
							errs = append(errs, fmt.Sprintf("手册中 %s 章节缺少参数 --%s", path, f.Name))
						}
					})
				}
			}
			walk(sub)
		}
	}
	walk(root)
	return errs
}

// 手册 skill 是 Agent 了解命令的唯一途径：新增命令或参数时必须同步写进 skills/rebang，
// 否则 Agent 不知道它的存在。这里逐个核对命令路径及该命令所属章节内的参数名。
func TestSkillManualCoversCommands(t *testing.T) {
	var doc strings.Builder
	docs := map[string]string{}
	err := fs.WalkDir(skills.FS, "rebang", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, rerr := skills.FS.ReadFile(p)
			if rerr != nil {
				return rerr
			}
			s := string(b)
			docs[p] = s
			doc.WriteString(s)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sections := parseManualSections(docs)
	for _, msg := range checkManualCoverage(NewRootCmd(&App{}), doc.String(), sections) {
		t.Error(msg)
	}
}

func TestSkillManualSectionIsolation(t *testing.T) {
	root := &cobra.Command{Use: "rebang"}
	listCmd := &cobra.Command{Use: "list"}
	listCmd.Flags().StringSlice("exclude", nil, "")
	openCmd := &cobra.Command{Use: "open"}
	openCmd.Flags().StringSlice("exclude", nil, "")
	openCmd.Flags().Bool("print", false, "")
	root.AddCommand(listCmd, openCmd)

	md := "# 浏览\n\n## rebang list\nrebang list --exclude x\n\n## rebang open\nrebang open --print\n"
	sections := parseManualSections(map[string]string{"browse.md": md})
	errs := checkManualCoverage(root, md, sections)
	if len(errs) != 1 || !strings.Contains(errs[0], "rebang open 章节缺少参数 --exclude") {
		t.Fatalf("应检出跨命令同名参数在当前章节缺失：%v", errs)
	}
}
