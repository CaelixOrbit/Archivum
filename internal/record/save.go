// Package record 管理结构化记录。
package record

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Input struct {
	ID         *string
	Title      string
	RecordType string
	Data       json.RawMessage
	RecordedAt *time.Time
	Metadata   json.RawMessage
}

type Result struct {
	ID         string     `json:"id"`
	RecordedAt *time.Time `json:"recorded_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// Save 省略 ID 时新建，指定 ID 时仅更新未删除的记录。
// 更新时整体替换 data，省略的 recorded_at 和 metadata 保持原值。
func Save(ctx context.Context, pool *pgxpool.Pool, in Input) (Result, error) {
	var row pgx.Row
	if in.ID == nil {
		row = pool.QueryRow(ctx, `
			INSERT INTO records (title, record_type, data, recorded_at, metadata)
			VALUES ($1, $2, $3, $4, COALESCE($5, '{}'::jsonb))
			RETURNING id::text, recorded_at, updated_at`,
			in.Title, in.RecordType, in.Data, in.RecordedAt, in.Metadata)
	} else {
		row = pool.QueryRow(ctx, `
			UPDATE records
			SET title = $2, record_type = $3, data = $4,
			    recorded_at = COALESCE($5, recorded_at),
			    metadata = COALESCE($6, metadata),
			    updated_at = statement_timestamp()
			WHERE id = $1 AND deleted_at IS NULL
			RETURNING id::text, recorded_at, updated_at`,
			*in.ID, in.Title, in.RecordType, in.Data, in.RecordedAt, in.Metadata)
	}

	var result Result
	err := row.Scan(&result.ID, &result.RecordedAt, &result.UpdatedAt)
	return result, err
}
