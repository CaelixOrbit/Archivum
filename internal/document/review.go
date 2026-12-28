package document

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrReviewConflict = errors.New("文件哈希或路径已变化，请核对原件，必要时刷新外部文件索引后重新确认")

type ReviewResult struct {
	ID           string    `json:"id"`
	ReviewedHash string    `json:"reviewed_hash"`
	ReviewedAt   time.Time `json:"reviewed_at"`
}

// Review 在事务外核验磁盘原件，写入前锁行并复核登记信息。
func Review(ctx context.Context, pool *pgxpool.Pool, storageRoot, id, hash string) (ReviewResult, error) {
	var result ReviewResult
	var kind, path, registered string
	err := pool.QueryRow(ctx, `
		SELECT storage_type, storage_path, file_hash FROM documents
		WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&kind, &path, &registered)
	if err != nil {
		return result, err
	}
	if hash != registered {
		return result, ErrReviewConflict
	}
	filename := path
	if kind == "archived" {
		filename = filepath.Join(storageRoot, path)
	}
	if err := verifyOriginal(filename, hash); err != nil {
		return result, err
	}

	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var samePath bool
		var reviewedAt *time.Time
		err := tx.QueryRow(ctx, `
			SELECT id::text, file_hash, storage_type = $2 AND storage_path = $3,
			       CASE WHEN reviewed_hash = file_hash THEN reviewed_at END
			FROM documents WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id, kind, path).
			Scan(&result.ID, &result.ReviewedHash, &samePath, &reviewedAt)
		if err != nil {
			return err
		}
		if !samePath || result.ReviewedHash != hash {
			return ErrReviewConflict
		}
		if reviewedAt != nil {
			result.ReviewedAt = *reviewedAt
			return nil
		}
		return tx.QueryRow(ctx, `
			UPDATE documents SET reviewed_hash = file_hash, reviewed_at = statement_timestamp()
			WHERE id = $1 RETURNING reviewed_at`, id).Scan(&result.ReviewedAt)
	})
	return result, err
}

func verifyOriginal(path, hash string) error {
	src, err := openRegular(path)
	if err != nil {
		return err
	}
	defer src.Close()
	before, err := src.Stat()
	if err != nil {
		return err
	}
	size, actual, err := readFile(src, nil)
	if err != nil {
		return err
	}
	// 外部程序可能在读取期间就地写入，或用新文件替换原路径。
	after, err := os.Stat(path)
	if err != nil {
		return err
	}
	if actual != hash || !os.SameFile(before, after) || size != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return ErrReviewConflict
	}
	return nil
}
