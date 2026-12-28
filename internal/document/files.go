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
	"unicode/utf8"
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

func openRegular(path string) (*os.File, error) {
	src, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fileError(err)
	}
	info, err := src.Stat()
	if err != nil {
		src.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		src.Close()
		return nil, ErrNotRegular
	}
	return src, nil
}

var ErrInvalidContent = errors.New("解析正文须为不含 NUL 的 UTF-8 文本")

// ReadContent 只读解析正文，空文件对应空字符串。
func ReadContent(path string) (string, error) {
	src, err := openRegular(path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	var text strings.Builder
	if _, err := io.Copy(&text, src); err != nil {
		return "", err
	}
	content := text.String()
	if !utf8.ValidString(content) || strings.IndexByte(content, 0) >= 0 {
		return "", ErrInvalidContent
	}
	return content, nil
}

// readFile 流式计算文件大小和哈希，仅归档时同时写入副本。
func readFile(src, dst *os.File) (int64, string, error) {
	hash := sha256.New()
	var writer io.Writer = hash
	if dst != nil {
		writer = io.MultiWriter(dst, hash)
	}
	size, err := io.Copy(writer, src)
	return size, hex.EncodeToString(hash.Sum(nil)), err
}

// writeCopy 成功关闭归档文件后再登记。
func writeCopy(dst, src *os.File) (int64, string, error) {
	size, hash, err := readFile(src, dst)
	if err == nil {
		err = dst.Sync()
	}
	if err == nil {
		err = dst.Chmod(0400)
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	return size, hash, err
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
