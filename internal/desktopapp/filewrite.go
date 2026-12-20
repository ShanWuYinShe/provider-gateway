package desktopapp

import (
	"fmt"
	"os"
	"path/filepath"
)

// renameFile 便于测试替换失败时的回退路径。
var renameFile = os.Rename

// replaceFile 把 data 写入 path：优先在目标目录创建唯一临时文件并原子替换；
// 替换失败时退回直接打开目标文件截断覆盖写入。Windows 上编辑器（如 Zed）常以
// 共享读/写但不共享删除的方式占用文件，MoveFileEx 会返回 Access is denied，
// 而原地覆盖可以成功（同时保留原文件 ACL）。
func replaceFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()
	defer os.Remove(tmpName)
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err := renameFile(tmpName, path); err == nil {
		return nil
	} else if writeErr := overwriteFile(path, data, perm); writeErr != nil {
		return fmt.Errorf("replace %s: %w; direct overwrite failed: %v", path, err, writeErr)
	}
	return nil
}

func overwriteFile(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
