// Command rebang 是今日热榜（rebang.today）的官方命令行客户端。
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime"

	"github.com/rebang-today/rebang-cli/internal/cli"
	"github.com/rebang-today/rebang-cli/internal/update"
)

func main() {
	if runtime.GOOS == "windows" {
		// 静默清理上次 Windows 自升级遗留的 .old，绝不向标准输出或标准错误写入任何内容。
		if exe, err := cli.Executable(); err == nil {
			update.CleanupOld(exe)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	app := cli.NewApp()
	app.RunTUI = runTUI
	code := cli.ExecuteContext(ctx, app, os.Args[1:])
	stop()
	os.Exit(code)
}
