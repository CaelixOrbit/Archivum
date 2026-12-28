package mcp

import (
	"context"
	"encoding/json"

	"archivum/internal/document"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerUpdateDocument(server *mcp.Server, pool *pgxpool.Pool) {
	server.AddTool(&mcp.Tool{
		Name:        "update_document",
		Description: "补交或更新归档文件和外部文件的解析正文及元数据。仅修改指定字段，未提供的字段保持原值。此操作不读取或修改文件本身。刷新外部文件的路径、大小或哈希值请使用 index_document。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "文件 ID，不存在或已删除时返回 not_found"},
				"metadata": {"type": "object", "description": "文件元数据，传入时整体替换，省略时保留原值"},` + contentProperties("文件类型，提交正文时必填") + `
			},
			"required": ["id"],
			"anyOf": [{"required": ["content_format"]}, {"required": ["metadata"]}],` + contentRule + `,
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "文件 ID"},
				"filename": {"type": "string", "description": "文件名，归档文件保留原始文件名"},
				"file_hash": {"type": "string", "description": "登记的文件 SHA-256 哈希值"}
			},
			"required": ["id", "filename", "file_hash"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var id string
		fields, issue := parseDocumentFields(req.Params.Arguments, map[string]*string{"id": &id})
		if issue != nil {
			return issue, nil
		}
		if fields.Content == nil && fields.Metadata == nil {
			return toolError("invalid_argument", "请至少提交元数据或解析正文"), nil
		}
		return documentResult(document.Update(ctx, pool, id, fields))
	})
}
