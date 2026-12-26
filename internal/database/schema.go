package database

import (
	"context"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Relation struct {
	Name        string `json:"name" jsonschema:"SQL 可用名称"`
	Description string `json:"description" jsonschema:"数据用途"`
}

type Column struct {
	Name        string   `json:"name" jsonschema:"字段名"`
	Type        string   `json:"type" jsonschema:"数据库字段类型"`
	Description string   `json:"description" jsonschema:"字段含义"`
	Nullable    bool     `json:"nullable" jsonschema:"是否允许空值"`
	Enum        []string `json:"enum,omitempty" jsonschema:"仅枚举字段返回，列出可选值"`
}

type Link struct {
	FromRelation string `json:"from_relation" jsonschema:"引用方名称"`
	FromColumn   string `json:"from_column" jsonschema:"引用字段"`
	ToRelation   string `json:"to_relation" jsonschema:"被引用方名称"`
	ToColumn     string `json:"to_column" jsonschema:"被引用字段"`
}

// 目录、字段和外键两端使用同一可见范围。仅在缺少表注释时使用预设说明。
const visibleRelations = `
	WITH allowed(sort_order, name, fallback) AS (
		VALUES
			(1, 'documents', '归档的原始文件信息及其解析正文'),
			(2, 'knowledge', '可编辑的文本知识正文'),
			(3, 'knowledge_versions', '文本知识的历史版本完整快照'),
			(4, 'records', '结构化记录'),
			(5, 'sources', '知识和结构化记录的来源'),
			(6, 'knowledge_sources', '知识与来源的引用关系'),
			(7, 'record_sources', '结构化记录与来源的引用关系'),
			(8, 'chunks', '知识和文件的检索分块')
	), visible AS (
		SELECT c.oid, a.sort_order, a.name,
		       COALESCE(pg_catalog.obj_description(c.oid, 'pg_class'), a.fallback) AS description
		FROM allowed a
		JOIN pg_catalog.pg_class c ON c.relname::text = a.name
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p')
		  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
		  AND pg_catalog.has_table_privilege(c.oid, 'SELECT')
	)
`

// trash 是查询时生成的回收站摘要，仅在四个来源表都可读时公开。
const trashDescription = "回收站摘要，仅供查询"

// Relations 按公开顺序列出可查询对象。指定名称时只查找该对象。
func Relations(ctx context.Context, pool *pgxpool.Pool, name *string) ([]Relation, error) {
	rows, err := pool.Query(ctx, visibleRelations+`
		SELECT name, description FROM (
			SELECT sort_order, name, description FROM visible
			UNION ALL
			SELECT 9, 'trash', $2::text FROM visible
			WHERE name IN ('knowledge', 'documents', 'records', 'sources')
			HAVING count(*) = 4
		) AS directory
		WHERE $1::text IS NULL OR name = $1
		ORDER BY sort_order`, name, trashDescription)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Relation])
}

// Columns 按实际列顺序读取类型、注释、可空性和单列检查约束。
func Columns(ctx context.Context, pool *pgxpool.Pool, name string) ([]Column, error) {
	if name == "trash" {
		return []Column{
			{Name: "type", Type: "text", Description: "对象类型", Enum: []string{"document", "knowledge", "record", "source"}},
			{Name: "id", Type: "uuid", Description: "已删除对象的 ID"},
			{Name: "title", Type: "text", Description: "标题或原始文件名", Nullable: true},
			{Name: "deleted_at", Type: "timestamp with time zone", Description: "软删除时间"},
		}, nil
	}
	rows, err := pool.Query(ctx, visibleRelations+`
		SELECT a.attname, pg_catalog.format_type(a.atttypid, a.atttypmod),
		       COALESCE(pg_catalog.col_description(a.attrelid, a.attnum), ''), NOT a.attnotnull,
		       ARRAY(
		           SELECT pg_catalog.pg_get_constraintdef(c.oid)
		           FROM pg_catalog.pg_constraint c
		           WHERE c.conrelid = v.oid AND c.contype = 'c' AND c.conkey = ARRAY[a.attnum]
		       )
		FROM visible v
		JOIN pg_catalog.pg_attribute a ON a.attrelid = v.oid
		WHERE v.name = $1 AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY a.attnum`, name)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Column, error) {
		var col Column
		var checks []string
		err := row.Scan(&col.Name, &col.Type, &col.Description, &col.Nullable, &checks)
		if err != nil {
			return Column{}, err
		}
		col.Enum = enumValues(checks)
		return col, nil
	})
}

// PostgreSQL 会将文本 IN 列表还原为 = ANY (ARRAY['值'::text, ...])。
// 只读取这种列表中的字符串常量，忽略正则、数值范围等其他约束。
var enumList = regexp.MustCompile(`(?i)(?:=\s*ANY\s*\(\s*ARRAY\[|\bIN\s*\()((?:\s*'(?:''|[^'])*'(?:::text)?\s*,?)+)(?:\]|\))`)
var enumLiteral = regexp.MustCompile(`'((?:''|[^'])*)'`)

func enumValues(checks []string) []string {
	for _, check := range checks {
		match := enumList.FindStringSubmatch(check)
		if match == nil {
			continue
		}
		var values []string
		for _, literal := range enumLiteral.FindAllStringSubmatch(match[1], -1) {
			values = append(values, strings.ReplaceAll(literal[1], "''", "'"))
		}
		return values
	}
	return nil
}

// Links 按字段序号列出当前表指向其他可见表的外键。
func Links(ctx context.Context, pool *pgxpool.Pool, name string) ([]Link, error) {
	if name == "trash" {
		return []Link{}, nil
	}
	rows, err := pool.Query(ctx, visibleRelations+`
		SELECT src.name, a.attname, dst.name, b.attname
		FROM pg_catalog.pg_constraint c
		JOIN visible src ON src.oid = c.conrelid
		JOIN visible dst ON dst.oid = c.confrelid
		CROSS JOIN LATERAL pg_catalog.generate_subscripts(c.conkey, 1) AS keycol(i)
		JOIN pg_catalog.pg_attribute a ON a.attrelid = src.oid AND a.attnum = c.conkey[keycol.i]
		JOIN pg_catalog.pg_attribute b ON b.attrelid = dst.oid AND b.attnum = c.confkey[keycol.i]
		WHERE c.contype = 'f' AND src.name = $1
		ORDER BY a.attnum, dst.name, b.attnum`, name)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Link])
}
