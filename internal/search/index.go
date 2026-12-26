package search

import (
	"context"
	"errors"
	"fmt"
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
	ID         string
	Content    string
	Ready      bool
	Start, End int
}

type article struct {
	origin
	id, text, format string
	parts            []part
}

// 先取 ID 并释放连接，再逐篇读取正文。已知维度后只选择缺分块或缺向量的记录。
func (s *Service) pending(ctx context.Context, src origin, table string) ([]string, error) {
	sql := "SELECT p.id::text FROM " + src.table + " p WHERE " + activeText
	if table != "" {
		sql += fmt.Sprintf(` AND (
			NOT EXISTS (SELECT 1 FROM chunks c WHERE c.%[1]s = p.id)
			OR EXISTS (SELECT 1 FROM chunks c LEFT JOIN %[2]s e ON e.chunk_id = c.id
			           WHERE c.%[1]s = p.id AND e.chunk_id IS NULL)
		)`, src.column, table)
	}
	rows, err := s.pool.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *Service) load(ctx context.Context, a *article, table string) error {
	join, ready := "", "false"
	if table != "" {
		join = " LEFT JOIN " + table + " e ON e.chunk_id = c.id"
		ready = "e.chunk_id IS NOT NULL"
	}
	err := s.pool.QueryRow(ctx, fmt.Sprintf(`
		SELECT p.content, p.content_format, COALESCE((
			SELECT jsonb_agg(jsonb_build_object('id', c.id, 'content', c.content, 'ready', %s)
			                 ORDER BY c.chunk_index)
			FROM chunks c %s WHERE c.%s = p.id
		), '[]'::jsonb)
		FROM %s p WHERE p.id = $1 AND `+activeText, ready, join, a.column, a.table), a.id).
		Scan(&a.text, &a.format, &a.parts)
	if err != nil {
		return err
	}
	if len(a.parts) == 0 {
		for _, c := range chunk.Split(a.text) {
			a.parts = append(a.parts, part{Content: c.Content, Start: c.Start, End: c.End})
		}
	} else {
		missing := a.parts[:0]
		for _, p := range a.parts {
			if !p.Ready {
				missing = append(missing, p)
			}
		}
		a.parts = missing
	}
	return nil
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
		ids, err := s.pending(ctx, src, existing)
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
				continue
			}
			texts := make([]string, len(a.parts))
			for i, c := range a.parts {
				texts[i] = c.Content
			}
			// 模型调用期间不占用数据库连接或行锁。
			vectors, err := s.client.Embed(ctx, texts)
			if errors.Is(err, embedding.ErrInputRejected) {
				// 单篇被拒绝时继续后面的知识和文件，服务不可用时则终止本轮。
				incomplete = errRejected
				continue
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
			if err := s.store(ctx, a, table, vectors); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					if force {
						incomplete = errChanged
					} else {
						s.Notify()
					}
					continue
				}
				return err
			}
		}
	}
	return incomplete
}

// store 重新锁定并核对正文。旧分块已失效时整篇放弃，避免串用其他版本的向量。
func (s *Service) store(ctx context.Context, a article, table string, vectors [][]float32) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT 1 FROM `+a.table+`
			WHERE id = $1 AND deleted_at IS NULL AND content = $2 AND content_format = $3
			FOR UPDATE`, a.id, a.text, a.format).Scan(nil)
		if err != nil {
			return err
		}
		for i, p := range a.parts {
			if p.ID == "" {
				err = tx.QueryRow(ctx, `
					INSERT INTO chunks (`+a.column+`, chunk_index, content, location)
					VALUES ($1, $2, $3, jsonb_build_object('start', $4::int, 'end', $5::int))
					ON CONFLICT DO NOTHING RETURNING id::text`,
					a.id, i, p.Content, p.Start, p.End).Scan(&p.ID)
				if err != nil {
					return err
				}
			}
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
