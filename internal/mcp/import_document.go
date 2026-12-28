package mcp

import (
	"context"
	"encoding/json"
	"time"

	"archivum/internal/document"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerImportDocument(server *mcp.Server, pool *pgxpool.Pool, storageRoot string) {
	server.AddTool(&mcp.Tool{
		Name:        "import_document",
		Description: "导入一份原始文件，可同时提交解析正文。服务将其保存为只读的归档文件。原始文件内容变更后，需重新导入。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"import_path": {"type": "string", "description": "原始文件路径，须指向服务进程可读取的普通文件，不支持 HTTP 下载。原始文件不存在返回 not_found，无权限或非普通文件返回 forbidden"},
				"content": {"type": "string", "description": "完整解析正文，须与 content_format 同时提供。尚未解析时三个解析字段一并省略"},
				"content_format": {"type": "string", "description": "解析正文格式，须与 content 同时提供"},
				"extracted_at": {"type": "string", "format": "date-time", "description": "解析完成时间，仅在提交解析正文时生效，省略时取服务端接收时间"},
				"metadata": {"type": "object", "description": "归档文件元数据，省略时默认 {}"}
			},
			"required": ["import_path"],
			"dependentRequired": {"content": ["content_format"], "content_format": ["content"], "extracted_at": ["content"]},
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "新分配的归档文件 ID，用于后续查询、更新解析结果或关联来源"},
				"filename": {"type": "string", "description": "原始文件名"},
				"storage_path": {"type": "string", "description": "归档文件相对归档根目录的路径"},
				"absolute_path": {"type": "string", "description": "归档文件在服务所在主机上的绝对路径"},
				"file_hash": {"type": "string", "description": "归档文件的 SHA-256 哈希值"},
				"extracted_at": {"type": ["string", "null"], "format": "date-time", "description": "解析完成时间，未提交解析结果时为 null"}
			},
			"required": ["id", "filename", "storage_path", "absolute_path", "file_hash", "extracted_at"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var path string
		fields, ok := parseDocumentFields(req.Params.Arguments, map[string]*string{"import_path": &path}, time.Now())
		if !ok || path == "" || (fields.Content == nil && fields.ExtractedAt != nil) {
			return toolError("invalid_argument", "请提供 import_path。解析正文和格式须一起提交，未解析时请省略正文、格式和解析时间"), nil
		}
		return documentResult(document.Import(ctx, pool, storageRoot, path, fields))
	})
}
