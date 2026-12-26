package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"archivum/internal/document"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerImportDocument(server *mcp.Server, pool *pgxpool.Pool, storageRoot string) {
	server.AddTool(&mcp.Tool{
		Name:        "import_document",
		Description: "归档一份本地原始文件，可同时附带解析正文。原始文件归档后保持只读不变，存储路径由服务统一分配。若原件内容发生变更，须重新归档为新文件。",
		InputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"import_path": {"type": "string", "description": "服务端可读取且获准导入的本地文件路径。未授权返回 forbidden，不存在返回 not_found"},
				"content": {"type": "string", "description": "完整解析正文，须与 content_format 同时提供。尚未解析时三个解析字段一并省略"},
				"content_format": {"type": "string", "description": "解析正文格式，须与 content 同时提供"},
				"extracted_at": {"type": "string", "format": "date-time", "description": "解析完成时间，仅在提交解析正文时生效，省略时取服务端接收时间"},
				"metadata": {"type": "object", "description": "文件元数据，省略时默认 {}"}
			},
			"required": ["import_path"],
			"dependentRequired": {"content": ["content_format"], "content_format": ["content"], "extracted_at": ["content"]},
			"additionalProperties": false
		}`),
		OutputSchema: json.RawMessage(`{
			"type": "object",
			"properties": {
				"id": {"type": "string", "format": "uuid", "description": "新分配的文件 ID，用于后续查询、更新解析结果或关联来源"},
				"filename": {"type": "string", "description": "原始文件名"},
				"file_hash": {"type": "string", "description": "原始文件的 SHA-256 哈希值"},
				"extracted_at": {"type": ["string", "null"], "format": "date-time", "description": "解析完成时间，未提交解析结果时为 null"}
			},
			"required": ["id", "filename", "file_hash", "extracted_at"],
			"additionalProperties": false
		}`),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		input, ok := parseImportDocument(req.Params.Arguments, time.Now())
		if !ok {
			return toolError("invalid_argument", "请提供 import_path。解析正文和格式须一起提交，未解析时请省略正文、格式和解析时间"), nil
		}
		result, err := document.Import(ctx, pool, storageRoot, input)
		if err != nil {
			return importDocumentError(err), nil
		}
		data, err := json.Marshal(result)
		if err != nil {
			return toolError("internal_error", "无法编码文件归档结果"), nil
		}
		return &mcp.CallToolResult{
			StructuredContent: json.RawMessage(data),
			Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		}, nil
	})
}

func parseImportDocument(args json.RawMessage, received time.Time) (document.Input, bool) {
	var fields map[string]json.RawMessage
	var in document.Input
	if err := json.Unmarshal(args, &fields); err != nil {
		return in, false
	}
	text := map[string]any{
		"import_path": &in.ImportPath, "content": &in.Content,
		"content_format": &in.ContentFormat, "extracted_at": &in.ExtractedAt,
	}
	for name, raw := range fields {
		if name == "metadata" {
			if raw[0] != '{' {
				return in, false
			}
			in.Metadata = raw
			continue
		}
		dest, ok := text[name]
		if !ok || raw[0] != '"' || json.Unmarshal(raw, dest) != nil {
			return in, false
		}
	}
	if in.ImportPath == "" || (in.Content == nil) != (in.ContentFormat == nil) {
		return in, false
	}
	if in.Content == nil {
		return in, in.ExtractedAt == nil
	}
	if in.ExtractedAt == nil {
		in.ExtractedAt = &received
	}
	return in, true
}

func importDocumentError(err error) *mcp.CallToolResult {
	switch {
	case errors.Is(err, document.ErrForbidden), errors.Is(err, os.ErrPermission):
		return toolError("forbidden", "文件路径不受支持或没有访问权限")
	case errors.Is(err, document.ErrNotFound):
		return toolError("not_found", "导入文件不存在")
	case errors.Is(err, document.ErrCommitUnknown), errors.Is(err, document.ErrCleanup):
		return toolError("internal_error", err.Error())
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23") {
			return toolError("invalid_argument", "文件字段类型或取值不符合要求")
		}
		if pgErr.Code == "42501" {
			return toolError("forbidden", "没有归档文件的权限")
		}
	}
	return toolError("internal_error", "文件归档失败")
}
