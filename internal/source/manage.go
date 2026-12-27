package source

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrKnowledgeSource = errors.New("操作须为 link 或 unlink，仅 link 可提供 locator 和 note")
	ErrSourceDocument  = errors.New("操作须为 link 或 unlink，仅 link 可提供 note")
)

type KnowledgeSource struct {
	Action      string `json:"action"`
	KnowledgeID string `json:"knowledge_id"`
	SourceID    string `json:"source_id"`
}

type SourceDocument struct {
	Action     string `json:"action"`
	SourceID   string `json:"source_id"`
	DocumentID string `json:"document_id"`
}

// ManageKnowledgeSource 维护指定知识引用。link 整体覆盖原文位置和说明。
func ManageKnowledgeSource(ctx context.Context, pool *pgxpool.Pool, ref KnowledgeSource, locator, note *string) (KnowledgeSource, error) {
	if ref.Action != "link" && (ref.Action != "unlink" || locator != nil || note != nil) {
		return KnowledgeSource{}, ErrKnowledgeSource
	}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// 共享锁阻止任一端在本次写入完成前被删除或软删除。
		err := tx.QueryRow(ctx, `
			SELECT k.id::text, s.id::text FROM knowledge k CROSS JOIN sources s
			WHERE k.id = $1 AND s.id = $2 AND k.deleted_at IS NULL AND s.deleted_at IS NULL
			FOR SHARE`, ref.KnowledgeID, ref.SourceID).Scan(&ref.KnowledgeID, &ref.SourceID)
		if err != nil {
			return err
		}
		if ref.Action == "unlink" {
			return unlink(ctx, tx, "DELETE FROM knowledge_sources WHERE knowledge_id = $1 AND source_id = $2",
				ref.KnowledgeID, ref.SourceID)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO knowledge_sources (knowledge_id, source_id, locator, note)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (knowledge_id, source_id)
			DO UPDATE SET locator = EXCLUDED.locator, note = EXCLUDED.note`,
			ref.KnowledgeID, ref.SourceID, locator, note)
		return err
	})
	return ref, err
}

// ManageSourceDocument 维护来源与归档文件的关联。link 覆盖说明，省略时清空。
func ManageSourceDocument(ctx context.Context, pool *pgxpool.Pool, ref SourceDocument, note *string) (SourceDocument, error) {
	if ref.Action != "link" && (ref.Action != "unlink" || note != nil) {
		return SourceDocument{}, ErrSourceDocument
	}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT s.id::text, d.id::text FROM sources s CROSS JOIN documents d
			WHERE s.id = $1 AND d.id = $2 AND s.deleted_at IS NULL AND d.deleted_at IS NULL
			FOR SHARE`, ref.SourceID, ref.DocumentID).Scan(&ref.SourceID, &ref.DocumentID)
		if err != nil {
			return err
		}
		if ref.Action == "unlink" {
			return unlink(ctx, tx, "DELETE FROM source_documents WHERE source_id = $1 AND document_id = $2",
				ref.SourceID, ref.DocumentID)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO source_documents (source_id, document_id, note)
			VALUES ($1, $2, $3)
			ON CONFLICT (source_id, document_id)
			DO UPDATE SET note = EXCLUDED.note`,
			ref.SourceID, ref.DocumentID, note)
		return err
	})
	return ref, err
}

func unlink(ctx context.Context, tx pgx.Tx, query, firstID, secondID string) error {
	tag, err := tx.Exec(ctx, query, firstID, secondID)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}
