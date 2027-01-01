package desktopapp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"providergateway/internal/providers"
)

// 备份的目录与文件命名：用户在 Finder 里就能看懂，不用猜哪串数字是哪次。
//
//	~/.provider-gateway/backups/codex/2026-12-30_15-53-19/
//	  manifest.json                ← 这一份备份的清单（时间、用途、原文件路径）
//	  provider-gateway-models.json ← 原文件名，原样保留
//	  config.toml
//
// 旧版本用的是 ~/.provider-gateway/harness-backups/codex/20261230-075319.728371000/
// 加「0-」前缀的文件名：迁移一次就换成新名字（见 migrateLegacyBackupLayout）。
const (
	// backupDirName 是备份根目录名。
	backupDirName = "backups"
	// backupLegacyDirName 是旧版本的备份根目录名（迁移用）。
	backupLegacyDirName = "harness-backups"
	// backupTimeLayout 是备份目录名里的时间：本地时间，看得懂也能排序。
	backupTimeLayout = "2006-01-02_15-04-05"
	// backupLegacyTimeLayout 是旧版的目录名（UTC、纳秒、没有分隔符）。
	backupLegacyTimeLayout = "20060102-150405.000000000"
)

// backupLayoutMigrated 记下哪些状态目录已经迁移过备份布局。
var backupLayoutMigrated sync.Map

// harnessBackupRoot 返回某个 harness 的备份目录。
func harnessBackupRoot(harnessID string) string {
	return filepath.Join(providers.StateDir(), backupDirName, harnessID)
}

// sanitizeBackupFileName 把文件名收拾成能直接当备份文件名的样子。
//
// 保留中文等非 ASCII 字符（macOS 的文件系统支持），只去掉路径分隔符、
// 控制字符和开头的点（避免变成隐藏文件）。
func sanitizeBackupFileName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "file"
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '/' || r == '\\' || r < 0x20 || r == 0x7f:
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimLeft(b.String(), ".")
	if out == "" {
		return "file"
	}
	return out
}

// backupFileName 给备份文件起名：沿用原文件名；重名时才加序号（2-、3-…）。
func backupFileName(base string, used map[string]bool) string {
	name := sanitizeBackupFileName(base)
	if !used[name] {
		used[name] = true
		return name
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%d-%s", i, name)
		if !used[cand] {
			used[cand] = true
			return cand
		}
	}
}

// readBackupManifest 读一个备份目录里的清单。
func readBackupManifest(dir string) (harnessBackupManifest, error) {
	var m harnessBackupManifest
	raw, err := os.ReadFile(filepath.Join(dir, harnessBackupManifestName))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, err
	}
	return m, nil
}

// writeBackupManifest 把清单写回备份目录。
func writeBackupManifest(dir string, m harnessBackupManifest) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(filepath.Join(dir, harnessBackupManifestName), raw, 0600)
}

// migrateLegacyBackupLayout 把旧命名的备份目录换成新命名。
//
// 只在旧目录还在时动手：先搬根目录，再把每个备份子目录改成可读的时间名。
// 新旧并存时只搬新根目录里还没有的那个，绝不覆盖、绝不删除任何东西
// （备份删了就还原不回来了）。
func migrateLegacyBackupLayout() {
	base := providers.StateDir()
	// 迁移是幂等的，但没必要每次列备份都把每个清单都读一遍
	// （状态刷新约每 4 秒一次）：同一个状态目录只迁一次。
	if _, done := backupLayoutMigrated.Load(base); done {
		return
	}
	backupLayoutMigrated.Store(base, true)
	oldRoot := filepath.Join(base, backupLegacyDirName)
	newRoot := filepath.Join(base, backupDirName)
	if _, err := os.Stat(oldRoot); err != nil {
		// 没有旧根目录了：目录名可能已经迁过，但里面文件的旧名字还得统一，
		// 所以下面照常走一遍。
		migrateBackupFileNames(newRoot)
		return
	}
	if _, err := os.Stat(newRoot); os.IsNotExist(err) {
		if err := os.Rename(oldRoot, newRoot); err != nil {
			return
		}
	} else {
		entries, err := os.ReadDir(oldRoot)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			target := filepath.Join(newRoot, e.Name())
			if _, err := os.Stat(target); os.IsNotExist(err) {
				_ = os.Rename(filepath.Join(oldRoot, e.Name()), target)
			}
		}
	}
	// 旧根目录搬空了才删：里面还有东西就留着，不替用户做决定。
	if entries, err := os.ReadDir(oldRoot); err == nil && len(entries) == 0 {
		_ = os.Remove(oldRoot)
	}
	migrateBackupFileNames(newRoot)
}

// migrateBackupFileNames 把各个 harness 备份目录里的文件名统一成原文件名。
func migrateBackupFileNames(newRoot string) {
	for _, ex := range harnessExporters() {
		migrateLegacyBackupDirs(filepath.Join(newRoot, ex.id))
	}
}

// migrateLegacyBackupDirs 把一个 harness 目录里的旧式备份目录改成新命名。
func migrateLegacyBackupDirs(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		oldName := e.Name()
		dir := filepath.Join(root, oldName)
		manifest, err := readBackupManifest(dir)
		if err != nil {
			continue // 清单读不出来：不动它，免得弄丢
		}
		manifestChanged := false
		// 旧式命名（UTC、纳秒）换成可读的本地时间名。
		if _, parseErr := time.Parse(backupLegacyTimeLayout, oldName); parseErr == nil {
			newName := manifest.CreatedAt.Local().Format(backupTimeLayout)
			if newName != oldName {
				target := filepath.Join(root, newName)
				for i := 2; ; i++ {
					if _, err := os.Stat(target); os.IsNotExist(err) {
						break
					}
					target = filepath.Join(root, fmt.Sprintf("%s-%d", newName, i))
				}
				if err := os.Rename(dir, target); err != nil {
					continue
				}
				dir = target
				// 目录改名后清单里的 ID 也要跟着改：界面显示的 ID 与目录名得一致。
				manifest.ID = filepath.Base(target)
				manifestChanged = true
			}
		}
		// 目录里的文件也统一成原文件名（幂等：已经是新名字就原样跳过）。
		if migrateLegacyBackupFiles(dir, &manifest) {
			manifestChanged = true
		}
		// 清单改了就得写回去：目录名与清单里的 ID 必须一致。
		if manifestChanged {
			_ = writeBackupManifest(dir, manifest)
		}
	}
}

// migrateLegacyBackupFiles 把旧式「0-」前缀的备份文件名换成原文件名。
//
// 清单里记着原文件路径，据此还原出好认的名字；清单跟着一起更新，
// 还原时才能找到对应的文件。
func migrateLegacyBackupFiles(dir string, manifest *harnessBackupManifest) bool {
	used := map[string]bool{harnessBackupManifestName: true}
	changed := false
	for i := range manifest.Files {
		f := &manifest.Files[i]
		if !f.Existed || f.BackupName == "" {
			continue
		}
		want := backupFileName(filepath.Base(f.OriginalPath), used)
		if want == f.BackupName {
			continue
		}
		from := filepath.Join(dir, f.BackupName)
		if _, err := os.Stat(from); err != nil {
			continue
		}
		if err := os.Rename(from, filepath.Join(dir, want)); err != nil {
			continue
		}
		f.BackupName = want
		changed = true
	}
	return changed
}

// backupDirTimes 列出备份目录及其备份时间：清单里的时间优先，
// 清单读不出来就用目录自身的修改时间。
func backupDirTimes(root string) []backupDirEntry {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	out := make([]backupDirEntry, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		at := time.Time{}
		label := ""
		if m, err := readBackupManifest(dir); err == nil {
			at = m.CreatedAt
			label = m.Label
		}
		if at.IsZero() {
			if info, err := e.Info(); err == nil {
				at = info.ModTime()
			}
		}
		out = append(out, backupDirEntry{name: e.Name(), at: at, label: label})
	}
	return out
}

// backupDirEntry 是一个备份目录及其时间。
type backupDirEntry struct {
	name string
	at   time.Time
	// label 是这次备份的来由（手动应用 / 自动同步 …）。
	label string
}

// sortBackupDirsByTime 从新到旧排备份目录。
func sortBackupDirsByTime(entries []backupDirEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if !entries[i].at.Equal(entries[j].at) {
			return entries[i].at.After(entries[j].at)
		}
		return entries[i].name > entries[j].name
	})
}

// findBackupDirByID 按清单里的 ID 找备份目录。
//
// 目录名改过之后（迁移旧命名），界面手里拿到的旧 ID 还能找到它。
func findBackupDirByID(root, id string) (string, bool) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		m, err := readBackupManifest(dir)
		if err != nil {
			continue
		}
		if m.ID == id {
			return dir, true
		}
	}
	return "", false
}
