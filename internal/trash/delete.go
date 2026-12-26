// Package trash 管理知识、记录、文件和来源的回收站状态。
package trash

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrInvalidType = errors.New("不支持该数据类型")

type Target struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type DeleteResult struct {
	Target
	DeletedAt time.Time `json:"deleted_at"`
}

// 表名固定。statement_timestamp() 在同一条语句中返回相同时间。
var deleteSQL = map[string]string{
	"knowledge": `UPDATE knowledge SET deleted_at = statement_timestamp(), updated_at = statement_timestamp()
		WHERE id = $1 AND deleted_at IS NULL RETURNING id::text, deleted_at`,
	"record": `UPDATE records SET deleted_at = statement_timestamp(), updated_at = statement_timestamp()
		WHERE id = $1 AND deleted_at IS NULL RETURNING id::text, deleted_at`,
	"document": `UPDATE documents SET deleted_at = statement_timestamp()
		WHERE id = $1 AND deleted_at IS NULL RETURNING id::text, deleted_at`,
	"source": `UPDATE sources SET deleted_at = statement_timestamp()
		WHERE id = $1 AND deleted_at IS NULL RETURNING id::text, deleted_at`,
}

// Delete 仅标记未删除的数据，保留原件、版本、引用和分块。
func Delete(ctx context.Context, pool *pgxpool.Pool, target Target) (DeleteResult, error) {
	query, ok := deleteSQL[target.Type]
	if !ok {
		return DeleteResult{}, ErrInvalidType
	}
	result := DeleteResult{Target: target}
	err := pool.QueryRow(ctx, query, target.ID).Scan(&result.ID, &result.DeletedAt)
	return result, err
}
