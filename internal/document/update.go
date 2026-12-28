package document

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Update 只更新数据库中的解析结果和元数据，不访问归档文件。
func Update(ctx context.Context, pool *pgxpool.Pool, id string, in Fields) (Result, error) {
	var result Result
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// 单独替换元数据时由 UPDATE 锁行，不读取正文或触碰分块。
		if in.Content == nil {
			return tx.QueryRow(ctx, `
				UPDATE documents SET metadata = $2
				WHERE id = $1 AND deleted_at IS NULL
				RETURNING id::text, filename, file_hash, extracted_at`, id, in.Metadata).
				Scan(&result.ID, &result.Filename, &result.FileHash, &result.ExtractedAt)
		}

		var changed bool
		err := tx.QueryRow(ctx, `
			SELECT content IS DISTINCT FROM $2 OR content_format IS DISTINCT FROM $3
			FROM documents WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
			id, in.Content, in.ContentFormat).Scan(&changed)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			UPDATE documents
			SET content = $2, content_format = $3, extracted_at = $4,
			    metadata = COALESCE($5, metadata)
			WHERE id = $1
			RETURNING id::text, filename, file_hash, extracted_at`,
			id, in.Content, in.ContentFormat, in.ExtractedAt, in.Metadata).
			Scan(&result.ID, &result.Filename, &result.FileHash, &result.ExtractedAt)
		if err != nil {
			return err
		}
		if changed {
			_, err = tx.Exec(ctx, "DELETE FROM chunks WHERE document_id = $1", id)
		}
		return err
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}
