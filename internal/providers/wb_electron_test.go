package providers

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"providergateway/internal/config"
)

func writeFakeElectronApp(t *testing.T, dir, exeName, electronVersion string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "resources"), 0755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, exeName)
	if err := os.WriteFile(exe, []byte("fake-electron"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "version"), []byte(electronVersion+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resources", "app.asar"), []byte("fake-asar"), 0644); err != nil {
		t.Fatal(err)
	}
	return exe
}

func writeFakeLauncher(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fake-launcher"), 0755); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverElectronVersionedLayout(t *testing.T) {
	root := t.TempDir()
	// 顶层启动器：真实 WorkBuddy 5.13.x 的 WorkBuddy.exe 就是这种形态，必须被跳过。
	writeFakeLauncher(t, filepath.Join(root, "WorkBuddy.exe"))
	// 旧布局可执行文件即使带合法布局，也应让位给版本目录。
	writeFakeElectronApp(t, root, "WorkBuddy-app.exe", "37.10.3-47")
	// 隐藏的 stub 目录必须忽略。
	writeFakeElectronApp(t, filepath.Join(root, "versions", ".5.13.2.stub"), "WorkBuddy.exe", "37.10.3-47")
	old := writeFakeElectronApp(t, filepath.Join(root, "versions", "5.12.3"), "WorkBuddy-app.exe", "37.10.3-47")
	cur := writeFakeElectronApp(t, filepath.Join(root, "versions", "5.13.10"), "WorkBuddy-app.exe", "37.10.3-47")
	writeFakeElectronApp(t, filepath.Join(root, "versions", "5.13.2"), "WorkBuddy-app.exe", "37.10.3-47")
	// 缺少 resources/app.asar 的版本目录不可用。
	brokenDir := filepath.Join(root, "versions", "5.99.0")
	writeFakeLauncher(t, filepath.Join(brokenDir, "WorkBuddy-app.exe"))
	os.WriteFile(filepath.Join(brokenDir, "version"), []byte("37.10.3-47"), 0644)

	got := discoverElectronInRoots([]string{root}, []string{"WorkBuddy-app.exe", "WorkBuddy.exe"})
	if got != cur {
		t.Fatalf("discovered = %q, want highest version dir %q (old=%q)", got, cur, old)
	}
	if strings.Contains(got, "stub") {
		t.Fatalf("hidden stub selected: %s", got)
	}
}

func TestDiscoverElectronLegacyLayoutAndRejectLauncher(t *testing.T) {
	root := t.TempDir()
	// 只有启动器：不得选中。
	writeFakeLauncher(t, filepath.Join(root, "WorkBuddy.exe"))
	if got := discoverElectronInRoots([]string{root}, []string{"WorkBuddy-app.exe", "WorkBuddy.exe"}); got != "" {
		t.Fatalf("launcher must be rejected, got %q", got)
	}
	legacy := writeFakeElectronApp(t, root, "WorkBuddy.exe", "37.10.3-47")
	if got := discoverElectronInRoots([]string{root}, []string{"WorkBuddy-app.exe", "WorkBuddy.exe"}); got != legacy {
		t.Fatalf("legacy layout = %q, want %q", got, legacy)
	}
}

func TestDiscoverElectronWorkBuddyAI(t *testing.T) {
	root := t.TempDir()
	exe := writeFakeElectronApp(t, filepath.Join(root, "versions", "1.4.0"), "WorkBuddy AI-app.exe", "37.10.3-47")
	// 国内版目录里的可执行文件不应被国际版选中。
	writeFakeElectronApp(t, filepath.Join(root, "versions", "9.9.9"), "WorkBuddy-app.exe", "37.10.3-47")
	p, err := newWorkBuddyProvider("workbuddy-ai", config.ProviderConfig{})
	if err != nil {
		t.Fatal(err)
	}
	got := discoverElectronInRoots([]string{root}, p.electronExeNames())
	if got != exe {
		t.Fatalf("workbuddy-ai discovered = %q, want %q", got, exe)
	}
}

func TestWindowsElectronRoots(t *testing.T) {
	getenv := func(key string) string {
		switch key {
		case "LOCALAPPDATA":
			return "/appdata/local"
		case "ProgramFiles":
			return "/program-files"
		case "ProgramFiles(x86)":
			return ""
		case "ProgramData":
			return ""
		}
		return ""
	}
	roots := windowsElectronRoots("workbuddy", getenv)
	want := []string{
		filepath.Join("/appdata/local", "Programs", "WorkBuddy"),
		filepath.Join("/appdata/local", "WorkBuddy"),
		filepath.Join("/program-files", "Programs", "WorkBuddy"),
		filepath.Join("/program-files", "WorkBuddy"),
	}
	if len(roots) != len(want) {
		t.Fatalf("roots = %v, want %v", roots, want)
	}
	for i := range want {
		if roots[i] != want[i] {
			t.Fatalf("roots[%d] = %q, want %q (all=%v)", i, roots[i], want[i], roots)
		}
	}
	aiRoots := windowsElectronRoots("workbuddy-ai", getenv)
	if len(aiRoots) == 0 || !strings.Contains(aiRoots[0], "WorkBuddy AI") {
		t.Fatalf("workbuddy-ai roots = %v", aiRoots)
	}
}

func TestIsElectronAppBinaryRejectsBrokenLayouts(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "WorkBuddy-app.exe")
	writeFakeLauncher(t, exe)
	if isElectronAppBinary(exe) {
		t.Fatal("launcher without version/app.asar must be rejected")
	}
	os.WriteFile(filepath.Join(root, "version"), []byte("not-a-version"), 0644)
	os.MkdirAll(filepath.Join(root, "resources", "app.asar"), 0755) // 目录而非文件
	if isElectronAppBinary(exe) {
		t.Fatal("invalid version / directory app.asar must be rejected")
	}
}

func TestResolveDesktopAuthFilePrefersMigratedDataDir(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("CodeBuddyExtension fallback layout differs on macOS/Windows")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("WORKBUDDY_AUTH_FILE", "")
	t.Setenv("WORKBUDDY_AI_AUTH_FILE", "")
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("APPDATA", "")
	p, err := newWorkBuddyProvider("workbuddy", config.ProviderConfig{})
	if err != nil {
		t.Fatal(err)
	}
	oldRel := filepath.Join(".config", "CodeBuddyExtension", "Data", "Public", "auth", "workbuddy-desktop.info")
	oldPath := filepath.Join(home, oldRel)
	if err := os.MkdirAll(filepath.Dir(oldPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldPath, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := p.resolveDesktopAuthFile(); got != oldPath {
		t.Fatalf("old path fallback = %q, want %q", got, oldPath)
	}
	newPath := filepath.Join(home, ".workbuddy", "auth", "workbuddy-desktop.info")
	if err := os.MkdirAll(filepath.Dir(newPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := p.resolveDesktopAuthFile(); got != newPath {
		t.Fatalf("migrated auth path = %q, want %q", got, newPath)
	}

	ai, err := newWorkBuddyProvider("workbuddy-ai", config.ProviderConfig{})
	if err != nil {
		t.Fatal(err)
	}
	aiNew := filepath.Join(home, ".workbuddy-ai", "auth", "workbuddy-desktop-ai.info")
	if err := os.MkdirAll(filepath.Dir(aiNew), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(aiNew, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := ai.resolveDesktopAuthFile(); got != aiNew {
		t.Fatalf("workbuddy-ai migrated auth path = %q, want %q", got, aiNew)
	}
}

func TestParseAtRestPayloadNoise(t *testing.T) {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	secret := base64.StdEncoding.EncodeToString(raw)
	payload := `{"version":1,"atRestSecretKey":"` + secret + `","atRestDeveloperPublicKey":{"alg":"RSA-OAEP-256","key":"abc"}}`
	cases := map[string]string{
		"pure json":            payload,
		"leading logs":         "[AccountService] HTTP interceptor registered\r\n[window] registered { channel: 'x' }\r\n" + payload,
		"trailing logs":        payload + "\r\nactivation done\r\n",
		"field order":          `{"atRestSecretKey":"` + secret + `","version":1}`,
		"trailing json object": "[log] start\n" + payload + `\n{"event":"done"}`,
	}
	for name, input := range cases {
		got, err := parseAtRestPayload([]byte(input))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != secret {
			t.Fatalf("%s: secret mismatch", name)
		}
	}
}

func TestParseAtRestPayloadErrors(t *testing.T) {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 7)
	}
	secret := base64.StdEncoding.EncodeToString(raw)
	zero := base64.StdEncoding.EncodeToString(make([]byte, 32))
	cases := []struct {
		name    string
		input   string
		wantSub string
	}{
		{"empty", "  \n", "empty output"},
		{"launcher", "activation-log launch version=5.13.2 pendingRevision=0\nactivation-log launch child-started pid=1\n", "launcher"},
		{"bad version", `{"version":2,"atRestSecretKey":"` + secret + `"}`, "version 2"},
		{"short secret", `{"version":1,"atRestSecretKey":"AAAA"}`, "32 bytes"},
		{"all zero", `{"version":1,"atRestSecretKey":"` + zero + `"}`, "all zero"},
		{"missing payload", "log line " + secret + " end", "no {version:1, atRestSecretKey}"},
		{"raw invalid json", "not json " + secret, "no {version:1, atRestSecretKey}"},
	}
	for _, tc := range cases {
		_, err := parseAtRestPayload([]byte(tc.input))
		if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
			t.Fatalf("%s: err = %v, want containing %q", tc.name, err, tc.wantSub)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("%s: error leaked secret", tc.name)
		}
	}
}

func TestWbHelperEnvFiltersSecretsAndForwardsWslEnv(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("WSLENV forwarding applies to the Linux/WSL side only")
	}
	t.Setenv("WSL_DISTRO_NAME", "Arch")
	t.Setenv("WSLENV", "FOO/w")
	t.Setenv("MY_SECRET_TOKEN", "super-secret-value")
	t.Setenv("OPENCODE_GO_API_KEY", "sk-secret-value")
	env := wbHelperEnv()
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "ELECTRON_RUN_AS_NODE=1") {
		t.Fatalf("ELECTRON_RUN_AS_NODE missing: %v", env)
	}
	if strings.Contains(joined, "super-secret-value") || strings.Contains(joined, "sk-secret-value") {
		t.Fatalf("secret env leaked into helper env")
	}
	foundWsl := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "WSLENV=") {
			foundWsl = true
			if !strings.Contains(kv, "FOO/w") || !strings.Contains(kv, "ELECTRON_RUN_AS_NODE/w") {
				t.Fatalf("WSLENV = %q, want FOO/w + ELECTRON_RUN_AS_NODE/w", kv)
			}
		}
	}
	if !foundWsl {
		t.Fatalf("WSLENV was not forwarded under WSL: %v", env)
	}
}
