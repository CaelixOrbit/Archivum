// Package document 管理归档文件及其解析正文。
package document

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound      = errors.New("原始文件不存在")
	ErrNotRegular    = errors.New("只能导入普通文件")
	ErrPathTooLong   = errors.New("文件名或路径过长，请改用更短的文件名或缩短目录路径后重试")
	ErrNameConflict  = errors.New("使用完整归档文件 ID 后仍重名，请改名后重试")
	ErrCommitUnknown = errors.New("无法确认登记结果，已保留归档文件，请核对后再试")
	ErrCleanup       = errors.New("登记失败，未能清理归档文件")
)

// Fields 是导入和更新时可提交的解析结果及元数据。
type Fields struct {
	Content       *string
	ContentFormat *string
	ExtractedAt   *time.Time
	Metadata      json.RawMessage
}

type Result struct {
	ID           string     `json:"id"`
	Filename     string     `json:"filename"`
	StoragePath  string     `json:"storage_path,omitempty"`
	AbsolutePath string     `json:"absolute_path,omitempty"`
	FileHash     string     `json:"file_hash"`
	ExtractedAt  *time.Time `json:"extracted_at"`
}

// Import 每次导入都将原始文件复制为独立的归档文件并登记相关信息。
func Import(ctx context.Context, pool *pgxpool.Pool, storageRoot, importPath string, in Fields) (result Result, err error) {
	if tooLongForWindows(importPath) {
		return Result{}, ErrPathTooLong
	}
	src, err := os.Open(importPath)
	if errors.Is(err, os.ErrNotExist) {
		return Result{}, ErrNotFound
	}
	if err != nil {
		return Result{}, fileError(err)
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return Result{}, err
	}
	if !info.Mode().IsRegular() {
		return Result{}, ErrNotRegular
	}

	root, err := filepath.Abs(storageRoot)
	if err != nil {
		return Result{}, fileError(err)
	}
	if tooLongForWindows(root) {
		return Result{}, ErrPathTooLong
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return Result{}, fileError(err)
	}
	// 先分配 documents.id，复制期间不占用数据库连接。
	if err := pool.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&result.ID); err != nil {
		return Result{}, err
	}
	name := filepath.Base(importPath)
	dst, err := createCopy(ctx, pool, root, name, result.ID)
	if err != nil {
		return Result{}, err
	}
	result.AbsolutePath = dst.Name()
	result.StoragePath = filepath.Base(dst.Name())
	keep := false
	defer func() {
		if !keep && removeCopy(dst.Name()) != nil {
			err = ErrCleanup
		}
	}()
	size, hash, err := writeCopy(dst, src)
	if err != nil {
		return Result{}, err
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `
		INSERT INTO documents (id, filename, file_type, storage_path, file_size, file_hash,
		                       content, content_format, extracted_at, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, COALESCE($10, '{}'::jsonb))
		RETURNING filename, file_hash, extracted_at`,
		result.ID, name, fileType(name), result.StoragePath, size, hash,
		in.Content, in.ContentFormat, in.ExtractedAt, in.Metadata).
		Scan(&result.Filename, &result.FileHash, &result.ExtractedAt)
	if err != nil {
		return Result{}, err
	}

	// COMMIT 期间若连接中断，数据库可能已提交，不能误删已经登记的归档文件。
	err = tx.Commit(ctx)
	if errors.Is(err, pgx.ErrTxCommitRollback) {
		return Result{}, err
	}
	keep = true
	if err != nil {
		return Result{}, ErrCommitUnknown
	}
	return result, nil
}

func createCopy(ctx context.Context, pool *pgxpool.Pool, root, name, id string) (*os.File, error) {
	ext := extension(name)
	stem := strings.TrimSuffix(name, ext)
	uuid := strings.ReplaceAll(id, "-", "")
	for n := 8; n <= len(uuid); n += 4 {
		filename := stem + "_" + uuid[:n] + ext
		path := filepath.Join(root, filename)
		if tooLongForWindows(path) {
			return nil, ErrPathTooLong
		}
		// 归档文件暂时缺失时也要保留已登记的路径，包括回收站中的记录。
		var used bool
		err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM documents WHERE storage_path = $1)", filename).Scan(&used)
		if err != nil {
			return nil, err
		}
		if used {
			continue
		}
		dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) || errors.Is(err, syscall.EISDIR) {
			continue
		}
		return dst, fileError(err)
	}
	return nil, ErrNameConflict
}
