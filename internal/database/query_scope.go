package database

import "strings"

// 仅将查询实际引用的公开对象放入外层 WITH。物化后再应用用户表达式，
// 让查询始终在过滤了软删除数据的结果上求值。
var querySources = map[string]string{
	"documents": "SELECT * FROM public.documents WHERE deleted_at IS NULL",
	"knowledge": "SELECT * FROM public.knowledge WHERE deleted_at IS NULL",
	"records":   "SELECT * FROM public.records WHERE deleted_at IS NULL",
	"knowledge_versions": `
		SELECT v.* FROM public.knowledge_versions v
		JOIN public.knowledge k ON k.id = v.knowledge_id
		WHERE k.deleted_at IS NULL`,
	"sources": `
		SELECT s.id, d.id AS document_id, s.source_type, s.title, s.url,
		       s.published_at, s.accessed_at, s.metadata, s.created_at, s.deleted_at
		FROM public.sources s
		LEFT JOIN public.documents d ON d.id = s.document_id AND d.deleted_at IS NULL
		WHERE s.deleted_at IS NULL`,
	"knowledge_sources": `
		SELECT ks.* FROM public.knowledge_sources ks
		JOIN public.knowledge k ON k.id = ks.knowledge_id
		JOIN public.sources s ON s.id = ks.source_id
		WHERE k.deleted_at IS NULL AND s.deleted_at IS NULL`,
	"record_sources": `
		SELECT rs.* FROM public.record_sources rs
		JOIN public.records r ON r.id = rs.record_id
		JOIN public.sources s ON s.id = rs.source_id
		WHERE r.deleted_at IS NULL AND s.deleted_at IS NULL`,
	"chunks": `
		SELECT c.* FROM public.chunks c
		WHERE EXISTS (SELECT 1 FROM public.knowledge k WHERE k.id = c.knowledge_id AND k.deleted_at IS NULL)
		   OR EXISTS (SELECT 1 FROM public.documents d WHERE d.id = c.document_id AND d.deleted_at IS NULL)`,
	"trash": `
		SELECT 'document' AS type, id, filename AS title, deleted_at FROM public.documents WHERE deleted_at IS NOT NULL
		UNION ALL SELECT 'knowledge', id, title, deleted_at FROM public.knowledge WHERE deleted_at IS NOT NULL
		UNION ALL SELECT 'record', id, title, deleted_at FROM public.records WHERE deleted_at IS NOT NULL
		UNION ALL SELECT 'source', id, title, deleted_at FROM public.sources WHERE deleted_at IS NOT NULL`,
}

func scopedQuery(sql string, relations []Relation, used map[string]bool) string {
	var sources []string
	for _, r := range relations {
		if used[r.Name] {
			sources = append(sources, r.Name+" AS MATERIALIZED ("+querySources[r.Name]+")")
		}
	}
	if len(sources) == 0 {
		return sql
	}
	return "WITH " + strings.Join(sources, ", ") + " SELECT * FROM (" + sql + ") AS result"
}
