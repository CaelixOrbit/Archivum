package search

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
)

type Result struct {
	Model  string `json:"model"`
	Metric string `json:"metric"`
	Hits   []Hit  `json:"hits"`
}

type Hit struct {
	ChunkID      string          `json:"chunk_id"`
	KnowledgeID  *string         `json:"knowledge_id,omitempty"`
	DocumentID   *string         `json:"document_id,omitempty"`
	Version      *int            `json:"version,omitempty"`
	ReviewStatus *string         `json:"review_status,omitempty"`
	Content      string          `json:"content"`
	Location     json.RawMessage `json:"location"`
	Score        float64         `json:"score"`
}

// p 为分块所属知识。文件没有对应知识，两个字段均返回 NULL。
const reviewColumns = `p.version, CASE
	WHEN p.id IS NULL THEN NULL
	WHEN p.reviewed_version IS NULL THEN 'unreviewed'
	WHEN p.reviewed_version = p.version THEN 'reviewed'
	ELSE 'modified'
END AS review_status`

func candidates(scope string) string {
	var parts []string
	if scope == "all" || scope == "knowledge" {
		parts = append(parts, `SELECT c.*, `+reviewColumns+`
			FROM knowledge p LEFT JOIN chunks c ON c.knowledge_id = p.id WHERE `+activeText)
	}
	if scope == "all" || scope == "document" {
		parts = append(parts, `SELECT c.*, NULL::integer AS version, NULL::text AS review_status
			FROM documents p LEFT JOIN chunks c ON c.document_id = p.id WHERE `+activeText)
	}
	return strings.Join(parts, " UNION ALL ")
}

// Search 在同一查询快照内检查指定范围的完整性并计算精确余弦相似度。
func (s *Service) Search(ctx context.Context, query, scope string, limit int) (Result, error) {
	if s.client == nil {
		return Result{}, ErrUnavailable
	}
	result := Result{Model: s.client.Model(), Metric: "cosine_similarity", Hits: []Hit{}}
	from := candidates(scope)
	var hasText bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS ("+from+")").Scan(&hasText); err != nil {
		return Result{}, errors.New("无法读取检索范围")
	}
	if !hasText {
		return result, nil
	}

	vectors, err := s.client.Embed(ctx, []string{query})
	if err != nil {
		return Result{}, ErrUnavailable
	}
	dim := len(vectors[0])
	s.dimension.Store(int32(dim))
	table, err := s.vectorTable(ctx, dim, false)
	if err != nil {
		s.Notify()
		return Result{}, ErrUnavailable
	}

	// 缺分块或向量时距离为 NULL。排在最前面可避免 LIMIT 隐藏尚未索引的正文。
	rows, err := s.pool.Query(ctx, `
		SELECT 1 - (e.embedding <=> $1::text::vector) AS score,
		       c.id::text, c.knowledge_id::text, c.document_id::text,
		       c.version, c.review_status, c.content, c.location
		FROM (`+from+`) c
		LEFT JOIN `+table+` e ON e.chunk_id = c.id
		ORDER BY score DESC NULLS FIRST, c.id
		LIMIT $2`, vectorText(vectors[0]), limit)
	if err != nil {
		return Result{}, ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		if rows.RawValues()[0] == nil {
			s.Notify()
			return Result{}, ErrUnavailable
		}
		var hit Hit
		if err := rows.Scan(&hit.Score, &hit.ChunkID, &hit.KnowledgeID, &hit.DocumentID,
			&hit.Version, &hit.ReviewStatus, &hit.Content, &hit.Location); err != nil {
			return Result{}, errors.New("无法读取检索结果")
		}
		if math.IsNaN(hit.Score) || math.IsInf(hit.Score, 0) {
			return Result{}, ErrUnavailable
		}
		result.Hits = append(result.Hits, hit)
	}
	if rows.Err() != nil {
		return Result{}, ErrUnavailable
	}
	return result, nil
}
