// Package document 归档原件及其解析正文。
package document

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound      = errors.New("导入文件不存在")
	ErrNotRegular    = errors.New("只能导入普通文件")
	ErrCommitUnknown = errors.New("无法确认文件登记结果，已保留归档副本，请核对后再试")
	ErrCleanup       = errors.New("文件登记失败，归档副本未能清理")
)

// Fields 是归档和更新时可提交的解析结果及元数据。
type Fields struct {
	Content       *string
	ContentFormat *string
	ExtractedAt   *time.Time
	Metadata      json.RawMessage
}

type Result struct {
	ID          string     `json:"id"`
	Filename    string     `json:"filename"`
	FileHash    string     `json:"file_hash"`
	ExtractedAt *time.Time `json:"extracted_at"`
}

// Import 复制原件并登记文件信息，每次调用都分配独立副本。
func Import(ctx context.Context, pool *pgxpool.Pool, storageRoot, importPath string, in Fields) (result Result, err error) {
	src, err := os.Open(importPath)
	if errors.Is(err, os.ErrNotExist) {
		return Result{}, ErrNotFound
	}
	if err != nil {
		return Result{}, err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return Result{}, err
	}
	if !info.Mode().IsRegular() {
		return Result{}, ErrNotRegular
	}

	if err := os.MkdirAll(storageRoot, 0700); err != nil {
		return Result{}, err
	}
	// 排他创建服务分配的唯一文件，原始文件名只写入数据库。
	dst, err := os.CreateTemp(storageRoot, "doc-*")
	if err != nil {
		return Result{}, err
	}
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
	name := filepath.Base(importPath)
	err = tx.QueryRow(ctx, `
		INSERT INTO documents (filename, file_type, storage_path, file_size, file_hash,
		                       content, content_format, extracted_at, metadata)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, COALESCE($9, '{}'::jsonb))
		RETURNING id::text, filename, file_hash, extracted_at`,
		name, fileType(name), filepath.Base(dst.Name()), size, hash,
		in.Content, in.ContentFormat, in.ExtractedAt, in.Metadata).
		Scan(&result.ID, &result.Filename, &result.FileHash, &result.ExtractedAt)
	if err != nil {
		return Result{}, err
	}

	// COMMIT 期间若连接中断，数据库可能已提交，不能误删已经登记的原件。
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
