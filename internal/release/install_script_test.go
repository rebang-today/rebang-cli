package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestInstallScriptRunsRebangWithDumbTerm 确保 install.sh 运行新装的 rebang 时都带 TERM=dumb。
// 程序启动时（bubbletea 的 init）会在标准输出是终端时发送 ESC]11;? 与 ESC[6n 查询终端，
// curl | sh 时终端的应答可能残留到用户的 shell 提示符；TERM=dumb 时 termenv 不发送查询。
func TestInstallScriptRunsRebangWithDumbTerm(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "scripts", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	runs := 0
	for i, line := range strings.Split(string(b), "\n") {
		l := strings.TrimSpace(line)
		idx := strings.Index(l, `"$INSTALL_DIR/rebang" `)
		if idx < 0 || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "say ") || strings.HasPrefix(l, "mv ") {
			continue
		}
		runs++
		if !strings.HasSuffix(strings.TrimSpace(l[:idx]), "TERM=dumb") {
			t.Errorf("install.sh 第 %d 行运行 rebang 时缺少 TERM=dumb：%s", i+1, l)
		}
	}
	if runs < 2 {
		t.Fatalf("应至少检查到 version 与 skill install 两处调用，实际 %d 处", runs)
	}
}

func TestInstallShAtomicStagingAndEndToEnd(t *testing.T) {
	scriptPath := filepath.Join("..", "..", "scripts", "install.sh")
	b, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{
		"--connect-timeout 15 --max-time 300",
		`wget -qO- -T 30 -U "rebang-install"`,
		`stage="$INSTALL_DIR/.rebang.tmp.$$"`,
		`mv -f "$stage" "$INSTALL_DIR/rebang"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("install.sh 缺少 %q", want)
		}
	}
	if strings.Contains(src, "--tries") {
		t.Error("install.sh 不应使用 BusyBox wget 不支持的 --tries 参数")
	}
	if runtime.GOOS == "windows" {
		return
	}

	// 端到端运行 install.sh：验证 sha256 校验、同目录临时文件原子覆盖与临时文件清理。
	fakeBin := []byte("#!/bin/sh\nif [ \"$1\" = version ]; then echo 'rebang 0.9.9'; exit 0; fi\nexit 0\n")
	var archiveBuf bytes.Buffer
	gz := gzip.NewWriter(&archiveBuf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "rebang", Mode: 0o755, Size: int64(len(fakeBin)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(fakeBin); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	archive := archiveBuf.Bytes()
	sum := sha256.Sum256(archive)
	sumHex := hex.EncodeToString(sum[:])

	platform := runtime.GOOS + "/" + runtime.GOARCH
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			fmt.Fprintf(w, `{"version":"0.9.9","platforms":{%q:{"url":%q,"sha256":%q}}}`, platform, srv.URL+"/rebang.tar.gz", sumHex)
		case "/rebang.tar.gz":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	installDir := filepath.Join(t.TempDir(), "bin with space")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installDir, "rebang"), []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", scriptPath, "--no-skill")
	// 隔离宿主代理与版本变量，保证端到端测试始终直连本机 httptest 服务。
	env := make([]string, 0, len(os.Environ())+4)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(name) {
		case "REBANG_VERSION", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY":
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env,
		"NO_PROXY=127.0.0.1,localhost",
		"no_proxy=127.0.0.1,localhost",
		"REBANG_CDN="+srv.URL,
		"REBANG_INSTALL_DIR="+installDir,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install.sh 执行失败：%v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(installDir, "rebang"))
	if err != nil || string(got) != string(fakeBin) {
		t.Fatalf("安装产物不符：err=%v got=%q", err, got)
	}
	entries, _ := os.ReadDir(installDir)
	if len(entries) != 1 || entries[0].Name() != "rebang" {
		t.Fatalf("不应残留 .rebang.tmp.* 临时文件：%v", entries)
	}
}

func TestInstallPs1AndReleaseWorkflowSafeguards(t *testing.T) {
	ps1Bytes, err := os.ReadFile(filepath.Join("..", "..", "scripts", "install.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	// Windows PowerShell 5.1 的 irm | iex 会把 UTF-8 BOM 解码为首行命令前缀导致执行失败。
	if bytes.HasPrefix(ps1Bytes, []byte{0xef, 0xbb, 0xbf}) {
		t.Error("install.ps1 不得包含 UTF-8 BOM 前缀")
	}
	ps1 := string(ps1Bytes)
	for _, want := range []string{
		"$env:PROCESSOR_ARCHITEW6432",
		"[string][Environment]::GetEnvironmentVariable('Path', 'User')",
		"Move-Item -Force $old $target",
	} {
		if !strings.Contains(ps1, want) {
			t.Errorf("install.ps1 缺少安全保护逻辑 %q", want)
		}
	}

	wfBytes, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	wf := string(wfBytes)
	if strings.Contains(wf, "|| true") {
		t.Error("release.yml 不应使用 || true 吞掉线上 manifest.json 读取错误")
	}
	for _, want := range []string{
		"%{http_code}",
		"404)",
		"jq -e",
		".platforms[] | .url, .signature_url",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("release.yml 缺少发布校验逻辑 %q", want)
		}
	}
}
