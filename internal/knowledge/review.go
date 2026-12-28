package knowledge

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrVersionConflict = errors.New("知识版本已变化，请重新读取当前版本并由用户确认")

type ReviewResult struct {
	ID              string    `json:"id"`
	ReviewedVersion int       `json:"reviewed_version"`
	ReviewedAt      time.Time `json:"reviewed_at"`
}

// Review 锁定当前版本后确认审阅。重复确认同一版本沿用首次审阅时间。
func Review(ctx context.Context, pool *pgxpool.Pool, id string, version int) (ReviewResult, error) {
	var result ReviewResult
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var reviewedAt *time.Time
		err := tx.QueryRow(ctx, `
			SELECT id::text, version, CASE WHEN reviewed_version = version THEN reviewed_at END
			FROM knowledge WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).
			Scan(&result.ID, &result.ReviewedVersion, &reviewedAt)
		if err != nil {
			return err
		}
		if result.ReviewedVersion != version {
			return ErrVersionConflict
		}
		if reviewedAt != nil {
			result.ReviewedAt = *reviewedAt
			return nil
		}
		return tx.QueryRow(ctx, `
			UPDATE knowledge
			SET reviewed_version = version, reviewed_at = statement_timestamp()
			WHERE id = $1
			RETURNING reviewed_at`, id).Scan(&result.ReviewedAt)
	})
	return result, err
}
