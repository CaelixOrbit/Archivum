package document

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type IndexResult struct {
	ID           string     `json:"id"`
	Filename     string     `json:"filename"`
	StorageType  string     `json:"storage_type"`
	StoragePath  string     `json:"storage_path"`
	FileSize     int64      `json:"file_size"`
	FileHash     string     `json:"file_hash"`
	ExtractedAt  *time.Time `json:"extracted_at"`
	IndexChanged bool       `json:"-"`
}

// Index 只读外部文件。按路径登记或刷新，指定 ID 时可更换路径。
func Index(ctx context.Context, pool *pgxpool.Pool, id, path string, in Fields) (IndexResult, error) {
	var previousPath string
	if id != "" {
		err := pool.QueryRow(ctx, `
			SELECT storage_path FROM documents
			WHERE id = $1 AND storage_type = 'external' AND deleted_at IS NULL`, id).Scan(&previousPath)
		if err != nil {
			return IndexResult{}, err
		}
		if path == "" {
			path = previousPath
		}
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return IndexResult{}, fileError(err)
	}
	src, err := openRegular(path)
	if err != nil {
		return IndexResult{}, err
	}
	size, hash, err := readFile(src, nil)
	src.Close()
	if err != nil {
		return IndexResult{}, err
	}

	result := IndexResult{
		Filename: filepath.Base(path), StorageType: "external", StoragePath: path,
		FileSize: size, FileHash: hash,
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// 文件信息与解析结果在同一事务中更新，读盘期间不占用连接或行锁。
		const returning = `
			RETURNING id::text, extracted_at, OLD.file_hash IS NOT NULL AND OLD.file_hash <> NEW.file_hash`
		var row pgx.Row
		if id == "" {
			row = tx.QueryRow(ctx, `
				INSERT INTO documents (filename, file_type, storage_type, storage_path, file_size, file_hash)
				VALUES ($1, $2, 'external', $3, $4, $5)
				ON CONFLICT (storage_path) DO UPDATE
				SET file_size = EXCLUDED.file_size, file_hash = EXCLUDED.file_hash
				WHERE documents.storage_type = 'external' AND documents.deleted_at IS NULL`+returning,
				result.Filename, fileType(result.Filename), path, size, hash)
		} else {
			// 按 ID 刷新时校验原路径，避免覆盖读盘期间发生的路径变更。
			row = tx.QueryRow(ctx, `
				UPDATE documents
				SET filename = $1, file_type = $2, storage_path = $3, file_size = $4, file_hash = $5
				WHERE id = $6 AND storage_path = $7 AND storage_type = 'external' AND deleted_at IS NULL`+returning,
				result.Filename, fileType(result.Filename), path, size, hash, id, previousPath)
		}
		var hashChanged bool
		if err := row.Scan(&result.ID, &result.ExtractedAt, &hashChanged); err != nil {
			return err
		}
		if !hashChanged && in.Content == nil && in.Metadata == nil {
			return nil
		}
		updated, changed, err := updateFields(ctx, tx, result.ID, in, hashChanged && in.Content == nil)
		if err != nil {
			return err
		}
		result.ExtractedAt = updated.ExtractedAt
		result.IndexChanged = changed && in.Content != nil && strings.TrimSpace(*in.Content) != ""
		return nil
	})
	if err != nil {
		return IndexResult{}, err
	}
	return result, nil
}
