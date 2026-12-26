// Package source 管理知识和结构化记录的来源信息。
package source

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Input struct {
	ID         *string
	SourceType *string
	Title      *string
	URL        *string
	DocumentID *string
	// DocumentID 为 nil 时，只有显式传入 null 才解除关联。
	ClearDocument bool
	PublishedAt   *time.Time
	AccessedAt    *time.Time
	Metadata      json.RawMessage
}

type Result struct {
	ID string `json:"id"`
}

// Save 新建来源或更新指定来源的部分字段，返回保存后的来源 ID。
func Save(ctx context.Context, pool *pgxpool.Pool, in Input) (Result, error) {
	var result Result
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if in.DocumentID != nil {
			// 共享行锁允许其他来源同时引用，但在本次写入完成前阻止文件被软删除。
			err := tx.QueryRow(ctx, `
				SELECT 1 FROM documents WHERE id = $1 AND deleted_at IS NULL FOR SHARE`,
				*in.DocumentID).Scan(nil)
			if err != nil {
				return err
			}
		}

		if in.ID == nil {
			return tx.QueryRow(ctx, `
				INSERT INTO sources (source_type, title, url, document_id, published_at, accessed_at, metadata)
				VALUES ($1, $2, $3, $4, $5, $6, COALESCE($7, '{}'::jsonb))
				RETURNING id::text`,
				in.SourceType, in.Title, in.URL, in.DocumentID, in.PublishedAt, in.AccessedAt, in.Metadata).
				Scan(&result.ID)
		}

		return tx.QueryRow(ctx, `
			UPDATE sources
			SET source_type = COALESCE($2, source_type),
			    title = COALESCE($3, title),
			    url = COALESCE($4, url),
			    document_id = CASE WHEN $5 THEN NULL ELSE COALESCE($6, document_id) END,
			    published_at = COALESCE($7, published_at),
			    accessed_at = COALESCE($8, accessed_at),
			    metadata = COALESCE($9, metadata)
			WHERE id = $1 AND deleted_at IS NULL
			RETURNING id::text`,
			*in.ID, in.SourceType, in.Title, in.URL, in.ClearDocument, in.DocumentID,
			in.PublishedAt, in.AccessedAt, in.Metadata).Scan(&result.ID)
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}
