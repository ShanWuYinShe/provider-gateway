package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"providergateway/internal/upstream"
)

// wbHelperScript 与插件一致：向 Electron 要 at-rest 密钥（loggerGet 的私有绑定通道）。
const wbHelperScript = "process.stdout.write(String(process._linkedBinding('electron_browser_workbuddy_storage').loggerGet()))"

type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.buf.Len() >= c.limit {
		return len(p), nil
	}
	remain := c.limit - c.buf.Len()
	if len(p) > remain {
		_, _ = c.buf.Write(p[:remain])
		return len(p), nil
	}
	return c.buf.Write(p)
}

func wbHelperEnv() []string {
	allow := map[string]bool{
		"path": true, "pathext": true, "home": true, "userprofile": true, "homedrive": true, "homepath": true,
		"appdata": true, "localappdata": true, "programdata": true, "programfiles": true, "programfiles(x86)": true,
		"tmpdir": true, "temp": true, "tmp": true, "lang": true, "lc_all": true, "lc_ctype": true, "tz": true,
		"user": true, "username": true, "logname": true, "shell": true, "comspec": true, "systemdrive": true,
		"systemroot": true, "windir": true,
	}
	var env []string
	wslenv := ""
	wslenvSet := false
	for _, kv := range os.Environ() {
		idx := strings.Index(kv, "=")
		if idx < 0 {
			continue
		}
		key, val := kv[:idx], kv[idx+1:]
		lower := strings.ToLower(key)
		if lower == "wslenv" {
			wslenv = val
			wslenvSet = true
			continue
		}
		if allow[lower] {
			env = append(env, kv)
		}
	}
	// Linux 侧（WSL）跨 interop 调 Windows Electron 时，白名单环境变量需经 WSLENV 转发；
	// 原生 Windows 下 runtime.GOOS == windows，不受影响。
	if runtime.GOOS == "linux" && (os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "") {
		if !wslEnvHasField(wslenv, "ELECTRON_RUN_AS_NODE") {
			wslenv = appendWslEnvField(wslenv, "ELECTRON_RUN_AS_NODE/w")
		}
		wslenvSet = true
	}
	if wslenvSet {
		env = append(env, "WSLENV="+wslenv)
	}
	return append(env, "ELECTRON_RUN_AS_NODE=1")
}

func wslEnvHasField(existing, name string) bool {
	for _, part := range strings.Split(existing, ":") {
		if part == name || strings.HasPrefix(part, name+"/") {
			return true
		}
	}
	return false
}

func appendWslEnvField(existing, field string) string {
	parts := make([]string, 0, 4)
	for _, part := range strings.Split(existing, ":") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	parts = append(parts, field)
	return strings.Join(parts, ":")
}

func (p *workBuddyProvider) atRestSecret() (string, error) {
	p.secretMu.Lock()
	defer p.secretMu.Unlock()
	if p.secret != "" {
		return p.secret, nil
	}
	bin, err := p.electronPath()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-e", wbHelperScript)
	cmd.Env = wbHelperEnv()
	cmd.Stdin = nil
	errOut := &cappedBuffer{limit: 64 << 10}
	cmd.Stderr = errOut
	out := &cappedBuffer{limit: 1 << 20}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(strings.ReplaceAll(string(errOut.buf.Bytes()), "\r", ""))
		if detail != "" {
			return "", fmt.Errorf("electron at-rest helper %s failed: %w: %s", bin, err, truncateStr(detail, 240))
		}
		return "", fmt.Errorf("electron at-rest helper %s failed: %w", bin, err)
	}
	secret, err := parseAtRestPayload(out.buf.Bytes())
	if err != nil {
		return "", err
	}
	p.secret = secret
	return secret, nil
}

type atRestPayload struct {
	Version         int    `json:"version"`
	AtRestSecretKey string `json:"atRestSecretKey"`
}

func validateAtRestPayload(payload atRestPayload) (string, error) {
	if payload.Version != 1 {
		return "", fmt.Errorf("at-rest helper payload version %d unsupported", payload.Version)
	}
	decoded, err := base64.StdEncoding.DecodeString(payload.AtRestSecretKey)
	if err != nil || len(decoded) != 32 {
		return "", fmt.Errorf("at-rest secret is not canonical base64 of 32 bytes")
	}
	if base64.StdEncoding.EncodeToString(decoded) != payload.AtRestSecretKey {
		return "", fmt.Errorf("at-rest secret is not canonical base64")
	}
	allZero := true
	for _, b := range decoded {
		if b != 0 {
			allZero = false
		}
	}
	if allZero {
		return "", fmt.Errorf("at-rest secret is all zero")
	}
	return payload.AtRestSecretKey, nil
}

// parseAtRestPayload 从 helper 标准输出中取出 at-rest 密钥。
// 某些 Electron 发行版会在 payload 前打印启动日志，故先尝试整段 JSON，再按
// atRestSecretKey 标记定位最后一个完整对象；错误信息不回显原始输出，避免泄漏密钥。
func parseAtRestPayload(data []byte) (string, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return "", fmt.Errorf("parse at-rest helper output: empty output")
	}
	var direct atRestPayload
	if err := json.Unmarshal(trimmed, &direct); err == nil {
		if direct.Version != 0 || direct.AtRestSecretKey != "" {
			return validateAtRestPayload(direct)
		}
	}
	marker := []byte(`"atRestSecretKey"`)
	if idx := bytes.LastIndex(trimmed, marker); idx >= 0 {
		for start := idx; start >= 0; {
			pos := bytes.LastIndexByte(trimmed[:start], '{')
			if pos < 0 {
				break
			}
			dec := json.NewDecoder(bytes.NewReader(trimmed[pos:]))
			var payload atRestPayload
			if err := dec.Decode(&payload); err == nil && (payload.Version != 0 || payload.AtRestSecretKey != "") {
				return validateAtRestPayload(payload)
			}
			start = pos
		}
	}
	if bytes.Contains(trimmed, []byte("activation-log launch")) {
		return "", fmt.Errorf("parse at-rest helper output: got WorkBuddy launcher output instead of its Electron binary; point electronBin or the WORKBUDDY_ELECTRON_BIN env var at the Electron executable (for versioned layouts: versions\\<version>\\WorkBuddy-app.exe)")
	}
	return "", fmt.Errorf("parse at-rest helper output: no {version:1, atRestSecretKey} JSON payload found (output %d bytes)", len(trimmed))
}

func (p *workBuddyProvider) electronPath() (string, error) {
	if p.cfg.ElectronBin != "" {
		b := expandHome(p.cfg.ElectronBin)
		if isExecutableFile(b) {
			return b, nil
		}
		return "", fmt.Errorf("configured electronBin %s is not executable", b)
	}
	if v := os.Getenv(p.electronEnvName()); v != "" {
		b := expandHome(v)
		if isExecutableFile(b) {
			return b, nil
		}
		return "", fmt.Errorf("%s=%s is not executable", p.electronEnvName(), b)
	}
	if runtime.GOOS == "windows" {
		roots := windowsElectronRoots(p.name, os.Getenv)
		if found := discoverElectronInRoots(roots, p.electronExeNames()); found != "" {
			return found, nil
		}
		return "", fmt.Errorf("workbuddy electron helper not found in %s; install or update the WorkBuddy app, or set %s to its Electron executable (for versioned layouts: versions\\<version>\\WorkBuddy-app.exe)", strings.Join(roots, "; "), p.electronEnvName())
	}
	var defaults []string
	switch runtime.GOOS {
	case "darwin":
		app := "WorkBuddy.app"
		if p.name == "workbuddy-ai" {
			app = "WorkBuddy AI.app"
		}
		home, _ := os.UserHomeDir()
		defaults = []string{
			filepath.Join("/Applications", app, "Contents", "MacOS", "Electron"),
			filepath.Join(home, "Applications", app, "Contents", "MacOS", "Electron"),
		}
	default:
		for _, c := range []string{"workbuddy", "codebuddy", "WorkBuddy"} {
			if path, err := exec.LookPath(c); err == nil {
				defaults = append(defaults, path)
			}
		}
	}
	for _, d := range defaults {
		if isExecutableFile(d) {
			return d, nil
		}
	}
	if runtime.GOOS == "darwin" {
		bundleID := "com.tencent.workbuddy.mac"
		if p.name == "workbuddy-ai" {
			bundleID = "com.workbuddy.workbuddy-ai"
		}
		if found, err := discoverElectronDarwin(bundleID); err == nil && found != "" {
			return found, nil
		}
	}
	return "", fmt.Errorf("workbuddy electron helper not found; install the WorkBuddy app or set %s", p.electronEnvName())
}

func (p *workBuddyProvider) electronExeNames() []string {
	if p.name == "workbuddy-ai" {
		return []string{
			"WorkBuddy AI-app.exe", "WorkBuddyAI-app.exe", "WorkBuddy-ai-app.exe",
			"WorkBuddy AI.exe", "WorkBuddyAI.exe", "WorkBuddy-ai.exe",
		}
	}
	return []string{"WorkBuddy-app.exe", "WorkBuddy.exe"}
}

// windowsElectronRoots 返回 Windows 上可能的 WorkBuddy 安装根目录。
// 安装器新布局把启动器放在根目录（%LOCALAPPDATA%\\Programs\\WorkBuddy\\WorkBuddy.exe），
// 真正的 Electron 可执行文件在 versions/<version>/ 下；旧布局则直接在根目录。
func windowsElectronRoots(name string, getenv func(string) string) []string {
	var bases []string
	seenBase := map[string]bool{}
	for _, key := range []string{"LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)", "ProgramData"} {
		v := strings.TrimSpace(getenv(key))
		if v == "" {
			continue
		}
		k := strings.ToLower(filepath.Clean(v))
		if seenBase[k] {
			continue
		}
		seenBase[k] = true
		bases = append(bases, v)
	}
	products := []string{"WorkBuddy"}
	if name == "workbuddy-ai" {
		products = []string{"WorkBuddy AI", "WorkBuddyAI", "WorkBuddy-ai"}
	}
	var roots []string
	seen := map[string]bool{}
	add := func(dir string) {
		k := strings.ToLower(filepath.Clean(dir))
		if seen[k] {
			return
		}
		seen[k] = true
		roots = append(roots, dir)
	}
	for _, base := range bases {
		for _, product := range products {
			add(filepath.Join(base, "Programs", product))
			add(filepath.Join(base, product))
		}
	}
	return roots
}

var electronVersionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$`)

// isElectronAppBinary 验证 exe 位于真实 Electron 应用目录（同级 version 文件与 resources/app.asar），
// 以排除 WorkBuddy 启动器（WorkBuddy.exe 545KB，会把 ELECTRON_RUN_AS_NODE 转发给子进程并打印 activation-log）、
// 更新服务与残留 stub。
func isElectronAppBinary(path string) bool {
	if !isExecutableFile(path) {
		return false
	}
	dir := filepath.Dir(path)
	rawVersion, err := os.ReadFile(filepath.Join(dir, "version"))
	if err != nil || !electronVersionPattern.MatchString(strings.TrimSpace(string(rawVersion))) {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, "resources", "app.asar"))
	if err != nil || info.IsDir() {
		return false
	}
	return true
}

type electronCandidate struct {
	path      string
	version   string
	versioned bool
}

// discoverElectronInRoots 在给定安装根目录中寻找真实的 Electron 可执行文件：
// 优先 versions/<version>/ 版本目录（忽略 .*.stub 等隐藏目录，按版本号取最高），
// 其次兼容旧版直接放在根目录的 Electron 二进制；启动器等不满足应用布局的 exe 一律跳过。
func discoverElectronInRoots(roots []string, exeNames []string) string {
	var candidates []electronCandidate
	seen := map[string]bool{}
	addCandidate := func(path, version string, versioned bool) {
		key := strings.ToLower(filepath.Clean(path))
		if seen[key] {
			return
		}
		seen[key] = true
		candidates = append(candidates, electronCandidate{path: path, version: version, versioned: versioned})
	}
	for _, root := range roots {
		for _, exe := range exeNames {
			p := filepath.Join(root, exe)
			if isElectronAppBinary(p) {
				addCandidate(p, "", false)
			}
		}
		versionsDir := filepath.Join(root, "versions")
		entries, err := os.ReadDir(versionsDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			dir := filepath.Join(versionsDir, name)
			for _, exe := range exeNames {
				p := filepath.Join(dir, exe)
				if isElectronAppBinary(p) {
					addCandidate(p, name, true)
				}
			}
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].versioned != candidates[j].versioned {
			return candidates[i].versioned
		}
		if candidates[i].versioned {
			if cmp := compareElectronVersions(candidates[i].version, candidates[j].version); cmp != 0 {
				return cmp > 0
			}
		}
		return candidates[i].path < candidates[j].path
	})
	return candidates[0].path
}

func compareElectronVersions(a, b string) int {
	pa := parseVersionNums(a)
	pb := parseVersionNums(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var va, vb int
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va != vb {
			if va > vb {
				return 1
			}
			return -1
		}
	}
	return strings.Compare(a, b)
}

func parseVersionNums(s string) []int {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	parts := strings.Split(s, ".")
	var out []int
	for _, part := range parts {
		n := 0
		digits := 0
		for _, r := range part {
			if r < '0' || r > '9' {
				break
			}
			n = n*10 + int(r-'0')
			digits++
		}
		if digits == 0 {
			break
		}
		out = append(out, n)
	}
	return out
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0111 != 0
}

func discoverElectronDarwin(bundleID string) (string, error) {
	query := "kMDItemCFBundleIdentifier == '" + bundleID + "'"
	out, err := exec.Command("mdfind", query).Output()
	if err != nil {
		return "", fmt.Errorf("mdfind: %w", err)
	}
	seen := map[string]bool{}
	var found []string
	sep := string([]byte{10})
	for _, line := range strings.Split(string(out), sep) {
		app := strings.TrimSpace(line)
		if app == "" || !strings.HasSuffix(app, ".app") {
			continue
		}
		plistOut, perr := exec.Command("plutil", "-extract", "CFBundleIdentifier", "raw", filepath.Join(app, "Contents", "Info.plist")).Output()
		if perr != nil || strings.TrimSpace(string(plistOut)) != bundleID {
			continue
		}
		bin := filepath.Join(app, "Contents", "MacOS", "Electron")
		if !isExecutableFile(bin) {
			continue
		}
		real, rerr := filepath.EvalSymlinks(bin)
		if rerr != nil {
			real = bin
		}
		if !seen[real] {
			seen[real] = true
			found = append(found, real)
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	if len(found) == 0 {
		return "", fmt.Errorf("no app with bundle %s found via mdfind", bundleID)
	}
	return "", fmt.Errorf("multiple apps with bundle %s found via mdfind", bundleID)
}

func (p *workBuddyProvider) ownStatePath() string {
	return filepath.Join(gatewayStateDir(), "auth-"+p.name+".json")
}

func credFromFlatMap(m map[string]any) *wbCredential {
	if m == nil {
		return nil
	}
	c := &wbCredential{
		AccessToken:        strField(m, "accessToken"),
		RefreshToken:       strField(m, "refreshToken"),
		ExpiresAtMs:        normalizeExpiryMs(m, "expiresAt"),
		RefreshExpiresAtMs: normalizeExpiryMs(m, "refreshExpiresAt"),
		Domain:             strField(m, "domain"),
		UID:                strField(m, "uid"),
		EnterpriseID:       strField(m, "enterpriseId"),
		Nickname:           strField(m, "nickname"),
	}
	if c.AccessToken == "" {
		return nil
	}
	return c
}

func (p *workBuddyProvider) loadOwnCredential() *wbCredential {
	data, err := os.ReadFile(p.ownStatePath())
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	return credFromFlatMap(m)
}

func (p *workBuddyProvider) loadPluginCopyCredential() *wbCredential {
	home, _ := os.UserHomeDir()
	file := ".workbuddy-auth.json"
	if p.name == "workbuddy-ai" {
		file = ".workbuddy-ai-auth.json"
	}
	data, err := os.ReadFile(filepath.Join(home, ".dsh", ".dsh-any-connect", file))
	if err != nil {
		return nil
	}
	var root map[string]any
	if json.Unmarshal(data, &root) != nil {
		return nil
	}
	if cred := credFromFlatMap(asStringMap(root["credential"])); cred != nil {
		return cred
	}
	return credFromFlatMap(root)
}

func (p *workBuddyProvider) saveOwnCredential(c *wbCredential) {
	dir := gatewayStateDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return
	}
	doc := map[string]any{"accessToken": c.AccessToken, "refreshToken": c.RefreshToken, "expiresAt": c.ExpiresAtMs, "refreshExpiresAt": c.RefreshExpiresAtMs, "domain": c.Domain, "uid": c.UID, "enterpriseId": c.EnterpriseID, "nickname": c.Nickname}
	data, err := json.Marshal(doc)
	if err != nil {
		return
	}
	tmp := p.ownStatePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return
	}
	_ = os.Rename(tmp, p.ownStatePath())
}

// credential 解析并缓存有效凭据：桌面文件优先，自己保存的刷新结果在更新时胜出，最后回落插件副本。
func (p *workBuddyProvider) credential() (*wbCredential, error) {
	p.credMu.Lock()
	defer p.credMu.Unlock()
	if p.cred != nil {
		return p.cred, nil
	}
	desk, deskErr := p.loadDesktopCredential()
	own := p.loadOwnCredential()
	pluginCopy := p.loadPluginCopyCredential()
	var chosen *wbCredential
	if desk != nil {
		chosen = desk
		for _, other := range []*wbCredential{own, pluginCopy} {
			if other != nil && other.ExpiresAtMs > chosen.ExpiresAtMs && (other.UID == "" || chosen.UID == "" || other.UID == chosen.UID) {
				chosen = other
			}
		}
	} else if own != nil {
		chosen = own
	} else if pluginCopy != nil {
		chosen = pluginCopy
	}
	if chosen == nil {
		if deskErr != nil {
			return nil, fmt.Errorf("workbuddy credential unavailable: %v", deskErr)
		}
		return nil, fmt.Errorf("workbuddy credential unavailable; sign in to the WorkBuddy app first")
	}
	expected := "cn"
	if p.name == "workbuddy-ai" {
		expected = "global"
	}
	if chosen.region() != expected {
		return nil, fmt.Errorf("workbuddy credential domain %q does not match provider %s (expected region %s); sign in to the corresponding WorkBuddy app", chosen.Domain, p.name, expected)
	}
	p.cred = chosen
	return chosen, nil
}

func (p *workBuddyProvider) cachedCredential() *wbCredential {
	p.credMu.Lock()
	defer p.credMu.Unlock()
	return p.cred
}

// accessToken 返回仍有至少 5 分钟有效期的 accessToken，必要时先刷新（单飞 + 30 秒节流）。
func (p *workBuddyProvider) accessToken() (string, error) {
	cred, err := p.credential()
	if err != nil {
		return "", err
	}
	now := time.Now().UnixMilli()
	if cred.validAt(now, 5*60*1000) {
		return cred.AccessToken, nil
	}
	if cred.RefreshToken == "" {
		if cred.AccessToken != "" {
			return cred.AccessToken, nil
		}
		return "", fmt.Errorf("workbuddy: no access token; sign in to the WorkBuddy app first")
	}
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()
	cred = p.cachedCredential()
	if cred == nil {
		return "", fmt.Errorf("workbuddy credential disappeared during refresh")
	}
	now = time.Now().UnixMilli()
	if cred.validAt(now, 5*60*1000) {
		return cred.AccessToken, nil
	}
	if time.Since(p.lastRefresh) < 30*time.Second && cred.AccessToken != "" {
		return cred.AccessToken, nil
	}
	c := *cred
	if err := p.doRefresh(&c, false); err != nil {
		return "", err
	}
	p.lastRefresh = time.Now()
	p.lastRefreshFailure = time.Time{}
	p.credMu.Lock()
	p.cred = &c
	p.credMu.Unlock()
	p.saveOwnCredential(&c)
	return c.AccessToken, nil
}

// refreshAfterUnauthorized 在 WorkBuddy 提前撤销会话（上游 401）后强制刷新一次，
// 忽略 JWT 本地到期时间；并发单飞，失败退避且不把已撤销 token 当成功返回。
func (p *workBuddyProvider) refreshAfterUnauthorized(staleAccessToken string) (*wbCredential, error) {
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()
	cred := p.cachedCredential()
	if cred == nil {
		var err error
		cred, err = p.credential()
		if err != nil {
			return nil, fmt.Errorf("workbuddy: WorkBuddy rejected the access token and sign-in disappeared; sign in again in the WorkBuddy desktop app: %w", err)
		}
	}
	if cred.AccessToken != staleAccessToken {
		return cred, nil
	}
	if time.Since(p.lastRefreshFailure) < wbGatewayRefreshInterval {
		return nil, fmt.Errorf("workbuddy: WorkBuddy rejected the access token and token refresh failed recently; sign in again in the WorkBuddy desktop app")
	}
	if cred.RefreshToken == "" {
		p.lastRefreshFailure = time.Now()
		return nil, fmt.Errorf("workbuddy: WorkBuddy rejected the access token and no refresh token is stored; sign in again in the WorkBuddy desktop app")
	}
	c := *cred
	if err := p.doRefresh(&c, true); err != nil {
		p.lastRefreshFailure = time.Now()
		return nil, fmt.Errorf("workbuddy: WorkBuddy rejected the access token and token refresh failed (%v); sign in again in the WorkBuddy desktop app", err)
	}
	if c.AccessToken == staleAccessToken {
		p.lastRefreshFailure = time.Now()
		return nil, fmt.Errorf("workbuddy: WorkBuddy rejected the access token but refresh returned the same token; sign in again in the WorkBuddy desktop app")
	}
	p.lastRefresh = time.Now()
	p.lastRefreshFailure = time.Time{}
	p.credMu.Lock()
	p.cred = &c
	p.credMu.Unlock()
	p.saveOwnCredential(&c)
	return &c, nil
}

func (p *workBuddyProvider) doRefresh(cred *wbCredential, strict bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	url := p.chatBaseFor(cred) + "/v2/plugin/auth/token/refresh"
	var body io.Reader
	if cred.usesCnGateway() {
		body = strings.NewReader("{}")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return err
	}
	for k, v := range p.commonHeaders(cred) {
		httpReq.Header.Set(k, v)
	}
	httpReq.Header.Set("X-Refresh-Token", cred.RefreshToken)
	if cred.usesCnGateway() {
		httpReq.Header.Set("X-Auth-Refresh-Source", "plugin")
		for k, v := range p.identityHeaders(cred) {
			httpReq.Header.Set(k, v)
		}
	} else {
		httpReq.Header.Set("X-Auth-Refresh-Source", "workbuddy")
		if cred.EnterpriseID != "" {
			httpReq.Header.Set("X-Enterprise-Id", cred.EnterpriseID)
		}
	}
	resp, err := upstream.Client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("workbuddy token refresh transport: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	env, err := parseEnvelope(data)
	if err != nil {
		return fmt.Errorf("workbuddy token refresh: %w", err)
	}
	if resp.StatusCode != 200 || env.Code != 0 {
		return fmt.Errorf("workbuddy token refresh failed (HTTP_%d): %s", resp.StatusCode, truncateStr(env.Msg, 160))
	}
	access := strField(env.Data, "accessToken")
	if access == "" {
		return fmt.Errorf("workbuddy token refresh returned no accessToken; sign in again in the WorkBuddy app")
	}
	if strict && access == cred.AccessToken {
		return fmt.Errorf("workbuddy token refresh returned the same token")
	}
	cred.AccessToken = access
	if rt := strField(env.Data, "refreshToken"); rt != "" {
		cred.RefreshToken = rt
	}
	if secs, ok := numField(env.Data, "expiresIn"); ok && secs > 0 {
		cred.ExpiresAtMs = time.Now().UnixMilli() + int64(secs)*1000
	} else {
		cred.ExpiresAtMs = time.Now().UnixMilli() + 10*60*1000
	}
	if d := strField(env.Data, "domain"); d != "" {
		cred.Domain = d
	}
	return nil
}

func truncateStr(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (p *workBuddyProvider) chatBaseFor(cred *wbCredential) string {
	if p.cfg.BaseURL != "" {
		return strings.TrimRight(p.cfg.BaseURL, "/")
	}
	if cred != nil && cred.region() == "global" {
		return wbGlobalBase
	}
	if cred != nil && cred.usesCnGateway() {
		return cred.cnGatewayBase()
	}
	return wbCNChatBase
}

func (p *workBuddyProvider) billingBaseFor(cred *wbCredential) string {
	if cred != nil && cred.region() == "global" {
		return wbGlobalBase
	}
	if cred != nil && cred.usesCnGateway() {
		return cred.cnGatewayBase()
	}
	return wbCNBillingBase
}

func (p *workBuddyProvider) clientUserAgent(cred *wbCredential) string {
	if cred != nil && cred.usesCnGateway() {
		return wbCNClientUA
	}
	return wbClientUA
}

func (p *workBuddyProvider) identityHeaders(cred *wbCredential) map[string]string {
	if cred == nil {
		return map[string]string{
			"X-No-User-Id": "1", "X-No-Enterprise-Id": "1", "X-No-Department-Info": "1",
		}
	}
	h := map[string]string{}
	if cred.UID == "" {
		h["X-No-User-Id"] = "1"
	} else {
		h["X-User-Id"] = cred.UID
	}
	if cred.EnterpriseID == "" {
		h["X-No-Enterprise-Id"] = "1"
	} else {
		h["X-Enterprise-Id"] = cred.EnterpriseID
	}
	if cred.Domain == "" {
		h["X-No-Department-Info"] = "1"
	} else {
		h["X-Domain"] = cred.Domain
	}
	return h
}

func (p *workBuddyProvider) commonHeaders(cred *wbCredential) map[string]string {
	origin := p.billingBaseFor(cred)
	h := map[string]string{
		"Accept":           "application/json, text/plain, */*",
		"X-Requested-With": "XMLHttpRequest",
		"Origin":           origin,
		"Referer":          origin + "/",
		"User-Agent":       p.clientUserAgent(cred),
		"Content-Type":     "application/json",
	}
	if cred != nil && cred.usesCnGateway() {
		h["X-Product"] = "SaaS"
		for k, v := range p.identityHeaders(cred) {
			h[k] = v
		}
	}
	return h
}

// catalogHeaders 对齐 5.13.2 国内 v3/config 与国际版 v3/config 的目录请求头。
func (p *workBuddyProvider) catalogHeaders(cred *wbCredential, ua string) map[string]string {
	h := p.commonHeaders(cred)
	h["Accept"] = "application/json"
	h["User-Agent"] = ua
	h["Authorization"] = "Bearer " + cred.AccessToken
	if cred.usesCnGateway() {
		h["X-Product"] = "SaaS"
		for k, v := range p.identityHeaders(cred) {
			h[k] = v
		}
		h["X-IDE-Type"] = "WorkBuddy"
		h["X-IDE-Name"] = "WorkBuddy"
		h["X-IDE-Version"] = wbCNAppVersion
		h["X-Private-Data"] = "true"
	} else if cred.region() == "global" {
		h["X-Product"] = "SaaS"
	}
	return h
}

type wbEnvelope struct {
	Code int
	Msg  string
	Data map[string]any
}

func parseEnvelope(data []byte) (*wbEnvelope, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("non-JSON upstream document: %s", truncateStr(string(data), 160))
	}
	env := &wbEnvelope{Msg: strField(raw, "msg")}
	if code, ok := numField(raw, "code"); ok {
		env.Code = int(code)
	}
	if d := asStringMap(raw["data"]); d != nil {
		env.Data = d
	} else {
		env.Data = map[string]any{}
	}
	return env, nil
}
