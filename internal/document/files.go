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
