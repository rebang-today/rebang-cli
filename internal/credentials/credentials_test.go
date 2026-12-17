package credentials

import (
	"os"
	"runtime"
	"testing"
)

func TestTokenPriorityAndPersistence(t *testing.T) {
	t.Setenv("REBANG_CONFIG_DIR", t.TempDir())
	t.Setenv(EnvToken, "")
	if tok, src := Token(); tok != "" || src != SourceNone {
		t.Fatalf("expected none, got %q %s", tok, src)
	}
	if err := SetToken("rb_cli_filetoken"); err != nil {
		t.Fatal(err)
	}
	if tok, src := Token(); tok != "rb_cli_filetoken" || src != SourceFile {
		t.Fatalf("got %q %s", tok, src)
	}
	t.Setenv(EnvToken, "rb_cli_env")
	if tok, src := Token(); tok != "rb_cli_env" || src != SourceEnv {
		t.Fatalf("env must win, got %q %s", tok, src)
	}
	p, _ := Path()
	if runtime.GOOS != "windows" {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("perm %v", st.Mode().Perm())
		}
	}
}

func TestClearKeepsDeviceID(t *testing.T) {
	t.Setenv("REBANG_CONFIG_DIR", t.TempDir())
	t.Setenv(EnvToken, "")
	id1, err := DeviceID()
	if err != nil || len(id1) != 32 {
		t.Fatalf("device id %q %v", id1, err)
	}
	if err := SetToken("rb_cli_x"); err != nil {
		t.Fatal(err)
	}
	if err := ClearToken(); err != nil {
		t.Fatal(err)
	}
	f, _ := Load()
	if f.Token != "" || f.DeviceID != id1 || f.Version != FormatVersion {
		t.Fatalf("got %+v", f)
	}
}

func TestRejectsNewerVersion(t *testing.T) {
	t.Setenv("REBANG_CONFIG_DIR", t.TempDir())
	p, _ := Path()
	os.MkdirAll(os.Getenv("REBANG_CONFIG_DIR"), 0o700)
	os.WriteFile(p, []byte(`{"version":99,"token":"x"}`), 0o600)
	if _, err := Load(); err == nil {
		t.Fatal("expected error")
	}
}

func TestTokenTrimsWhitespace(t *testing.T) {
	t.Setenv("REBANG_CONFIG_DIR", t.TempDir())
	if err := SetToken("  rb_cli_file_tok\n"); err != nil {
		t.Fatal(err)
	}
	// 纯空白环境变量视同未设置，回退到文件凭证。
	t.Setenv(EnvToken, "  \t\n ")
	if tok, src := Token(); tok != "rb_cli_file_tok" || src != SourceFile {
		t.Fatalf("got %q %s", tok, src)
	}
	// 带首尾空白的环境变量自动去除空白。
	t.Setenv(EnvToken, "  rb_cli_env_tok\r\n")
	if tok, src := Token(); tok != "rb_cli_env_tok" || src != SourceEnv {
		t.Fatalf("got %q %s", tok, src)
	}
}

func TestCorruptedOrNewerFilePreservesDeviceID(t *testing.T) {
	for name, raw := range map[string]string{
		"newer_version": `{"version":99,"device_id":"dev_keep_99","token":"x"}`,
		"corrupted":     `{"version":1,"device_id":"dev_keep_bad",`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("REBANG_CONFIG_DIR", t.TempDir())
			t.Setenv(EnvToken, "")
			p, _ := Path()
			if err := os.MkdirAll(os.Getenv("REBANG_CONFIG_DIR"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := SetToken("rb_cli_new"); err == nil {
				t.Fatal("SetToken should fail on non-ErrNotExist Load error")
			}
			if got, _ := os.ReadFile(p); string(got) != raw {
				t.Fatalf("SetToken overwrote auth.json: %q", got)
			}
			if err := ClearToken(); err == nil {
				t.Fatal("ClearToken should fail on non-ErrNotExist Load error")
			}
			if got, err := os.ReadFile(p); err != nil || string(got) != raw {
				t.Fatalf("ClearToken removed or altered auth.json: err=%v got=%q", err, got)
			}
		})
	}
}

func TestMask(t *testing.T) {
	if got := Mask("rb_cli_abcdefghijklmnop"); got != "rb_cli_…mnop" {
		t.Fatal(got)
	}
	if Mask("short") != "****" {
		t.Fatal("short")
	}
}
