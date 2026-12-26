package source

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrInvalidReference = errors.New("引用操作或引用方类型无效，只有 link 可以提供 locator 和 note")

type ManageResult struct {
	Action     string `json:"action"`
	SourceID   string `json:"source_id"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
}

type ManageInput struct {
	Action     string
	SourceID   string
	TargetType string
	TargetID   string
	Locator    *string
	Note       *string
}

// 表名和外键列只从固定语句中选择，所有调用方数据均通过参数传入。
var referenceSQL = map[string]struct{ lock, link, unlink string }{
	"knowledge": {
		lock: `SELECT s.id::text, k.id::text FROM sources s CROSS JOIN knowledge k
		       WHERE s.id = $1 AND k.id = $2 AND s.deleted_at IS NULL AND k.deleted_at IS NULL FOR SHARE`,
		link: `INSERT INTO knowledge_sources (source_id, knowledge_id, locator, note)
		       VALUES ($1, $2, $3, $4)
		       ON CONFLICT (knowledge_id, source_id)
		       DO UPDATE SET locator = EXCLUDED.locator, note = EXCLUDED.note`,
		unlink: `DELETE FROM knowledge_sources WHERE source_id = $1 AND knowledge_id = $2`,
	},
	"record": {
		lock: `SELECT s.id::text, r.id::text FROM sources s CROSS JOIN records r
		       WHERE s.id = $1 AND r.id = $2 AND s.deleted_at IS NULL AND r.deleted_at IS NULL FOR SHARE`,
		link: `INSERT INTO record_sources (source_id, record_id, locator, note)
		       VALUES ($1, $2, $3, $4)
		       ON CONFLICT (record_id, source_id)
		       DO UPDATE SET locator = EXCLUDED.locator, note = EXCLUDED.note`,
		unlink: `DELETE FROM record_sources WHERE source_id = $1 AND record_id = $2`,
	},
}

// Manage 仅维护指定引用。link 整体覆盖位置和说明，未提供的字段写入 NULL。
func Manage(ctx context.Context, pool *pgxpool.Pool, in ManageInput) (ManageResult, error) {
	sql, ok := referenceSQL[in.TargetType]
	if !ok || (in.Action != "link" && in.Action != "unlink") {
		return ManageResult{}, ErrInvalidReference
	}
	if in.Action == "unlink" && (in.Locator != nil || in.Note != nil) {
		return ManageResult{}, ErrInvalidReference
	}

	result := ManageResult{Action: in.Action, TargetType: in.TargetType}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// 在事务结束前阻止任一端被并发删除或软删除。
		err := tx.QueryRow(ctx, sql.lock, in.SourceID, in.TargetID).Scan(&result.SourceID, &result.TargetID)
		if err != nil {
			return err
		}
		if in.Action == "link" {
			_, err = tx.Exec(ctx, sql.link, in.SourceID, in.TargetID, in.Locator, in.Note)
			return err
		}
		tag, err := tx.Exec(ctx, sql.unlink, in.SourceID, in.TargetID)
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
