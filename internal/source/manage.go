package source

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrInvalidReference = errors.New("引用操作须为 link 或 unlink，只有 link 可以提供 locator 和 note")

type ManageResult struct {
	Action      string `json:"action"`
	SourceID    string `json:"source_id"`
	KnowledgeID string `json:"knowledge_id"`
}

type ManageInput struct {
	Action      string
	SourceID    string
	KnowledgeID string
	Locator     *string
	Note        *string
}

// Manage 仅维护指定引用。link 整体覆盖位置和说明，未提供的字段写入 NULL。
func Manage(ctx context.Context, pool *pgxpool.Pool, in ManageInput) (ManageResult, error) {
	if in.Action != "link" && in.Action != "unlink" {
		return ManageResult{}, ErrInvalidReference
	}
	if in.Action == "unlink" && (in.Locator != nil || in.Note != nil) {
		return ManageResult{}, ErrInvalidReference
	}

	result := ManageResult{Action: in.Action}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// 在事务结束前阻止任一端被并发删除或软删除。
		err := tx.QueryRow(ctx, `
			SELECT s.id::text, k.id::text FROM sources s CROSS JOIN knowledge k
			WHERE s.id = $1 AND k.id = $2 AND s.deleted_at IS NULL AND k.deleted_at IS NULL
			FOR SHARE`, in.SourceID, in.KnowledgeID).Scan(&result.SourceID, &result.KnowledgeID)
		if err != nil {
			return err
		}
		if in.Action == "link" {
			_, err = tx.Exec(ctx, `
				INSERT INTO knowledge_sources (source_id, knowledge_id, locator, note)
				VALUES ($1, $2, $3, $4)
				ON CONFLICT (knowledge_id, source_id)
				DO UPDATE SET locator = EXCLUDED.locator, note = EXCLUDED.note`,
				in.SourceID, in.KnowledgeID, in.Locator, in.Note)
			return err
		}
		tag, err := tx.Exec(ctx, `
			DELETE FROM knowledge_sources WHERE source_id = $1 AND knowledge_id = $2`,
			in.SourceID, in.KnowledgeID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return nil
	})
	if err != nil {
		return ManageResult{}, err
	}
	return result, nil
}
