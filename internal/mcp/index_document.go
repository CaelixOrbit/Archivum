package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"archivum/internal/document"
	"archivum/internal/search"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerIndexDocument(server *mcp.Server, pool *pgxpool.Pool, index *search.Service) {
	server.AddTool(&mcp.Tool{
		Name:        "index_document",
		Description: "登记或刷新外部文件的索引，可同时提交解析正文。服务读取文件并记录绝对路径、大小和哈希值，不复制或修改文件。至少提供 id 和 path 中的一项。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "外部文件 ID。仅传 id 时读取已登记的路径，同时传 path 时更新路径。记录不存在、已删除或属于归档文件时返回 not_found"},
				"path": {"type": "string", "description": "服务进程可读取的普通文件路径。省略 id 时，按绝对路径登记或刷新外部文件"},
				"content": {"type": "string", "description": "完整解析正文，须与 content_format 同时提供。省略时，哈希值未变则保留原解析结果，变化则清空"},
				"content_format": {"type": "string", "description": "解析正文格式，须与 content 同时提供"},
				"extracted_at": {"type": "string", "format": "date-time", "description": "解析完成时间，仅在提交解析正文时生效，省略时取服务端接收时间"},
				"metadata": {"type": "object", "description": "外部文件元数据，新建时默认 {}，刷新时传入则整体替换，省略则保留原值"}
			},
			"anyOf": [{"required": ["id"]}, {"required": ["path"]}],
			"dependentRequired": {"content": ["content_format"], "content_format": ["content"], "extracted_at": ["content"]},
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "外部文件 ID，刷新或更新路径时保持不变"},
				"filename": {"type": "string", "description": "外部文件名"},
				"storage_type": {"type": "string", "const": "external", "description": "存储类型，固定为 external"},
				"storage_path": {"type": "string", "description": "外部文件在服务所在主机上的绝对路径"},
				"file_size": {"type": "integer", "description": "外部文件大小，单位为字节"},
				"file_hash": {"type": "string", "description": "外部文件的 SHA-256 哈希值"},
				"extracted_at": {"type": ["string", "null"], "format": "date-time", "description": "解析完成时间，没有解析结果时为 null"}
			},
			"required": ["id", "filename", "storage_type", "storage_path", "file_size", "file_hash", "extracted_at"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var id, path string
		fields, ok := parseDocumentFields(req.Params.Arguments, map[string]*string{"id": &id, "path": &path}, time.Now())
		if !ok || (id == "" && path == "") || (fields.Content == nil && fields.ExtractedAt != nil) {
			return toolError("invalid_argument", "请至少提供 id 或 path。解析正文和格式须一起提交，未提交正文时请省略解析时间"), nil
		}
		result, err := document.Index(ctx, pool, id, path, fields)
		if err != nil {
			var pgErr *pgconn.PgError
			switch {
			case errors.Is(err, document.ErrNotFound):
				return toolError("not_found", "外部文件不存在"), nil
			case errors.Is(err, document.ErrNotRegular):
				return toolError("forbidden", "只能索引普通文件"), nil
			case errors.As(err, &pgErr) && pgErr.Code == "23505":
				return toolError("invalid_argument", "外部文件路径已被其他记录占用"), nil
			}
			return documentError(err), nil
		}
		if result.IndexChanged {
			index.Notify()
		}
		return documentResult(result, nil)
	})
}
