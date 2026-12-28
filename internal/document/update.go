package document

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Update 只更新数据库中的解析结果和元数据，不访问磁盘文件。
func Update(ctx context.Context, pool *pgxpool.Pool, id string, in Fields) (Result, error) {
	var result Result
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var err error
		result, _, err = updateFields(ctx, tx, id, in, false)
		return err
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

// updateFields 仅在正文或格式变化时使分块失效。外部文件内容变化且未提交正文时清空旧解析结果。
func updateFields(ctx context.Context, tx pgx.Tx, id string, in Fields, clearContent bool) (Result, bool, error) {
	var result Result
	if in.Content == nil && !clearContent {
		err := tx.QueryRow(ctx, `
			UPDATE documents SET metadata = $2
			WHERE id = $1 AND deleted_at IS NULL
			RETURNING id::text, filename, file_hash, extracted_at`, id, in.Metadata).
			Scan(&result.ID, &result.Filename, &result.FileHash, &result.ExtractedAt)
		return result, false, err
	}

	var changed bool
	err := tx.QueryRow(ctx, `
		UPDATE documents
		SET content = $2, content_format = $3, extracted_at = $4,
		    metadata = COALESCE($5, metadata)
		WHERE id = $1 AND deleted_at IS NULL
		RETURNING id::text, filename, file_hash, extracted_at,
		          OLD.content IS DISTINCT FROM NEW.content OR OLD.content_format IS DISTINCT FROM NEW.content_format`,
		id, in.Content, in.ContentFormat, in.ExtractedAt, in.Metadata).
		Scan(&result.ID, &result.Filename, &result.FileHash, &result.ExtractedAt, &changed)
	if err == nil && (changed || clearContent) {
		_, err = tx.Exec(ctx, "DELETE FROM chunks WHERE document_id = $1", id)
	}
	return result, changed, err
}
