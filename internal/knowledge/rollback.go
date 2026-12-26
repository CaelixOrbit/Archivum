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

		if _, err := tx.Exec(ctx, "DELETE FROM knowledge_sources WHERE knowledge_id = $1", id); err != nil {
			return err
		}

		// 快照中的引用排在历史缺失项之前，同一来源取第一项。
		// 仅锁住来源主键以防并发永久删除，已软删除的来源仍可恢复关联。
		err = tx.QueryRow(ctx, `
			WITH target AS (
				SELECT * FROM knowledge_versions WHERE knowledge_id = $1 AND version = $2
			), refs AS (
				SELECT DISTINCT ON (r.source_id) r.source_id, r.locator, r.note
				FROM target v
				CROSS JOIN LATERAL jsonb_array_elements(
					v.references_snapshot || COALESCE(v.metadata->'missing_references', '[]'::jsonb)
				) WITH ORDINALITY AS entry(item, seq)
				CROSS JOIN LATERAL jsonb_to_record(entry.item) AS r(source_id uuid, locator text, note text)
				ORDER BY r.source_id, entry.seq
			), restored AS (
				INSERT INTO knowledge_sources (knowledge_id, source_id, locator, note)
				SELECT $1, r.source_id, r.locator, r.note
				FROM refs r JOIN sources s ON s.id = r.source_id
				FOR KEY SHARE OF s
				RETURNING source_id
			), missing AS (
				SELECT jsonb_agg(to_jsonb(r) ORDER BY r.source_id) AS items
				FROM refs r LEFT JOIN restored a ON a.source_id = r.source_id
				WHERE a.source_id IS NULL
			)
			UPDATE knowledge k
			SET title = v.title, content = v.content, content_hash = v.content_hash,
			    content_format = v.content_format, category = v.category,
			    metadata = CASE WHEN m.items IS NULL THEN v.metadata - 'missing_references'
			                    ELSE jsonb_set(v.metadata, '{missing_references}', m.items) END,
			    version = k.version + 1, updated_at = statement_timestamp()
			FROM target v CROSS JOIN missing m
			WHERE k.id = v.knowledge_id
			RETURNING k.id::text, k.version, k.updated_at`, id, version).
			Scan(&result.ID, &result.Version, &result.UpdatedAt)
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
