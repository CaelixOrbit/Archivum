package mcp

import (
	"context"
	"encoding/json"
	"time"

	"archivum/internal/document"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerUpdateDocument(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "update_document",
		Description: "补交或更新文件的解析正文及元数据，适用于归档文件和外部文件。仅修改指定字段，未提供的字段保持原值。此操作不读取或修改文件本身。刷新外部文件的路径、大小或哈希值请使用 index_document。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "文件 ID，不存在或已删除时返回 not_found"},
				"content": {"type": "string", "description": "完整解析正文，须与 content_format 同时提供，省略时保留原解析结果"},
				"content_format": {"type": "string", "description": "解析正文格式，须与 content 同时提供，省略时保留原值"},
				"extracted_at": {"type": "string", "format": "date-time", "description": "解析完成时间，仅在提交解析正文时生效，省略时取服务端接收时间"},
				"metadata": {"type": "object", "description": "文件元数据，传入时整体替换，省略时保留原值"}
			},
			"required": ["id"],
			"anyOf": [{"required": ["content", "content_format"]}, {"required": ["metadata"]}],
			"dependentRequired": {"content": ["content_format"], "content_format": ["content"]},
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "文件 ID"},
				"filename": {"type": "string", "description": "文件名，归档文件保留原始文件名"},
				"file_hash": {"type": "string", "description": "登记的文件 SHA-256 哈希值"},
				"extracted_at": {"type": ["string", "null"], "format": "date-time", "description": "解析完成时间，没有解析结果时为 null"}
			},
			"required": ["id", "filename", "file_hash", "extracted_at"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var id string
		fields, ok := parseDocumentFields(req.Params.Arguments, map[string]*string{"id": &id}, time.Now())
		if !ok || id == "" || (fields.Content == nil && fields.Metadata == nil) {
			return toolError("invalid_argument", "请提供文件 ID，并至少提交元数据或成对的解析正文和格式"), nil
		}
		return documentResult(document.Update(ctx, pool, id, fields))
	})
}
