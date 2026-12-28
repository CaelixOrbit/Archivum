package mcp

import (
	"context"
	"encoding/json"
	"errors"

	"archivum/internal/document"
	"archivum/internal/search"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerIndexDocument(server *mcp.Server, pool *pgxpool.Pool, index *search.Service) {
	server.AddTool(&mcp.Tool{
		Name:        "index_document",
		Description: "登记或刷新外部文件的索引，可同时提交解析正文。服务读取外部文件并记录绝对路径、大小和哈希值，不复制或修改文件。至少提供 id 和 path 中的一项。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "外部文件 ID。仅传 id 时读取已登记的路径，同时传 path 时更新路径。记录不存在、已删除或属于归档文件时返回 not_found"},
				"path": {"type": "string", "description": "服务进程可读取的普通文件路径。省略 id 时，按绝对路径登记或刷新外部文件"},
				"metadata": {"type": "object", "description": "外部文件元数据，新建时默认 {}，刷新时传入则整体替换，省略则保留原值"},` + contentProperties("文件类型，提交正文时必填") + `
			},
			"anyOf": [{"required": ["id"]}, {"required": ["path"]}],` + contentRule + `,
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
				"file_hash": {"type": "string", "description": "外部文件的 SHA-256 哈希值"}
			},
			"required": ["id", "filename", "storage_type", "storage_path", "file_size", "file_hash"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var id, path string
		fields, issue := parseDocumentFields(req.Params.Arguments, map[string]*string{"id": &id, "path": &path})
		if issue != nil {
			return issue, nil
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
