package document

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrForbidden = errors.New("只能导入有权读取的本地普通文件")
	ErrNotFound  = errors.New("导入文件不存在")
)

// openSource 在打开前排除目录和特殊文件，并在读取前核对实际打开的文件。
func openSource(path string) (*os.File, error) {
	if path == "" || strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") || strings.Contains(path, "://") {
		return nil, ErrForbidden
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, ErrForbidden
	}
	root := filepath.VolumeName(abs) + string(filepath.Separator)
	rel := strings.TrimPrefix(abs, root)
	if !filepath.IsLocal(rel) {
		return nil, ErrForbidden
	}
	if err := checkVolume(root); err != nil {
		return nil, err
	}

	volume, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer volume.Close()
	info, err := volume.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrForbidden
	}
	file, err := volume.Open(rel)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		file.Close()
		return nil, ErrForbidden
	}
	return file, nil
}

func fileType(filename string) string {
	ext := filepath.Ext(filename)
	if len(ext) <= 1 || ext == filename {
		return "unknown"
	}
	return strings.ToLower(ext[1:])
}

// writeCopy 在一次流式复制中计算文件大小和哈希，成功关闭后再登记。
func writeCopy(dst, src *os.File) (int64, string, error) {
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(dst, hash), src)
	if err == nil {
		err = dst.Sync()
	}
	if err == nil {
		err = dst.Chmod(0400)
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	return size, hex.EncodeToString(hash.Sum(nil)), err
}

// Windows 上需先解除副本的只读属性才能删除。
func removeCopy(path string) error {
	if err := os.Remove(path); !errors.Is(err, os.ErrPermission) {
		return err
	}
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	return os.Remove(path)
}
