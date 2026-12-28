package search

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"archivum/internal/chunk"
	"archivum/internal/embedding"

	"github.com/jackc/pgx/v5"
)

// 与 strings.TrimSpace 使用同一组 Unicode 空白，纯空白正文无需分块。
const activeText = "p.deleted_at IS NULL AND btrim(p.content, '\t\n\v\f\r \u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000') <> ''"

type origin struct {
	table  string
	column string
}

var knowledge = origin{"knowledge", "knowledge_id"}
var documents = origin{"documents", "document_id"}

type part struct {
	ID      string
	Content string
}

type article struct {
	origin
	id, text string
	parts    []part
}

// 先取 ID 并释放连接，再逐篇读取正文。条件只用内部表名和列名构造。
func (s *Service) pending(ctx context.Context, src origin, filter string) ([]string, error) {
	rows, err := s.pool.Query(ctx, "SELECT p.id::text FROM "+src.table+" p WHERE "+activeText+" AND "+filter)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// lock 核对分块或向量生成期间正文没有变化。
func (a article) lock(ctx context.Context, tx pgx.Tx) error {
	return tx.QueryRow(ctx, `SELECT 1 FROM `+a.table+`
		WHERE id = $1 AND deleted_at IS NULL AND content = $2
		FOR UPDATE`, a.id, a.text).Scan(nil)
}

func (s *Service) fillChunks(ctx context.Context) error {
	for _, src := range []origin{knowledge, documents} {
		missing := "NOT EXISTS (SELECT 1 FROM chunks c WHERE c." + src.column + " = p.id)"
		ids, err := s.pending(ctx, src, missing)
		if err != nil {
			return err
		}
		for _, id := range ids {
			a := article{origin: src, id: id}
			if err := s.split(ctx, a); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
	}
	return nil
}

// split 不等待模型。加锁后再次检查是否已有其他进程写入同一篇的分块。
func (s *Service) split(ctx context.Context, a article) error {
	err := s.pool.QueryRow(ctx, "SELECT content FROM "+a.table+" p WHERE id = $1 AND "+activeText,
		a.id).Scan(&a.text)
	if err != nil {
		return err
	}
	texts, err := chunk.Split(ctx, a.text)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := a.lock(ctx, tx); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO chunks (`+a.column+`, chunk_index, content)
			SELECT $1::uuid, (n - 1)::integer, body FROM unnest($2::text[]) WITH ORDINALITY AS t(body, n)
			WHERE NOT EXISTS (SELECT 1 FROM chunks WHERE `+a.column+` = $1)`, a.id, texts)
		return err
	})
}

// load 只读取已保存且需要补向量的分块。重建时 table 为空，读取全部分块。
func (s *Service) load(ctx context.Context, a *article, table string) error {
	join, filter := "", ""
	if table != "" {
		join = " LEFT JOIN " + table + " e ON e.chunk_id = c.id"
		filter = " AND e.chunk_id IS NULL"
	}
	return s.pool.QueryRow(ctx, fmt.Sprintf(`
		SELECT p.content, COALESCE((
			SELECT jsonb_agg(jsonb_build_object('id', c.id, 'content', c.content) ORDER BY c.chunk_index)
			FROM chunks c %s WHERE c.%s = p.id %s
		), '[]'::jsonb)
		FROM %s p WHERE p.id = $1 AND `+activeText, join, a.column, filter, a.table), a.id).
		Scan(&a.text, &a.parts)
}

func (s *Service) index(ctx context.Context, force bool) error {
	s.indexMu.Lock()
	defer s.indexMu.Unlock()

	var table, existing string
	dim := 0
	if !force {
		dim = int(s.dimension.Load())
		if dim == 0 {
			known, err := s.knownDimension(ctx)
			if err != nil {
				return err
			}
			dim = known
			s.dimension.CompareAndSwap(0, int32(dim))
		}
	}
	if dim > 0 {
		var err error
		table, err = s.vectorTable(ctx, dim, true)
		if err != nil {
			return err
		}
		existing = table
	}
	var incomplete error
	for _, src := range []origin{knowledge, documents} {
		filter := "EXISTS (SELECT 1 FROM chunks c WHERE c." + src.column + " = p.id)"
		if existing != "" {
			filter = fmt.Sprintf(`EXISTS (
				SELECT 1 FROM chunks c LEFT JOIN %s e ON e.chunk_id = c.id
				WHERE c.%s = p.id AND e.chunk_id IS NULL
			)`, existing, src.column)
		}
		ids, err := s.pending(ctx, src, filter)
		if err != nil {
			return err
		}
		for _, id := range ids {
			a := article{origin: src, id: id}
			if err := s.load(ctx, &a, existing); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					if force {
						incomplete = errChanged
					}
					continue
				}
				return err
			}
			if len(a.parts) == 0 {
				if force {
					incomplete = errChanged
				}
				continue
			}
			// 普通索引每次请求成功即提交。重建仍由 Embed 分批请求，整篇成功后再覆盖。
			size := s.client.BatchSize()
			if force {
				size = len(a.parts)
			}
			for parts := range slices.Chunk(a.parts, size) {
				texts := make([]string, len(parts))
				for i, c := range parts {
					texts[i] = c.Content
				}
				vectors, err := s.client.Embed(ctx, texts)
				if errors.Is(err, embedding.ErrInputRejected) {
					incomplete = errRejected
					break
				}
				if err != nil {
					return ErrUnavailable
				}
				actual := len(vectors[0])
				if dim > 0 && dim != actual {
					s.dimension.Store(int32(actual))
					return ErrUnavailable
				}
				if dim == 0 {
					dim = actual
					s.dimension.Store(int32(dim))
					table, err = s.vectorTable(ctx, dim, true)
					if err != nil {
						return err
					}
					if !force {
						existing = table
					}
				}
				err = s.store(ctx, a, table, parts, vectors)
				if errors.Is(err, pgx.ErrNoRows) {
					if force {
						incomplete = errChanged
					} else {
						s.Notify()
					}
					break
				}
				if err != nil {
					return err
				}
			}
		}
	}
	return incomplete
}

// store 每次写入前锁定并核对正文，分块失效时回滚本批。
func (s *Service) store(ctx context.Context, a article, table string, parts []part, vectors [][]float32) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := a.lock(ctx, tx); err != nil {
			return err
		}
		for i, p := range parts {
			tag, err := tx.Exec(ctx, `
				INSERT INTO `+table+` (chunk_id, embedding)
				SELECT id, $2::text::vector FROM chunks
				WHERE id = $1 AND `+a.column+` = $3 AND content = $4
				ON CONFLICT (chunk_id) DO UPDATE
				SET embedding = EXCLUDED.embedding, created_at = EXCLUDED.created_at`,
				p.ID, vectorText(vectors[i]), a.id, p.Content)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return pgx.ErrNoRows
			}
		}
		return nil
	})
}

func vectorText(v []float32) string {
	b := []byte{'['}
	for i, x := range v {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendFloat(b, float64(x), 'g', -1, 32)
	}
	return string(append(b, ']'))
}
