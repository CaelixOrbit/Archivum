package search

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
)

var ErrNoTerms = errors.New("查询文本中没有有效关键词")

type KeywordResult struct {
	Terms []string `json:"terms"`
	Hits  []Hit    `json:"hits"`
}

// 只按空白划分用户关键词。词内的分词和规范化交给 PGroonga。
func keywordTerms(query string) []string {
	var terms []string
	seen := make(map[string]bool)
	for _, term := range strings.Fields(query) {
		if seen[term] {
			continue
		}
		for _, r := range term {
			if unicode.IsLetter(r) || unicode.IsNumber(r) {
				terms = append(terms, term)
				seen[term] = true
				break
			}
		}
	}
	return terms
}

// Keyword 在同一只读快照内检查全文索引、分块覆盖范围并检索，无需向量模型。
func (s *Service) Keyword(ctx context.Context, query, scope string, limit int) (KeywordResult, error) {
	terms := keywordTerms(query)
	if len(terms) == 0 {
		return KeywordResult{}, ErrNoTerms
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return KeywordResult{}, err
	}
	defer tx.Rollback(ctx)

	var ready bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_index i
			JOIN pg_class x ON x.oid = i.indexrelid
			JOIN pg_am am ON am.oid = x.relam
			JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
			WHERE i.indrelid = 'chunks'::regclass AND a.attname = 'content'
			  AND am.amname = 'pgroonga' AND i.indisvalid AND i.indisready AND i.indpred IS NULL
		) AND NOT EXISTS (
			SELECT 1 FROM (`+candidates(scope)+`) c WHERE c.id IS NULL
		)`).Scan(&ready)
	if err != nil {
		return KeywordResult{}, err
	}
	if !ready {
		s.Notify()
		return KeywordResult{}, ErrUnavailable
	}

	// 小表顺序扫描时 PGroonga 得分为零，仅在本次事务中优先走索引。
	if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
		return KeywordResult{}, err
	}
	// 各词单独加引号并转义，避免把 OR 等输入当作查询语法。空格表示 AND。
	// 先在全文索引扫描中取分，再过滤引用方，避免改用外键索引而失去得分。
	rows, err := tx.Query(ctx, `
		WITH matched AS MATERIALIZED (
			SELECT c.*, pgroonga_score(c.tableoid, c.ctid) AS score
			FROM chunks c
			WHERE c.content &@~ (
				SELECT string_agg(pgroonga_escape(term), ' ' ORDER BY seq)
				FROM unnest($1::text[]) WITH ORDINALITY AS q(term, seq)
			)
		)
		SELECT c.id::text, c.knowledge_id::text, c.document_id::text,
		       `+reviewColumns+`, c.content, c.location, c.score
		FROM matched c
		LEFT JOIN knowledge p ON p.id = c.knowledge_id AND p.deleted_at IS NULL
		WHERE ($2::text IN ('all', 'knowledge') AND p.id IS NOT NULL)
		   OR ($2 IN ('all', 'document') AND EXISTS (
			SELECT 1 FROM documents d WHERE d.id = c.document_id AND d.deleted_at IS NULL
		))
		ORDER BY c.score DESC, c.id
		LIMIT $3`, terms, scope, limit)
	if err != nil {
		return KeywordResult{}, err
	}
	hits, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Hit])
	if err != nil {
		return KeywordResult{}, err
	}
	return KeywordResult{Terms: terms, Hits: hits}, nil
}
