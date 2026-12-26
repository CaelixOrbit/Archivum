package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"archivum/internal/source"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerSaveSource(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "save_source",
		Description: "新建或修改来源信息。不提供来源 ID 时创建新来源，提供来源 ID 时仅更新指定字段。来源可关联已归档的原始文件，也可独立保存外部链接及文献信息。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "来源 ID，省略时新建来源，提供时更新指定来源，不存在或已删除返回 not_found"},
				"source_type": {"type": "string", "description": "来源类型，如 paper、website、report，更新时省略保留原值"},
				"title": {"type": "string", "description": "来源标题，新建默认 null，更新时省略保留原值"},
				"url": {"type": "string", "description": "原始链接，新建默认 null，更新时省略保留原值"},
				"document_id": {"type": ["string", "null"], "format": "uuid", "description": "关联的原始文件 ID，更新时省略保留原值，显式传 null 解除关联"},
				"published_at": {"type": "string", "format": "date-time", "description": "来源发布时间，新建默认 null，更新时省略保留原值"},
				"accessed_at": {"type": "string", "format": "date-time", "description": "来源获取时间，新建默认 null，更新时省略保留原值"},
				"metadata": {"type": "object", "description": "来源元数据（如作者、DOI），新建默认 {}，更新时传入则整体替换、省略保留原值"}
			},
			"if": {"required": ["id"]},
			"then": {"minProperties": 2},
			"else": {"required": ["source_type"]},
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "来源 ID，更新来源或建立引用时使用"}
			},
			"required": ["id"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		input, ok := parseSource(req.Params.Arguments)
		if !ok {
			return toolError("invalid_argument", "新建须提供 source_type，更新须提供 id 和至少一个待修改字段，仅 document_id 可为 null"), nil
		}
		result, err := source.Save(ctx, pool, input)
		if err != nil {
			return saveSourceError(err), nil
		}
		data, err := json.Marshal(result)
		if err != nil {
			return toolError("internal_error", "无法编码来源保存结果"), nil
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}, nil
	})
}

func parseSource(args json.RawMessage) (source.Input, bool) {
	var fields map[string]json.RawMessage
	var in source.Input
	if err := json.Unmarshal(args, &fields); err != nil {
		return in, false
	}
	text := map[string]any{
		"id": &in.ID, "source_type": &in.SourceType, "title": &in.Title, "url": &in.URL,
		"document_id": &in.DocumentID, "published_at": &in.PublishedAt, "accessed_at": &in.AccessedAt,
	}
	for name, raw := range fields {
		if name == "metadata" {
			if raw[0] != '{' {
				return in, false
			}
			in.Metadata = raw
			continue
		}
		if name == "document_id" && string(raw) == "null" {
			in.ClearDocument = true
			continue
		}
		dest, ok := text[name]
		if !ok || raw[0] != '"' || json.Unmarshal(raw, dest) != nil {
			return in, false
		}
	}
	if in.ID == nil {
		return in, in.SourceType != nil
	}
	return in, len(fields) > 1
}

func saveSourceError(err error) *mcp.CallToolResult {
	if errors.Is(err, pgx.ErrNoRows) {
		return toolError("not_found", "来源或关联文件不存在或已删除")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23") {
			return toolError("invalid_argument", "来源字段类型或取值不符合要求")
		}
		if pgErr.Code == "42501" {
			return toolError("forbidden", "没有保存来源的权限")
		}
	}
	return toolError("internal_error", "来源保存失败")
}
