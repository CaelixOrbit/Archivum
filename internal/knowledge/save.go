// Package knowledge 管理文本知识及其历史快照。
package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrInvalidInput = errors.New("新建时需提供标题、正文和分类，更新时需提供至少一个待修改字段")

// Input 中的 nil 表示省略，空字符串和空对象则是明确提交的新值。
type Input struct {
	ID                *string
	Title             *string
	Content           *string
	ContentFormat     *string
	Category          *string
	Metadata          json.RawMessage
	ChangeDescription *string
}

type Result struct {
	ID        string    `json:"id"`
	Version   int       `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Save 在省略 ID 时新建知识，指定 ID 时只更新已提供的字段。
func Save(ctx context.Context, pool *pgxpool.Pool, in Input) (Result, error) {
	var result Result
	var hash *string
	if in.Content != nil {
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(*in.Content)))
		hash = &digest
	}

	if in.ID == nil {
		if in.Title == nil || in.Content == nil || in.Category == nil {
			return Result{}, ErrInvalidInput
		}
		err := pool.QueryRow(ctx, `
			INSERT INTO knowledge (title, content, content_hash, content_format, category, metadata)
			VALUES ($1, $2, $3, COALESCE($4, 'markdown'), $5,
			        COALESCE($6, '{}'::jsonb) - 'missing_references')
			RETURNING id::text, version, updated_at`,
			in.Title, in.Content, hash, in.ContentFormat, in.Category, in.Metadata).
			Scan(&result.ID, &result.Version, &result.UpdatedAt)
		return result, err
	}

	if in.Title == nil && in.Content == nil && in.ContentFormat == nil && in.Category == nil && in.Metadata == nil {
		return Result{}, ErrInvalidInput
	}

	id := *in.ID
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// 锁住当前版本并比较正文与格式，避免只改标题或标签时清空分块。
		var invalidateChunks bool
		err := tx.QueryRow(ctx, `
			SELECT content IS DISTINCT FROM COALESCE($2, content)
			    OR content_format IS DISTINCT FROM COALESCE($3, content_format)
			FROM knowledge WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
			id, in.Content, in.ContentFormat).Scan(&invalidateChunks)
		if err != nil {
			return err
		}

		if err := archiveCurrent(ctx, tx, id, in.ChangeDescription); err != nil {
			return err
		}

		err = tx.QueryRow(ctx, `
			UPDATE knowledge
			SET title = COALESCE($2, title),
			    content = COALESCE($3, content),
			    content_hash = COALESCE($4, content_hash),
			    content_format = COALESCE($5, content_format),
			    category = COALESCE($6, category),
			    metadata = CASE
			        WHEN $7::jsonb IS NULL THEN metadata
			        WHEN metadata ? 'missing_references' THEN
			            jsonb_set($7, '{missing_references}', metadata->'missing_references')
			        ELSE $7 - 'missing_references'
			    END,
			    version = version + 1, updated_at = statement_timestamp()
			WHERE id = $1
			RETURNING id::text, version, updated_at`,
			id, in.Title, in.Content, hash, in.ContentFormat, in.Category, in.Metadata).
			Scan(&result.ID, &result.Version, &result.UpdatedAt)
		if err != nil {
			return err
		}

		if invalidateChunks {
			_, err = tx.Exec(ctx, "DELETE FROM chunks WHERE knowledge_id = $1", id)
		}
		return err
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

// archiveCurrent 在锁定知识行后归档当前版本，包含因来源软删除而暂时不可见的引用。
func archiveCurrent(ctx context.Context, tx pgx.Tx, id string, description *string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO knowledge_versions
			(knowledge_id, version, title, content, content_hash, content_format,
			 category, references_snapshot, metadata, modified_by, change_description)
		SELECT k.id, k.version, k.title, k.content, k.content_hash, k.content_format,
		       k.category, COALESCE((
		           SELECT jsonb_agg(jsonb_build_object(
		               'source_id', ks.source_id, 'locator', ks.locator, 'note', ks.note
		           ) ORDER BY ks.source_id)
		           FROM knowledge_sources ks WHERE ks.knowledge_id = k.id
		       ), '[]'::jsonb), k.metadata, 'agent', $2
		FROM knowledge k WHERE k.id = $1`, id, description)
	return err
}
