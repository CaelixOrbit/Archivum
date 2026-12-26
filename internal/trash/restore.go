package trash

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type RestoreResult struct {
	Target
	DeletedAt *time.Time `json:"deleted_at"`
}

var restoreSQL = map[string]string{
	"knowledge": `UPDATE knowledge SET deleted_at = NULL, updated_at = statement_timestamp()
		WHERE id = $1 AND deleted_at IS NOT NULL RETURNING id::text, deleted_at`,
	"record": `UPDATE records SET deleted_at = NULL, updated_at = statement_timestamp()
		WHERE id = $1 AND deleted_at IS NOT NULL RETURNING id::text, deleted_at`,
	"document": `UPDATE documents SET deleted_at = NULL
		WHERE id = $1 AND deleted_at IS NOT NULL RETURNING id::text, deleted_at`,
	"source": `UPDATE sources SET deleted_at = NULL
		WHERE id = $1 AND deleted_at IS NOT NULL RETURNING id::text, deleted_at`,
}

// Restore 仅恢复回收站中的数据，不改动原件、版本、引用或分块。
func Restore(ctx context.Context, pool *pgxpool.Pool, target Target) (RestoreResult, error) {
	query, ok := restoreSQL[target.Type]
	if !ok {
		return RestoreResult{}, ErrInvalidType
	}
	result := RestoreResult{Target: target}
	err := pool.QueryRow(ctx, query, target.ID).Scan(&result.ID, &result.DeletedAt)
	return result, err
}
