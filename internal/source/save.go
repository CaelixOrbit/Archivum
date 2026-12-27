// Package source 管理知识的来源信息。
package source

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Input struct {
	ID          *string
	SourceType  *string
	Title       *string
	URL         *string
	PublishedAt *time.Time
	AccessedAt  *time.Time
	Metadata    json.RawMessage
}

type Result struct {
	ID string `json:"id"`
}

// Save 新建来源或更新指定来源的部分字段，返回保存后的来源 ID。
func Save(ctx context.Context, pool *pgxpool.Pool, in Input) (Result, error) {
	var result Result
	if in.ID == nil {
		err := pool.QueryRow(ctx, `
			INSERT INTO sources (source_type, title, url, published_at, accessed_at, metadata)
			VALUES ($1, $2, $3, $4, $5, COALESCE($6, '{}'::jsonb))
			RETURNING id::text`,
			in.SourceType, in.Title, in.URL, in.PublishedAt, in.AccessedAt, in.Metadata).
			Scan(&result.ID)
		return result, err
	}

	err := pool.QueryRow(ctx, `
		UPDATE sources
		SET source_type = COALESCE($2, source_type),
		    title = COALESCE($3, title),
		    url = COALESCE($4, url),
		    published_at = COALESCE($5, published_at),
		    accessed_at = COALESCE($6, accessed_at),
		    metadata = COALESCE($7, metadata)
		WHERE id = $1 AND deleted_at IS NULL
		RETURNING id::text`,
		*in.ID, in.SourceType, in.Title, in.URL, in.PublishedAt, in.AccessedAt, in.Metadata).
		Scan(&result.ID)
	return result, err
}
