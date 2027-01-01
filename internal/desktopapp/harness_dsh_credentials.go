package desktopapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// DSH 的凭据存储。
//
// DSH 的 provider 条目用 apiKeyEnv 引用一个「凭据名」：
// DSH 先在自己的凭据文件（$DSH_HOME/.credentials.yaml 顶层 refs 段）里找这个名字，
// 再找启动环境里的同名变量；两处都没有就抛 MISSING_CREDENTIAL，
// 整条路由都用不了（请求根本发不出去）。
//
// 所以导出文件里只写凭据名，真正的密钥放在 DSH 自己的凭据文件里：
// 补丁可以随手复制、传阅、放进 git，而密钥留在只有本人能读的地方。

const (
	// dshCredentialRefName 是我们在 provider 条目里引用的凭据名。
	dshCredentialRefName = "PROVIDER_GW_API_KEY"
	// dshCredentialsFileName 是 DSH 凭据文件名（固定名）。
	dshCredentialsFileName = ".credentials.yaml"
	// dshCredentialDocVersion 是我们写出的凭据文件版本（DSH 只认 1）。
	dshCredentialDocVersion = 1
)

// dshCredentialsPath 返回 DSH 自己的凭据文件路径。
func dshCredentialsPath() string {
	home := dshHome()
	if home == "" {
		return ""
	}
	return filepath.Join(home, dshCredentialsFileName)
}

// dshCredentialValue 读出凭据文件里某个引用名当前的值。
//
// 文件不存在 = 没有这个凭据（不是错误）：那种情况由调用方决定要不要写。
func dshCredentialValue(path, name string) (string, bool, error) {
	if path == "" || name == "" {
		return "", false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	doc, err := parseDSHCredentialDoc(data)
	if err != nil {
		return "", false, err
	}
	v, ok := doc.refs[name]
	if !ok || strings.TrimSpace(v) == "" {
		return "", false, nil
	}
	return v, true, nil
}

// dshCredentialDoc 是凭据文件里我们能动的那一小块：refs 段。
//
// 只认一种形状：顶层 version 加块状 refs（名字: 值）。
// 形状不认识（缺 version、flow 写法、锚点/别名、嵌套结构）时一律不改：
// 那个文件里存着用户全部的 DSH 密钥，写坏了谁都救不回来。
type dshCredentialDoc struct {
	lines []string
	// refs 是引用名到值的映射（按文件顺序）。
	refs map[string]string
	// refLines 是每个引用名所在行的下标。
	refLines map[string]int
	// refsLine 是 "refs:" 那一行的下标；-1 表示文件里没有 refs 段。
	refsLine int
	// refsEnd 是 refs 段最后一行（含）；没有 refs 段时是 -1。
	refsEnd int
	// refIndent 是 refs 段里条目用的缩进（没有条目时是 2 空格）。
	refIndent string
}

// parseDSHCredentialDoc 解析凭据文件。
//
// 形状不认识时返回错误：调用方要改成「不动这个文件、只报告」。
func parseDSHCredentialDoc(data []byte) (*dshCredentialDoc, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	doc := &dshCredentialDoc{
		lines: lines, refs: map[string]string{}, refLines: map[string]int{},
		refsLine: -1, refsEnd: -1, refIndent: "  ",
	}
	version := ""
	haveVersion := false
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			continue
		}
		if indentOf(line) > 0 {
			// 顶层键下面的内容由各自的块负责；refs 块在下面单独收。
			continue
		}
		key, val, ok := splitDSHYAMLKey(line)
		if !ok {
			return nil, fmt.Errorf("凭据文件第 %d 行不是「键: 值」：%s", i+1, strings.TrimSpace(line))
		}
		switch key {
		case "version":
			v, err := dshYAMLScalar(val)
			if err != nil {
				return nil, fmt.Errorf("凭据文件的 version 写法看不懂: %w", err)
			}
			version = v
			haveVersion = true
		case "refs":
			if strings.TrimSpace(val) != "" {
				return nil, errors.New("凭据文件的 refs 是一行内联写法，改不动")
			}
			doc.refsLine = i
			j := i + 1
			for ; j < len(lines); j++ {
				sub := lines[j]
				if strings.TrimSpace(sub) == "" {
					continue
				}
				if indentOf(sub) == 0 {
					break
				}
				name, value, err := parseDSHRefLine(sub, j+1)
				if err != nil {
					return nil, err
				}
				// 值是空的：可能是「名字下面还有一层」（那我们只解析了一半），
				// 也可能真是个空值。分不清就不改。
				if value == "" && dshNextIndentDeeper(lines, j) {
					return nil, fmt.Errorf("凭据文件第 %d 行的 %s 下面还有一层，改不动", j+1, name)
				}
				if _, dup := doc.refs[name]; dup {
					return nil, fmt.Errorf("凭据文件里 %s 出现了两次", name)
				}
				doc.refs[name] = value
				doc.refLines[name] = j
				doc.refIndent = sub[:len(sub)-len(strings.TrimLeft(sub, " "))]
			}
			doc.refsEnd = j - 1
			i = j - 1
		}
	}
	if !haveVersion {
		return nil, errors.New("凭据文件里没有 version 字段（DSH 只认 version: 1 的布局），改不动")
	}
	if version != strconv.Itoa(dshCredentialDocVersion) {
		return nil, fmt.Errorf("凭据文件的 version 是 %s，本应用只认 %d，改不动", version, dshCredentialDocVersion)
	}
	return doc, nil
}

// splitDSHYAMLKey 把一行拆成键与值：键只允许字母、数字、下划线、点与连字符。
// 值必须跟在「冒号 + 空格」后面，或整行只有键——否则不是键值对。
func splitDSHYAMLKey(line string) (string, string, bool) {
	trimmed := strings.TrimRight(line, " \t\r")
	idx := strings.Index(trimmed, ":")
	if idx <= 0 {
		return "", "", false
	}
	key := strings.TrimSpace(trimmed[:idx])
	if key == "" {
		return "", "", false
	}
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '-' || r == '.':
		default:
			return "", "", false
		}
	}
	rest := trimmed[idx+1:]
	if rest != "" && !strings.HasPrefix(rest, " ") {
		return "", "", false
	}
	return key, strings.TrimSpace(rest), true
}

// parseDSHRefLine 解析 refs 段里的一行：名字与值。
func parseDSHRefLine(line string, lineNo int) (string, string, error) {
	trimmed := strings.TrimSpace(line)
	name, val, ok := splitDSHYAMLKey(trimmed)
	if !ok {
		return "", "", fmt.Errorf("凭据文件第 %d 行不是「名字: 值」：%s", lineNo, trimmed)
	}
	value, err := dshYAMLScalar(val)
	if err != nil {
		return "", "", fmt.Errorf("凭据文件第 %d 行的值看不懂: %w", lineNo, err)
	}
	return name, value, nil
}

// dshYAMLScalar 解析一个 YAML 标量。
//
// 只认双引号、单引号与普通标量三种；锚点、别名、合并键、流式集合一律拒绝：
// 这些结构改写之后 DSH 自己都解析不了。
func dshYAMLScalar(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if strings.HasPrefix(v, "\"") {
		if !strings.HasSuffix(v, "\"") || len(v) < 2 {
			return "", errors.New("双引号没闭合")
		}
		return unquoteDSHDoubleQuoted(v[1 : len(v)-1])
	}
	if strings.HasPrefix(v, "'") {
		if !strings.HasSuffix(v, "'") || len(v) < 2 {
			return "", errors.New("单引号没闭合")
		}
		return strings.ReplaceAll(v[1:len(v)-1], "''", "'"), nil
	}
	switch v[0] {
	case '&', '*', '!', '|', '>', '%', '@', '`', '{', '[', '}', ']', ',', '#', '?':
		return "", errors.New("值用了 YAML 的特殊写法（锚点、别名或流式集合），改不动")
	}
	if strings.Contains(v, ": ") || strings.Contains(v, " #") {
		return "", errors.New("值里带映射或注释，改不动")
	}
	return v, nil
}

// unquoteDSHDoubleQuoted 还原双引号标量里的转义。
func unquoteDSHDoubleQuoted(in string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(in); i++ {
		c := in[i]
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(in) {
			return "", errors.New("转义符后面没有内容")
		}
		switch in[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		default:
			return "", fmt.Errorf("不认识的转义 \\%c", in[i])
		}
	}
	return b.String(), nil
}

// dshYAMLQuote 把值写成双引号标量。
//
// 必须加引号：未加引号的 &、*、# 等字符会让 DSH 拒绝整个文件。
func dshYAMLQuote(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", errors.New("凭据的值是空的")
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(value); i++ {
		switch c := value[i]; c {
		case '"':
			b.WriteString("\\\"")
		case '\\':
			b.WriteString("\\\\")
		case '\n':
			b.WriteString("\\n")
		case '\t':
			b.WriteString("\\t")
		case '\r':
			b.WriteString("\\r")
		default:
			if c < 0x20 {
				return "", errors.New("凭据的值里有控制字符，写不进去")
			}
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String(), nil
}

// withRef 返回把 refs 段里某个引用名设成 value 之后的整份文件内容。
//
// 除了那一行，文件里的其它内容逐字保留：records（DSH 自己的登录记录）与
// 其它引用名都不能动。
func (d *dshCredentialDoc) withRef(name, value string) ([]byte, error) {
	quoted, err := dshYAMLQuote(value)
	if err != nil {
		return nil, err
	}
	lines := make([]string, len(d.lines))
	copy(lines, d.lines)
	if idx, ok := d.refLines[name]; ok {
		indent := lines[idx][:len(lines[idx])-len(strings.TrimLeft(lines[idx], " "))]
		lines[idx] = indent + name + ": " + quoted
	} else if d.refsLine >= 0 {
		insertAt := d.refsEnd + 1
		if insertAt <= d.refsLine {
			insertAt = d.refsLine + 1
		}
		entry := d.refIndent + name + ": " + quoted
		out := make([]string, 0, len(lines)+1)
		out = append(out, lines[:insertAt]...)
		out = append(out, entry)
		out = append(out, lines[insertAt:]...)
		lines = out
	} else {
		// 文件里还没有 refs 段：整段追加。
		lines = append(lines, "refs:", d.refIndent+name+": "+quoted)
	}
	text := strings.Join(lines, "\n")
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return []byte(text), nil
}

// dshCredentialPlan 描述「这次要把凭据写成什么样」，只算不写。
type dshCredentialPlan struct {
	Path  string
	Name  string
	Value string
	// Existed：凭据文件现在存不存在。
	Existed bool
	// HadRef：文件里已经有这个引用名。
	HadRef bool
	// OldValue 是原来那个引用名的值（HadRef 时有效）。
	OldValue string
	// NewData 是写盘后的整份内容（Changed 时有效）。
	NewData []byte
	// Changed：需要写盘。
	Changed bool
	// Err：写不了的原因（形状不认识、找不到目录……）。
	Err error
}

// newDSHCredentialDoc 造一份空白的凭据文档（只有 version 一行）。
//
// DSH 只认 version: 1 的布局：新文件必须带上它，否则 DSH 自己都读不了。
func newDSHCredentialDoc() *dshCredentialDoc {
	return &dshCredentialDoc{
		lines: []string{"version: " + strconv.Itoa(dshCredentialDocVersion)},
		refs:  map[string]string{}, refLines: map[string]int{},
		refsLine: -1, refsEnd: -1, refIndent: "  ",
	}
}

// dshNextIndentDeeper 判断第 i 行之后的第一条非空行是不是缩进更深。
func dshNextIndentDeeper(lines []string, i int) bool {
	for j := i + 1; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) == "" {
			continue
		}
		return indentOf(lines[j]) > indentOf(lines[i])
	}
	return false
}

// planDSHCredential 算出凭据要怎么改（只读，不写）。
func planDSHCredential(path, name, value string) dshCredentialPlan {
	p := dshCredentialPlan{Path: path, Name: name, Value: value}
	if path == "" {
		p.Err = errors.New("找不到 DSH 的 home 目录")
		return p
	}
	if strings.TrimSpace(value) == "" {
		p.Err = errors.New("网关没有配置密钥，没有可写进凭据文件的内容")
		return p
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			p.Err = err
			return p
		}
	} else {
		p.Existed = true
	}
	var doc *dshCredentialDoc
	if p.Existed {
		doc, err = parseDSHCredentialDoc(data)
		if err != nil {
			p.Err = err
			return p
		}
	} else {
		doc = newDSHCredentialDoc()
	}
	if old, ok := doc.refs[name]; ok {
		p.HadRef = true
		p.OldValue = old
		if old == value {
			// 已经是这个值：不用动。
			return p
		}
	}
	p.NewData, p.Err = doc.withRef(name, value)
	if p.Err != nil {
		return p
	}
	p.Changed = true
	return p
}

// dshCredentialUpdate 是真正写盘之后的结果。
type dshCredentialUpdate struct {
	Existed  bool
	HadRef   bool
	OldValue string
	Written  bool
}

// ensureDSHCredential 把凭据写进 DSH 的凭据文件。
//
// 写之前取文件锁（与 DSH 自己写这个文件用同一个锁名），读完立刻改、
// 原子替换，写完再读一遍自检：形状不对或值没写进去就回滚。
func ensureDSHCredential(path, name, value string) (dshCredentialUpdate, error) {
	var upd dshCredentialUpdate
	if path == "" {
		return upd, errors.New("找不到 DSH 的 home 目录")
	}
	if strings.TrimSpace(value) == "" {
		return upd, errors.New("网关没有配置密钥，没有可写进凭据文件的内容")
	}
	unlock, err := lockDSHCredentials(path)
	if err != nil {
		return upd, err
	}
	defer unlock()

	data, readErr := os.ReadFile(path)
	if readErr != nil && !os.IsNotExist(readErr) {
		return upd, readErr
	}
	upd.Existed = readErr == nil
	var doc *dshCredentialDoc
	if upd.Existed {
		doc, err = parseDSHCredentialDoc(data)
		if err != nil {
			return upd, err
		}
	} else {
		doc = newDSHCredentialDoc()
	}
	if old, ok := doc.refs[name]; ok {
		upd.HadRef = true
		upd.OldValue = old
		if old == value {
			// 已经是这个值：不用改内容，但权限还是得收紧
			//（DSH 发现凭据文件对别人可读会拒绝启动）。
			if err := tightenDSHCredentialMode(path); err != nil {
				return upd, err
			}
			return upd, nil
		}
	}
	newData, err := doc.withRef(name, value)
	if err != nil {
		return upd, err
	}
	if err := replaceFile(path, newData, 0600); err != nil {
		return upd, err
	}
	// 自检：写完再读一遍，确认形状没坏、值写进去了。
	check, err := os.ReadFile(path)
	if err != nil {
		return upd, err
	}
	after, perr := parseDSHCredentialDoc(check)
	if perr != nil {
		_ = restoreDSHCredentials(path, data, upd.Existed)
		return upd, fmt.Errorf("写完后的凭据文件形状不对，已回滚: %w", perr)
	}
	if got, ok := after.refs[name]; !ok || got != value {
		_ = restoreDSHCredentials(path, data, upd.Existed)
		return upd, errors.New("写完后的凭据文件里没有这个凭据，已回滚")
	}
	upd.Written = true
	// DSH 发现凭据文件对别人可读会拒绝启动：写完顺手收紧到 0600。
	if err := tightenDSHCredentialMode(path); err != nil {
		return upd, err
	}
	return upd, nil
}

// tightenDSHCredentialMode 把凭据文件的权限收紧到只有本人能读。
//
// 只收紧不放宽：用户特意设成更严的权限（0400）不动。
// DSH 的凭据服务发现这个文件对别人可读会直接拒绝启动。
func tightenDSHCredentialMode(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	perm := info.Mode().Perm()
	if perm&0077 == 0 {
		return nil
	}
	return os.Chmod(path, perm&^0077)
}

// restoreDSHCredentials 把凭据文件恢复成写之前的样子。
func restoreDSHCredentials(path string, oldData []byte, existed bool) error {
	if !existed {
		return os.Remove(path)
	}
	return replaceFile(path, oldData, 0600)
}

// lockDSHCredentials 取 DSH 凭据文件的写锁。
//
// DSH 自己写这个文件时用同名锁（<文件>.lock），我们也用同一个：
// 两边同时读写时，后写的那份不会把先写的那份覆盖掉。
// 锁文件里记着持有者的进程号：持有者已经不在了就接管（DSH 也是这么做的）。
func lockDSHCredentials(path string) (func(), error) {
	lockPath := path + ".lock"
	deadline := time.Now().Add(2 * time.Second)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			_, _ = f.WriteString(strconv.Itoa(os.Getpid()) + "\n")
			_ = f.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		if !dshLockHolderAlive(lockPath) {
			// 持有者已经不在了：清掉残留的锁再来一次。
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("DSH 正在写凭据文件（%s 被锁着），稍后再试", lockPath)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// dshLockHolderAlive 判断锁的持有者进程是否还活着。
func dshLockHolderAlive(lockPath string) bool {
	if runtime.GOOS == "windows" {
		return true
	}
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

// ensureHarnessCredential 确保 DSH 的凭据文件里有这条凭据，返回一句要告诉用户的话。
//
// 补丁里只写凭据名，密钥必须落在 DSH 自己的凭据文件里：
// DSH 取不到它就会拒绝整条路由（请求根本发不出去）。
// 导出与应用两条路都要走这里——用户可能只点「仅导出文件」就把补丁拿走去用。
func (a *App) ensureHarnessCredential(exported []byte) string {
	if !dshExportUsesCredentialRef(exported) {
		return ""
	}
	value := strings.TrimSpace(a.cfg.APIKey)
	upd, err := ensureDSHCredential(dshCredentialsPath(), dshCredentialRefName, value)
	if err != nil {
		return "没能把凭据写进 DSH 的凭据文件（" + err.Error() + "）"
	}
	if !upd.Written {
		return ""
	}
	note := "已把网关密钥写进 DSH 的凭据文件（" + dshCredentialRefName + "）"
	if upd.HadRef && upd.OldValue != value {
		// 覆盖了原来那个值：这个名字别人也可能用，旧值要留一份。
		if sidecar := a.saveDSHCredentialBackup(upd.OldValue); sidecar != "" {
			note += "（原来的值已被覆盖，旧值存在 " + sidecar + "）"
		}
	}
	return note
}

// dshExportUsesCredentialRef 判断这份导出内容是不是用凭据引用（而不是明文请求头）。
func dshExportUsesCredentialRef(exported []byte) bool {
	return strings.Contains(string(exported), "apiKeyEnv:")
}

// dshCredentialBackupPath 是记录「被覆盖的旧凭据值」的那个小文件的路径。
//
// 放在应用自己的状态目录里（配置文件旁边），不进 harness 的备份目录：
// 那里面存的是整份文件，放进去就等于把用户全部的 DSH 密钥复制一份。
func (a *App) dshCredentialBackupPath() string {
	dir := filepath.Dir(a.cfgPath)
	if dir == "" || dir == "." {
		return ""
	}
	return filepath.Join(dir, "dsh-credential-backup.json")
}

// saveDSHCredentialBackup 把被覆盖的旧凭据值存一份下来。
//
// 只存这一条 ref 的旧值，不存整份 .credentials.yaml：
// 还原整份文件会把 DSH 自己的登录记录一起回滚，
// 备份一份就等于把用户全部的 DSH 密钥复制到别处。
func (a *App) saveDSHCredentialBackup(oldValue string) string {
	path := a.dshCredentialBackupPath()
	if path == "" || strings.TrimSpace(oldValue) == "" {
		return ""
	}
	raw, err := json.MarshalIndent(map[string]string{
		"ref":       dshCredentialRefName,
		"previous":  oldValue,
		"updatedAt": time.Now().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return ""
	}
	raw = append(raw, '\n')
	if err := replaceFile(path, raw, 0600); err != nil {
		return ""
	}
	return path
}
