package knowledge

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Rollback 用已有历史快照生成新版本，保留中间版本及其引用快照。
func Rollback(ctx context.Context, pool *pgxpool.Pool, id string, version int, description *string) (Result, error) {
	var result Result
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// 归档前先确认目标版本，锁定当前知识和目标快照直到事务结束。
		var changed bool
		err := tx.QueryRow(ctx, `
			SELECT k.content IS DISTINCT FROM v.content OR k.content_format IS DISTINCT FROM v.content_format
			FROM knowledge k JOIN knowledge_versions v ON v.knowledge_id = k.id
			WHERE k.id = $1 AND k.deleted_at IS NULL AND v.version = $2 AND v.version < k.version
			FOR UPDATE OF k FOR SHARE OF v`, id, version).Scan(&changed)
		if err != nil {
			return err
		}
		if err := archiveCurrent(ctx, tx, id, description); err != nil {
			return err
		}

		err = tx.QueryRow(ctx, `
			UPDATE knowledge k
			SET title = v.title, content = v.content, content_hash = v.content_hash,
			    content_format = v.content_format, category = v.category, metadata = v.metadata,
			    version = k.version + 1, updated_at = statement_timestamp()
			FROM knowledge_versions v
			WHERE k.id = $1 AND v.knowledge_id = k.id AND v.version = $2
			RETURNING k.id::text, k.version, k.updated_at`, id, version).
			Scan(&result.ID, &result.Version, &result.UpdatedAt)
		if err != nil {
			return err
		}

		// 按快照整体替换引用。空数组清空引用，缺失来源触发外键错误并回滚整个事务。
		if _, err := tx.Exec(ctx, "DELETE FROM knowledge_sources WHERE knowledge_id = $1", id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO knowledge_sources (knowledge_id, source_id, locator, note)
			SELECT v.knowledge_id, ref.source_id, ref.locator, ref.note
			FROM knowledge_versions v
			CROSS JOIN LATERAL jsonb_to_recordset(v.references_snapshot)
				AS ref(source_id uuid, locator text, note text)
			WHERE v.knowledge_id = $1 AND v.version = $2`, id, version)
		if err != nil {
			return err
		}
		if changed {
			_, err = tx.Exec(ctx, "DELETE FROM chunks WHERE knowledge_id = $1", id)
		}
		return err
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}
