package document

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
)

func extension(filename string) string {
	ext := filepath.Ext(filename)
	if len(ext) <= 1 || ext == filename {
		return ""
	}
	return ext
}

func fileType(filename string) string {
	ext := extension(filename)
	if ext == "" {
		return "unknown"
	}
	return strings.ToLower(ext[1:])
}

// Go 支持 Windows 长路径，但链接附件的程序可能仍受 MAX_PATH（含终止符）限制。
func tooLongForWindows(path string) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	if !filepath.IsAbs(path) {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
	}
	return len(utf16.Encode([]rune(path))) >= 260 || len(utf16.Encode([]rune(filepath.Base(path)))) > 255
}

func fileError(err error) error {
	// Windows 的 ERROR_FILENAME_EXCED_RANGE 为 206。
	if errors.Is(err, syscall.ENAMETOOLONG) || runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(206)) {
		return ErrPathTooLong
	}
	return err
}

// writeCopy 在一次流式复制中计算归档文件的大小和哈希，成功关闭后再登记。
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

// Windows 上需先解除归档文件的只读属性才能删除。
func removeCopy(path string) error {
	if err := os.Remove(path); !errors.Is(err, os.ErrPermission) {
		return err
	}
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	return os.Remove(path)
}
