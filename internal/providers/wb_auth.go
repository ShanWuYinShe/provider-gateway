package providers

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// wbCredential 是归一化后的 WorkBuddy 凭据（字段口径与插件 auth-types 一致）。
type wbCredential struct {
	AccessToken        string
	RefreshToken       string
	ExpiresAtMs        int64
	RefreshExpiresAtMs int64
	Domain             string
	UID                string
	EnterpriseID       string
	Nickname           string
}

func (c *wbCredential) region() string {
	d := strings.ToLower(strings.TrimSpace(c.Domain))
	if d == "workbuddy.ai" || strings.HasSuffix(d, ".workbuddy.ai") {
		return "global"
	}
	return "cn"
}

// usesCnGateway 判断凭据是否属于 WorkBuddy 5.13+ 的国内网关（www.workbuddy.cn）。
// 旧凭据（www.codebuddy.cn 或空 domain）仍走 copilot.tencent.com / www.codebuddy.cn。
func (c *wbCredential) usesCnGateway() bool {
	if c == nil || c.region() != "cn" {
		return false
	}
	d := strings.ToLower(strings.TrimSpace(c.Domain))
	return d == "workbuddy.cn" || strings.HasSuffix(d, ".workbuddy.cn")
}

// cnGatewayBase 为当前国内网关凭据选择基址；staging 凭据不得落到生产域名。
func (c *wbCredential) cnGatewayBase() string {
	d := strings.ToLower(strings.TrimSpace(c.Domain))
	if d == "staging.workbuddy.cn" {
		return "https://staging.workbuddy.cn"
	}
	return wbCNGatewayBase
}

// isWbUnauthorized 识别 WorkBuddy 上游的 401 拒绝：HTTP_401 状态文本、
// APISIX HTML 401 页，以及目录失败错误里的 HTTP_401 标记。
func isWbUnauthorized(err error, status int, body []byte) bool {
	if err != nil {
		return strings.Contains(err.Error(), "HTTP_401") || strings.Contains(err.Error(), "401 Unauthorized")
	}
	if status != 200 {
		return false
	}
	text := string(body)
	return strings.Contains(text, "HTTP_401") || strings.Contains(text, "401 Unauthorized")
}

func (c *wbCredential) validAt(nowMs int64, marginMs int64) bool {
	return c.AccessToken != "" && c.ExpiresAtMs > nowMs+marginMs
}

func gatewayStateDir() string {
	if v := os.Getenv("PROVIDER_GATEWAY_HOME"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".provider-gateway"
	}
	return filepath.Join(home, ".provider-gateway")
}

// StateDir 返回网关保存 WorkBuddy 凭据副本、目录缓存与签到状态的目录。
func StateDir() string { return gatewayStateDir() }

func (p *workBuddyProvider) authEnvName() string {
	if p.name == "workbuddy-ai" {
		return "WORKBUDDY_AI_AUTH_FILE"
	}
	return "WORKBUDDY_AUTH_FILE"
}

func (p *workBuddyProvider) electronEnvName() string {
	if p.name == "workbuddy-ai" {
		return "WORKBUDDY_AI_ELECTRON_BIN"
	}
	return "WORKBUDDY_ELECTRON_BIN"
}

func (p *workBuddyProvider) desktopFilename() string {
	if p.name == "workbuddy-ai" {
		return "workbuddy-desktop-ai.info"
	}
	return "workbuddy-desktop.info"
}

func (p *workBuddyProvider) desktopAuthCandidates() []string {
	home, _ := os.UserHomeDir()
	f := p.desktopFilename()
	var out []string
	// WorkBuddy 5.13.1+ 把数据目录从 CodeBuddyExtension 迁移到 ~/.workbuddy
	//（国际版 ~/.workbuddy-ai），登录态写入 <dataDir>/auth/<desktopFilename>；
	// 新版文件才是当前 token，旧路径可能残留已吊销的历史 token，优先读取新位置。
	if home != "" {
		dataDirs := []string{".workbuddy"}
		if p.name == "workbuddy-ai" {
			dataDirs = []string{".workbuddy-ai", ".workbuddy"}
		}
		for _, dir := range dataDirs {
			out = append(out, filepath.Join(home, dir, "auth", f))
		}
	}
	switch runtime.GOOS {
	case "darwin":
		out = append(out, filepath.Join(home, "Library", "Application Support", "CodeBuddyExtension", "Data", "Public", "auth", f))
	case "windows":
		for _, base := range []string{os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA")} {
			if base != "" {
				out = append(out, filepath.Join(base, "CodeBuddyExtension", "Data", "Public", "auth", f))
			}
		}
	default:
		out = append(out, filepath.Join(home, ".config", "CodeBuddyExtension", "Data", "Public", "auth", f))
		out = append(out, filepath.Join(home, ".local", "share", "CodeBuddyExtension", "Data", "Public", "auth", f))
	}
	return out
}

func (p *workBuddyProvider) resolveDesktopAuthFile() string {
	if p.cfg.AuthFile != "" {
		return expandHome(p.cfg.AuthFile)
	}
	if v := os.Getenv(p.authEnvName()); v != "" {
		return expandHome(v)
	}
	cands := p.desktopAuthCandidates()
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	if len(cands) > 0 {
		return cands[0]
	}
	return ""
}

func expandHome(path string) string {
	path = os.Expand(path, os.Getenv)
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		if path == "~" {
			return home
		}
		return filepath.Join(home, path[2:])
	}
	return path
}

func strField(m map[string]any, key string) string {
	v := m[key]
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprint(t)
	}
}

func numField(m map[string]any, key string) (float64, bool) {
	v := m[key]
	switch t := v.(type) {
	case float64:
		return t, true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case int64:
		return float64(t), true
	case int:
		return float64(t), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	}
	return 0, false
}

func normalizeExpiryMs(m map[string]any, key string) int64 {
	f, ok := numField(m, key)
	if !ok || f <= 0 {
		return 0
	}
	if f > 1e12 {
		return int64(f)
	}
	return int64(f) * 1000
}

func asStringMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

// loadDesktopCredential 读取桌面 App 凭据文件，必要时解 $wbEncrypted 信封。
func (p *workBuddyProvider) loadDesktopCredential() (*wbCredential, error) {
	path := p.resolveDesktopAuthFile()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read desktop auth file %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("parse desktop auth file %s: %w", path, err)
	}
	auth := asStringMap(root["auth"])
	if auth == nil {
		auth = root
	}
	account := asStringMap(root["account"])
	if account == nil {
		account = root
	}
	cred := &wbCredential{
		ExpiresAtMs:        normalizeExpiryMs(auth, "expiresAt"),
		RefreshExpiresAtMs: normalizeExpiryMs(auth, "refreshExpiresAt"),
		Domain:             strField(auth, "domain"),
		UID:                strField(account, "uid"),
		EnterpriseID:       strField(account, "enterpriseId"),
		Nickname:           strField(account, "nickname"),
	}
	access, err := p.openField(auth["accessToken"])
	if err != nil {
		return nil, fmt.Errorf("decrypt accessToken: %w", err)
	}
	cred.AccessToken = access
	if refresh, rerr := p.openField(auth["refreshToken"]); rerr == nil {
		cred.RefreshToken = refresh
	}
	if cred.AccessToken == "" {
		return nil, fmt.Errorf("desktop auth file %s has no accessToken; sign in to the WorkBuddy app first", path)
	}
	return cred, nil
}

func (p *workBuddyProvider) openField(v any) (string, error) {
	switch t := v.(type) {
	case nil:
		return "", nil
	case string:
		return t, nil
	case map[string]any:
		env, _ := t["envelope"].(string)
		if env == "" {
			return "", fmt.Errorf("unsupported encrypted field shape")
		}
		return p.decryptEnvelope(env)
	default:
		return "", fmt.Errorf("unsupported credential field type %T", v)
	}
}

type wbEnvelopeInner struct {
	Suite      int    `json:"suite"`
	KeyID      string `json:"keyId"`
	Nonce      string `json:"nonce"`
	AuthTag    string `json:"authTag"`
	Ciphertext string `json:"ciphertext"`
}

func (p *workBuddyProvider) decryptEnvelope(envelopeB64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(envelopeB64)
	if err != nil {
		return "", fmt.Errorf("decode envelope: %w", err)
	}
	var inner wbEnvelopeInner
	if err := json.Unmarshal(raw, &inner); err != nil {
		return "", fmt.Errorf("parse envelope: %w", err)
	}
	if inner.Suite != 1 {
		return "", fmt.Errorf("unsupported envelope suite %d", inner.Suite)
	}
	secret, err := p.atRestSecret()
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(secret))
	sum := sha256.Sum256(key[:])
	expectKeyID := hex.EncodeToString(sum[:])[:16]
	if expectKeyID != inner.KeyID {
		return "", fmt.Errorf("envelope keyId mismatch (app re-sealed credentials with a new key); open the WorkBuddy app once so it re-seals the auth file")
	}
	nonce, err := base64.StdEncoding.DecodeString(inner.Nonce)
	if err != nil {
		return "", fmt.Errorf("decode nonce: %w", err)
	}
	tag, err := base64.StdEncoding.DecodeString(inner.AuthTag)
	if err != nil {
		return "", fmt.Errorf("decode authTag: %w", err)
	}
	ct, err := base64.StdEncoding.DecodeString(inner.Ciphertext)
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	plain, err := gcm.Open(nil, nonce, append(append([]byte{}, ct...), tag...), buildWbAAD(inner.KeyID, inner.Suite))
	if err != nil {
		return "", fmt.Errorf("open envelope (wrong key or corrupted file): %w", err)
	}
	return string(plain), nil
}

func buildWbAAD(keyID string, suite int) []byte {
	var buf []byte
	buf = append(buf, []byte("WB-AAD")...)
	buf = append(buf, 0)
	buf = append(buf, 1)
	lp := func(s string) {
		var h [4]byte
		binary.BigEndian.PutUint32(h[:], uint32(len(s)))
		buf = append(buf, h[:]...)
		buf = append(buf, s...)
	}
	lp("WBEV1")
	lp("sym-v1")
	var sb [4]byte
	binary.BigEndian.PutUint32(sb[:], uint32(suite))
	buf = append(buf, sb[:]...)
	lp(keyID)
	buf = append(buf, 2, 0, 0)
	return buf
}
